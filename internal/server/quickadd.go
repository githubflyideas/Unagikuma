package server

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/githubflyideas/unagikuma/internal/addrcheck"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/keywords"
)

var nameUnsafe = regexp.MustCompile(`[^a-z0-9_.-]+`)

// quickRecord parses one quick-add line:
//
//	https://example.com            → HTTP
//	tcp db.lan:5432 / db.lan:5432  → TCP
//	udp 10.1.1.1:snmp / 10.1.1.1:ntp → UDP keyword
//	dns|ntp|snmp|syslog host[:port] → shorthand
//	<type> target                   → any monitor type (smtp, domain, …)
//	ping host / host                → PING
//
// followed by optional key=value options (name= sets the record name).
// quickFields splits a line at white space, except inside double
// quotes, so title="Payment gateway" stays one option.
func quickFields(line string) []string {
	var out []string
	var cur strings.Builder
	quoted, started := false, false
	for _, r := range line {
		switch {
		case r == '"':
			quoted, started = !quoted, true
			cur.WriteRune(r)
		case !quoted && unicode.IsSpace(r):
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if started {
		out = append(out, cur.String())
	}
	return out
}

func quickRecord(line string, used map[string]bool) (config.RecordSpec, error) {
	fields := quickFields(line)
	var spec config.RecordSpec
	var opts []config.Opt
	var words []string
	for _, f := range fields {
		if k, v, ok := strings.Cut(f, "="); ok && k != "" && !strings.Contains(k, "/") {
			if strings.ToLower(k) == "name" {
				spec.Name = v
				continue
			}
			opts = append(opts, config.Opt{Key: strings.ToLower(k), Value: strings.Trim(v, `"`)})
			continue
		}
		words = append(words, f)
	}
	if len(words) == 0 {
		return spec, fmt.Errorf("nothing to monitor")
	}
	typ, target := "", ""
	if n := quickWords(words[0]); len(words) > n {
		return spec, fmt.Errorf("one target per line: %q is left over", strings.Join(words[n:], " "))
	}
	// A leading type word is any type the configuration accepts, read
	// from config's list so a new type works here the day it exists.
	if up := strings.ToUpper(words[0]); up == "ICMP" || up == "HTTPS" || config.IsMonitorType(up) {
		typ = up
		switch typ {
		case "ICMP":
			typ = "PING"
		case "HTTPS":
			typ = "HTTP"
		}
		if len(words) < 2 {
			if typ != "PUSH" && typ != "MANUAL" && typ != "COMPOSITE" {
				return spec, fmt.Errorf("%s needs a target", words[0])
			}
		} else {
			target = words[1]
		}
	} else {
		target = words[0]
	}
	if typ == "" {
		switch {
		case strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://"):
			typ = "HTTP"
		default:
			if _, p, err := net.SplitHostPort(target); err == nil {
				if _, err := strconv.Atoi(p); err == nil {
					typ = "TCP"
				} else if _, ok := keywords.Lookup(p); ok {
					typ = "UDP"
				} else {
					return spec, fmt.Errorf("unknown keyword %q", p)
				}
			} else {
				typ = "PING"
			}
		}
	}
	if typ == "HTTP" && !strings.Contains(target, "://") {
		target = "https://" + target
	}
	// An address form that cannot work, or that other systems read
	// differently, is refused here with the plain form suggested;
	// legitimate special forms (a zone, a trailing dot, a single
	// label) pass as written.
	if err := addrcheck.CheckTarget(typ, target); err != nil {
		return spec, err
	}
	spec.Type, spec.Target, spec.Opts = typ, target, opts
	if spec.Name == "" {
		spec.Name = deriveName(typ, target, used)
	}
	if !config.ValidName(spec.Name) {
		return spec, fmt.Errorf("invalid name %q", spec.Name)
	}
	return spec, nil
}

func deriveName(typ, target string, used map[string]bool) string {
	base := target
	suffix := ""
	switch typ {
	case "HTTP":
		if u, err := url.Parse(target); err == nil {
			base = u.Hostname()
			if p := strings.Trim(u.Path, "/"); p != "" {
				suffix = "-" + strings.Split(p, "/")[0]
			}
		}
	case "TCP", "UDP":
		if h, p, err := net.SplitHostPort(target); err == nil {
			base, suffix = h, "-"+p
		}
	case "SERVICE":
		base, suffix = target, "-service"
	case "TAILSCALE":
		base, suffix = target, "-tailscale"
	case "REDIS", "POSTGRES", "MYSQL", "GRPC", "SMTP", "WEBSOCKET", "MQTT", "AMQP", "MONGODB", "SSH", "KAFKA", "MSSQL", "ORACLE", "MINECRAFT", "SFTP":
		h := target
		if hh, _, err := net.SplitHostPort(target); err == nil {
			h = hh
		}
		base, suffix = h, "-"+strings.ToLower(typ)
	case "DNS", "NTP", "SNMP", "SYSLOG", "SIP", "RADIUS", "STEAM":
		h := target
		if hh, _, err := net.SplitHostPort(target); err == nil {
			h = hh
		}
		base, suffix = h, "-"+strings.ToLower(typ)
	}
	base = strings.TrimPrefix(base, "www.")
	name := strings.Trim(nameUnsafe.ReplaceAllString(strings.ToLower(base+suffix), "-"), "-.")
	if len(name) > 60 {
		name = name[:60]
	}
	if name == "" || !config.ValidName(name) {
		name = strings.ToLower(typ)
	}
	out := name
	for i := 2; used[out]; i++ {
		out = fmt.Sprintf("%s-%d", name, i)
	}
	return out
}

// quickWords is how many words the target of a line takes: a type and its
// target, or the target alone.
func quickWords(first string) int {
	if up := strings.ToUpper(first); up == "ICMP" || up == "HTTPS" || config.IsMonitorType(up) {
		return 2
	}
	return 1
}
