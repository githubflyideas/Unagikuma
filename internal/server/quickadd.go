package server

import (
	"cmp"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/githubflyideas/unagikuma/internal/addrcheck"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/keywords"
)

var nameUnsafe = regexp.MustCompile(`[^a-z0-9_.-]+`)

// loginToOption takes the login out of a web address
// (https://user:password@host, or https://token@host with a token alone)
// and makes it the option for one: an address is written in the file as it
// is, an option is stored encrypted. An address with a reference in it, and
// a monitor that has the option already, stay as they are.
func loginToOption(typ, target string, opts []config.Opt) (string, []config.Opt) {
	if typ != "HTTP" && typ != "APP" || !strings.Contains(target, "@") || strings.Contains(target, "${") || strings.Contains(target, "://***@") ||
		slices.ContainsFunc(opts, func(o config.Opt) bool { return strings.EqualFold(o.Key, "basic") }) {
		return target, opts
	}
	u, err := url.Parse(target)
	if err != nil || u.User == nil {
		return target, opts
	}
	user := u.User.Username()
	pw, _ := u.User.Password()
	if user == "" && pw == "" {
		return target, opts
	}
	u.User = nil
	return u.String(), append(slices.Clone(opts), config.Opt{Key: "basic", Value: user + ":" + pw})
}

// quickRecord parses one quick-add line:
//
//	https://example.com, www.example.com, example.com/health → HTTP
//	mysql://user:password@db.lan/app and other connection addresses
//	                                → the type the scheme names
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
	var spec config.RecordSpec
	var opts []config.Opt
	var words []string
	for i, f := range quickFields(line) {
		k, v, ok := strings.Cut(f, "=")
		if ok && k != "" && !strings.ContainsAny(k, "/?:：／？") {
			if strings.ToLower(k) == "name" {
				spec.Name = v
				continue
			}
			opts = append(opts, config.Opt{Key: strings.ToLower(k), Value: strings.Trim(v, `"`)})
			continue
		}
		if i == 0 && listMark.MatchString(f) {
			continue
		}
		if f = quickWord(f); f != "" {
			words = append(words, f)
		}
	}
	if len(words) == 0 {
		return spec, quickErr("%s is required", "target")
	}
	typ, target := "", words[0]
	n := quickWords(words[0])
	if len(words) > n {
		return spec, quickErr("one target per line; this part is left over: %s", strings.Join(words[n:], " "))
	}
	// A leading type word is any type the configuration accepts, read
	// from config's list so a new type works here the day it exists.
	if n == 2 {
		switch typ = strings.ToUpper(words[0]); typ {
		case "ICMP":
			typ = "PING"
		case "HTTPS":
			typ = "HTTP"
		}
		if target = ""; len(words) == 2 {
			target = words[1]
		} else if typ != "PUSH" && typ != "MANUAL" && typ != "COMPOSITE" {
			return spec, quickErr("%s is required", "target")
		}
	}
	if scheme, _, ok := strings.Cut(target, "://"); ok && !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") && typ != "APP" && typ != "EXEC" {
		t, tgt, more, err := quickURL(target)
		if err != nil {
			return spec, err
		}
		if typ != "" && typ != t && typ != "TCP" {
			return spec, quickErr("one target per line; this part is left over: %s", scheme+"://")
		}
		if typ, target = cmp.Or(typ, t), tgt; typ == t {
			for _, o := range more { // what the line itself sets wins
				if !slices.ContainsFunc(opts, func(x config.Opt) bool { return x.Key == o.Key }) {
					opts = append(opts, o)
				}
			}
		}
	} else if ok {
		target = strings.ToLower(scheme) + target[len(scheme):]
	}
	if typ == "" {
		t, err := quickType(target)
		if err != nil {
			return spec, err
		}
		typ = t
	}
	if typ == "HTTP" && !strings.Contains(target, "://") {
		scheme := webScheme(target)
		if strings.EqualFold(words[0], "https") {
			scheme = "https"
		}
		target = scheme + "://" + target
	}
	target, opts = loginToOption(typ, target, opts)
	// An address form that cannot work, or that other systems read
	// differently, is refused here with the plain form suggested;
	// legitimate special forms (a zone, a trailing dot, a single
	// label) pass as written.
	if err := addrcheck.CheckTarget(typ, target); err != nil {
		return spec, addrAPIError(err)
	}
	spec.Type, spec.Target, spec.Opts = typ, target, opts
	if spec.Name == "" {
		spec.Name = deriveName(typ, target, used)
		// A host in another script leaves nothing for a name: the title
		// says what it is.
		if host, ok := addrcheck.TargetHost(typ, target); ok && strings.Trim(nameUnsafe.ReplaceAllString(strings.ToLower(host), ""), ".-_") == "" &&
			!slices.ContainsFunc(opts, func(o config.Opt) bool { return o.Key == "title" }) {
			spec.Opts = append(spec.Opts, config.Opt{Key: "title", Value: host})
		}
	}
	if !config.ValidName(spec.Name) {
		return spec, quickErr("%s: invalid value; a valid example is %s", "name", "web-01")
	}
	return spec, nil
}

// quickMaxLines bounds what one request reads: any signed-in account may
// send one.
const quickMaxLines = 500

func quickErr(format string, args ...any) error {
	return Errorf(http.StatusBadRequest, CodeInvalid, format, args...)
}

// listMark is what stands before an entry of a pasted list.
var listMark = regexp.MustCompile(`^([-*•·+]|\d{1,3}[.)、])$`)

// quickLine is a line to read, "" for an empty one or a comment.
func quickLine(line string) string {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
		return ""
	}
	return line
}

// quickWord is an address as meant: without the quotes, brackets and
// commas a text puts around it, and with the full-width signs of an East
// Asian keyboard as the plain ones.
func quickWord(w string) string {
	w = strings.Map(func(r rune) rune {
		switch {
		case r >= '！' && r <= '～':
			return r - '！' + '!'
		case r == '。':
			return '.'
		case r == '、':
			return ','
		}
		return r
	}, w)
	w = strings.TrimRight(w, ",;")
	for _, q := range []string{`""`, "''", "``", "<>"} {
		if len(w) > 2 && w[0] == q[0] && w[len(w)-1] == q[1] {
			w = w[1 : len(w)-1]
		}
	}
	return w
}

// quickType is the check an address without a type or a scheme asks for.
func quickType(target string) (string, error) {
	if strings.Contains(target, "://") {
		return "HTTP", nil // every other scheme is read before
	}
	if host, path, ok := strings.Cut(target, "/"); ok {
		if _, err := netip.ParsePrefix(target); err == nil {
			return "", quickErr("%s is a whole network; write one address per line", target)
		}
		if host != "" && !strings.HasPrefix(path, "/") && strings.ContainsAny(host, ".:") && !strings.HasSuffix(host, ":") {
			return "HTTP", nil
		}
	}
	if strings.HasPrefix(strings.ToLower(target), "www.") && !strings.Contains(target, ":") {
		return "HTTP", nil
	}
	if _, p, err := net.SplitHostPort(target); err == nil {
		if _, err := strconv.Atoi(p); err == nil {
			return "TCP", nil
		} else if _, ok := keywords.Lookup(p); ok {
			return "UDP", nil
		}
		return "", quickErr("%s: invalid value; a valid example is %s", "target", "10.0.0.5:5432")
	}
	return "PING", nil
}

// webScheme is what a web address without a scheme most likely speaks:
// encrypted, unless it is a bare IP address or names another port.
func webScheme(target string) string {
	host, _, _ := strings.Cut(target, "/")
	name, port, err := net.SplitHostPort(host)
	if err != nil {
		name, port = strings.Trim(host, "[]"), ""
	}
	_, err = netip.ParseAddr(name)
	if port == "443" || port == "8443" || port == "" && err != nil {
		return "https"
	}
	return "http"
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
