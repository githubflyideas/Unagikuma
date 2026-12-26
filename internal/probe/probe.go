package probe

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/clip"
	"github.com/githubflyideas/unagikuma/internal/keywords"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

// CheckTypes are the check types this build runs. Nodes announce them
// when they connect, so a master never hands a node a check it lacks.
var CheckTypes = []string{"HTTP", "TCP", "PING", "UDP", "EXEC", "DOCKER", "DOMAIN", "SERVICE", "TAILSCALE", "MANUAL"}

// Run executes one check. It never panics and returns within the spec's
// timeout plus a small slack.
func Run(ctx context.Context, s Spec) (r Result) {
	defer func() {
		if v := recover(); v != nil {
			r = abstain(ReasonInternal, "probe crashed: %v", v)
		}
		if r.Depth == "" {
			r.Depth = DepthOf(s)
		}
		scrub(&r, slices.Concat(credentials(s.Opts), addressLogin(s.Target), s.Secrets))
		for k, v := range r.Metrics {
			if !finite(v) {
				delete(r.Metrics, k) // whatever path produced it: never stored or shown
			}
		}
	}()
	if err := Validate(s); err != nil {
		return abstain(ReasonConfig, "%v", err)
	}
	ctx, cancel := context.WithTimeout(ctx, effTimeout(s))
	defer cancel()
	switch strings.ToUpper(s.Type) {
	case "HTTP":
		return runHTTP(ctx, s)
	case "TCP":
		return runTCP(ctx, s)
	case "PING":
		return runPing(ctx, s)
	case "UDP":
		return runUDP(ctx, s)
	case "EXEC":
		return runExec(ctx, s)
	case "DOCKER":
		return runDocker(ctx, s)
	case "DOMAIN":
		return runDomain(ctx, s)
	case "SERVICE":
		return runService(ctx, s)
	case "TAILSCALE":
		return runTailscale(ctx, s)
	case "MANUAL":
		return runManual(ctx, s)
	}
	return abstain(ReasonConfig, "unknown check type %q", s.Type)
}

// Validate checks a spec's type-specific options statically.
func Validate(s Spec) error {
	if err := validateType(s); err != nil {
		return err
	}
	if v := s.Opts["value"]; pingValues[v] != "" && !strings.EqualFold(s.Type, "PING") {
		return fmt.Errorf("value=%s is a ping's: this check has no %s", v, v)
	}
	if strings.ToUpper(s.Type) == "UDP" && strings.EqualFold(s.Opts["template"], "raw") {
		if n := SendBytes(s) - headerBytes; n > MaxDatagram {
			return fmt.Errorf("a UDP payload of %d bytes would fragment: at most %d", n, MaxDatagram)
		}
	}
	return checkRunBytes(s)
}

func validateType(s Spec) error {
	o := opts(s.Opts)
	switch strings.ToUpper(s.Type) {
	case "HTTP":
		return validateHTTP(s.Target, o)
	case "TCP":
		return validateTCP(s.Target, o)
	case "PING":
		return validatePing(o)
	case "UDP":
		return validateUDP(s, o)
	case "EXEC":
		return validateExec(s.Target, o)
	case "DOCKER":
		return validateDocker(s.Target, o)
	case "DOMAIN":
		return validateDomain(s.Target, o)
	case "SERVICE":
		return validateService(s.Target, o)
	case "TAILSCALE":
		return validateTailscale(s.Target, o)
	case "MANUAL":
		return validateManual(s.Target, o)
	}
	return fmt.Errorf("unknown check type %q", s.Type)
}

// DepthOf is the honest detection depth this build delivers for a spec.
func DepthOf(s Spec) keywords.Depth {
	o := opts(s.Opts)
	switch strings.ToUpper(s.Type) {
	case "HTTP":
		return keywords.L3
	case "TCP":
		if o.has("expect") || o.has("expect-hex") || o.has("expect-regex") || o.on("tls") || o.has("proto") {
			return keywords.L3
		}
		return keywords.L2
	case "DOCKER":
		return keywords.L3
	case "PING":
		return keywords.L2
	case "EXEC", "SERVICE", "TAILSCALE", "MANUAL", "DOMAIN":
		return keywords.L3
	case "UDP":
		plan, err := planUDP(s)
		if err != nil {
			return keywords.L1
		}
		return plan.depth
	}
	return keywords.L1
}

// built lists the UDP templates implemented in this build.
var built = map[string]bool{
	"echo": true, "dns": true, "ntp": true, "snmp": true, "snmptrap": true, "time": true,
	"tftp": true, "sunrpc": true, "syslog": true, "l1": true, "raw": true, "sip": true, "radius": true, "a2s": true,
}

// Built reports whether a template is implemented in this build; keywords
// whose template is not fall back to the L1 delivery check.
func Built(template string) bool { return built[template] }

// effTimeout is the probe timeout (default 5s).
func effTimeout(s Spec) time.Duration {
	if s.Timeout > 0 {
		return s.Timeout
	}
	return 5 * time.Second
}

func result(v Vote, reason, format string, args ...any) Result {
	return Result{Vote: v, Reason: reason, Detail: oneLine(fmt.Sprintf(format, args...))}
}

func ok(format string, args ...any) Result { return result(VoteOK, ReasonOK, format, args...) }
func fail(reason, format string, args ...any) Result {
	return result(VoteFail, reason, format, args...)
}
func abstain(reason, format string, args ...any) Result {
	return result(VoteAbstain, reason, format, args...)
}

// oneLine keeps details short and single-line for lists and messages.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		return clip.Bytes(s, 297) + "..."
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

// opts reads probe options.
type opts map[string]string

func (o opts) has(k string) bool { _, ok := o[k]; return ok }

func (o opts) str(k, def string) string {
	if v, ok := o[k]; ok {
		return v
	}
	return def
}

func (o opts) on(k string) bool {
	b, _ := o.boolOpt(k, false)
	return b
}

func (o opts) boolOpt(k string, def bool) (bool, error) {
	v, ok := o[k]
	if !ok {
		return def, nil
	}
	switch strings.ToLower(v) {
	case "yes", "true", "on", "1":
		return true, nil
	case "no", "false", "off", "0":
		return false, nil
	}
	return def, fmt.Errorf("%s: want yes or no, got %q", k, v)
}

func (o opts) intOpt(k string, def, lo, hi int) (int, error) {
	v, ok := o[k]
	if !ok {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		return def, fmt.Errorf("%s: want an integer between %d and %d", k, lo, hi)
	}
	return n, nil
}

// durIn is durOpt for a time with bounds.
func (o opts) durIn(k string, def, lo, hi time.Duration) (time.Duration, error) {
	d, err := o.durOpt(k, def)
	if err == nil && o.has(k) && (d < lo || d > hi) {
		return def, fmt.Errorf("%s: want a time between %s and %s, got %q", k, lo, hi, o[k])
	}
	return d, err
}

func (o opts) durOpt(k string, def time.Duration) (time.Duration, error) {
	v, ok := o[k]
	if !ok {
		return def, nil
	}
	d, err := parseDuration(v)
	if err != nil || d < 0 {
		return def, fmt.Errorf("%s: invalid duration %q", k, v)
	}
	return d, nil
}

// percent parses "20%" or "0.2" into a ratio.
func (o opts) percent(k string, def float64) (float64, error) {
	v, ok := o[k]
	if !ok {
		return def, nil
	}
	s := strings.TrimSpace(v)
	scale := 1.0
	if strings.HasSuffix(s, "%") {
		s, scale = strings.TrimSuffix(s, "%"), 100
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || !(f >= 0 && f/scale <= 1) { // also refuses NaN and Inf
		return def, fmt.Errorf("%s: want a percentage like 20%%", k)
	}
	return f / scale, nil
}

// parseDuration reads a time as monitors.conf does: Go durations, a d unit
// and bare seconds, and never one too large to hold.
func parseDuration(s string) (time.Duration, error) { return tunables.ParseDuration(s) }

// commonOpts are accepted by every type.
var commonOpts = map[string]bool{"family": true, "allow-metadata": true, "on-filtered": true, "authorized": true, NoLocal: true}

// rejectUnknown reports options the type does not know. prefixes allow
// families like header.<name>.
func rejectUnknown(o opts, allowed map[string]bool, prefixes ...string) error {
	for k := range o {
		if allowed[k] || commonOpts[k] {
			continue
		}
		known := false
		for _, p := range prefixes {
			if strings.HasPrefix(k, p) && len(k) > len(p) {
				known = true
			}
		}
		if !known {
			return fmt.Errorf("unknown option %s", k)
		}
	}
	if f := o.str("family", ""); f != "" && f != "4" && f != "6" {
		return fmt.Errorf("family must be 4 or 6")
	}
	if v := o.str("on-filtered", "fail"); v != "fail" && v != "abstain" {
		return fmt.Errorf("on-filtered must be fail or abstain")
	}
	for _, k := range []string{"allow-metadata", "authorized"} {
		if _, err := o.boolOpt(k, false); err != nil {
			return err
		}
	}
	return nil
}

// splitHostPort accepts "host:port" and "[v6]:port".
func splitHostPort(target string) (string, int, error) {
	h, p, err := net.SplitHostPort(target)
	if err != nil {
		return "", 0, fmt.Errorf("target must be host:port")
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", 0, fmt.Errorf("invalid port %q", p)
	}
	return h, n, nil
}

// evidenceCap is how much of each direction is kept for the packet viewer.
const evidenceCap = 512

func newEvidence(peer string, req, resp []byte) *Evidence {
	cut := func(b []byte) []byte {
		if len(b) > evidenceCap {
			b = b[:evidenceCap]
		}
		return append([]byte(nil), b...)
	}
	return &Evidence{Peer: peer, Request: cut(req), Response: cut(resp)}
}

// credentials are the values of a check's options that are credentials,
// written in the record as they are or taken from ${env:…}: like the
// values of secrets, they never appear in what a check records, even when
// the service sends them back in an error.
func credentials(o map[string]string) []string {
	var out []string
	for k, v := range o {
		if v == "" {
			continue
		}
		switch k = strings.ToLower(k); {
		case k == "password", k == "auth-pass", k == "priv-pass", k == "secret", k == "key", k == "bearer":
			out = append(out, v)
		case k == "community" && v != "public" && v != "private":
			out = append(out, v)
		case k == "basic":
			user, pass, _ := strings.Cut(v, ":")
			out = append(out, loginSecrets(user, pass)...)
		case k == "proxy":
			out = append(out, addressLogin(v)...)
		case strings.HasPrefix(k, "header.") && isSecretHeader(strings.TrimPrefix(k, "header.")):
			out = append(out, v)
			if _, tok, ok := strings.Cut(v, " "); ok { // Bearer …, Basic …
				out = append(out, tok)
			}
		}
	}
	return out
}

// loginSecrets are what of a login must not be shown: its password, or the
// user where a token stands alone, and both as an Authorization header
// carries them, which is base64 and no protection.
func loginSecrets(user, pass string) []string {
	out := []string{user + ":" + pass, base64.StdEncoding.EncodeToString([]byte(user + ":" + pass)), pass}
	if pass == "" {
		out = append(out, user)
	}
	return out
}

// addressLogin is that of the login in an address (https://user:password@host,
// https://token@host).
func addressLogin(address string) []string {
	if !strings.Contains(address, "@") {
		return nil
	}
	u, err := url.Parse(address)
	if err != nil || u.User == nil {
		return nil
	}
	pass, _ := u.User.Password()
	return loginSecrets(u.User.Username(), pass)
}

// withoutHalf is what was kept of a message, less the beginning of a secret
// at its end: the message was cut there, and the rest of the secret with it.
func withoutHalf(b []byte, olds []string) string {
	s := string(b)
	if len(s) < evidenceCap {
		return s
	}
	for i := 0; i < len(olds); i += 2 {
		for n := min(len(olds[i])-1, len(s)); n >= 3; n-- {
			if strings.HasSuffix(s, olds[i][:n]) {
				return s[:len(s)-n] + "***"
			}
		}
	}
	return s
}

// scrub replaces every secret value in what a result records.
func scrub(r *Result, secrets []string) {
	var olds []string
	for _, v := range secrets {
		if len(v) >= 3 { // shorter values would mangle unrelated text
			olds = append(olds, v, "***")
			if q := url.QueryEscape(v); q != v {
				olds = append(olds, q, "***")
			}
			if p := url.PathEscape(v); p != v {
				olds = append(olds, p, "***")
			}
		}
	}
	if len(olds) == 0 {
		return
	}
	rep := strings.NewReplacer(olds...)
	r.Detail = rep.Replace(r.Detail)
	if e := r.Evidence; e != nil {
		e.Peer = rep.Replace(e.Peer)
		e.Request = []byte(rep.Replace(withoutHalf(e.Request, olds)))
		e.Response = []byte(rep.Replace(withoutHalf(e.Response, olds)))
		for i := range e.Decoded {
			e.Decoded[i].Value = rep.Replace(e.Decoded[i].Value)
		}
	}
}
