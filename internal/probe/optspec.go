package probe

import (
	"slices"
	"strconv"
	"strings"
)

// The option table: what every option of every monitor type is, so that
// the console can offer the right control for it (a switch, a list, a
// number with its limits, a masked credential, a list of monitors) instead
// of a box to type into. The table describes the validation, it does not
// replace it: internal/app/optspec_test.go loads a monitor for every
// limit, choice, default and example here and fails when they differ.

// The kinds of option (see docs/value-types.md).
const (
	OptSwitch   = "switch"   // on or off
	OptChoice   = "choice"   // one of Values
	OptInt      = "int"      // a whole number from Min to Max
	OptDuration = "duration" // a time such as 5s, from Min to Max
	OptPercent  = "percent"  // a percentage such as 20%
	OptSecret   = "secret"   // a credential: masked, stored encrypted
	OptText     = "text"     // a text
	OptLong     = "long"     // a text of several lines
	OptMonitors = "monitors" // names of other monitors
	OptHeaders  = "headers"  // request headers, name and value
)

// The parts of the form, in the order it shows them.
const (
	SectionCheck   = "check"   // what is checked, and how to sign in to it
	SectionJudge   = "judge"   // when the answer is good, slow or bad
	SectionConnect = "connect" // how the check gets there
	SectionTiming  = "timing"  // how often and how patiently
	SectionAlert   = "alert"   // what a failure sets off
)

// Conditions an option may need besides other options.
const (
	NeedHTTPS  = "@https"  // an https:// target
	NeedNumber = "@number" // the check reads a number that rules can judge
	NeedRawUDP = "@raw"    // a UDP check that sends its own bytes
	NeedAssert = "@assert" // the reply is held against content assertions
	NeedLabels = "@labels" // a metrics page, whose numbers carry labels
)

// OptSpec describes one option of one monitor type.
type OptSpec struct {
	Key     string `json:"key"`
	Kind    string `json:"kind"`
	Section string `json:"section"`
	// Required options must be filled in before the monitor can be saved;
	// of required options that share a OneOf, one is enough.
	Required bool `json:"required,omitempty"`
	// Values are all a choice takes; for a switch, how the file writes on
	// and off (yes and no when empty).
	Values []string `json:"values,omitempty"`
	// Suggest are common values of an option that takes others too.
	Suggest []string `json:"suggest,omitempty"`
	Min     string   `json:"min,omitempty"`
	Max     string   `json:"max,omitempty"`
	Unit    string   `json:"unit,omitempty"` // of an int: days, bytes, seconds, times
	Default string   `json:"default,omitempty"`
	Example string   `json:"example,omitempty"`
	// Needs says when the option means anything: other options that are
	// set ("tls", or one of "warn|crit"), have a value ("version=1|2c") or
	// are not set ("!no-follow"), or one of the conditions above; commas
	// join them, and all must hold. A required option is required then.
	Needs string `json:"needs,omitempty"`
	// OneOf names a group of options of which a monitor sets one at most.
	OneOf string `json:"one_of,omitempty"`
	// Help names the explanation (ui.opt.<help>) when it is not the key's:
	// query is a host name on DNS and an SQL statement on a database.
	Help string `json:"help,omitempty"`
}

// On is the value that switches a switch on.
func (s OptSpec) On() string {
	if len(s.Values) > 0 {
		return s.Values[0]
	}
	return "yes"
}

func text(k, sec, ex string) OptSpec {
	return OptSpec{Key: k, Kind: OptText, Section: sec, Example: ex}
}
func toggle(k, sec string) OptSpec {
	return OptSpec{Key: k, Kind: OptSwitch, Section: sec, Default: "no"}
}
func choice(k, sec, def string, vals ...string) OptSpec {
	return OptSpec{Key: k, Kind: OptChoice, Section: sec, Default: def, Values: vals}
}
func secret(k, ex string) OptSpec {
	return OptSpec{Key: k, Kind: OptSecret, Section: SectionCheck, Example: ex}
}
func whole(k, sec, lo, hi, unit, def, ex string) OptSpec {
	return OptSpec{Key: k, Kind: OptInt, Section: sec, Min: lo, Max: hi, Unit: unit, Default: def, Example: ex}
}
func span(k, sec, lo, hi, def, ex string, suggest ...string) OptSpec {
	return OptSpec{Key: k, Kind: OptDuration, Section: sec, Min: lo, Max: hi, Default: def, Example: ex, Suggest: suggest}
}

func (s OptSpec) needs(n string) OptSpec    { s.Needs = n; return s }
func (s OptSpec) must() OptSpec             { s.Required = true; return s }
func (s OptSpec) oneOf(g string) OptSpec    { s.OneOf = g; return s }
func (s OptSpec) in(sec string) OptSpec     { s.Section = sec; return s }
func (s OptSpec) atLeast(n string) OptSpec  { s.Min = n; return s } // characters of a credential
func (s OptSpec) help(h string) OptSpec     { s.Help = h; return s }
func (s OptSpec) usual(v ...string) OptSpec { s.Suggest = v; return s }
func (s OptSpec) fallback(v string) OptSpec { s.Default = v; return s } // what the check takes when it is not set
func each(n string, ss ...OptSpec) []OptSpec { // the same condition on all
	for i := range ss {
		if ss[i].Needs == "" {
			ss[i].Needs = n
		}
	}
	return ss
}

// valueRules are the limits on a number a check reads.
func valueRules() []OptSpec {
	return each(NeedNumber,
		text("warn", SectionJudge, "80"),
		text("crit", SectionJudge, "90"),
		text("for", SectionJudge, "5m").needs("@number,warn|crit|change").usual("1m", "3m", "5m", "10m", "30m"),
		text("change", SectionJudge, "50%").usual("25%", "50%", "100%", "200%"),
		text("compare", SectionJudge, "24h").needs("change").usual("previous", "24h", "7d"),
		text("min", SectionJudge, "10").needs("change"),
		choice("direction", SectionJudge, "both", "up", "down", "both").needs("change"),
	)
}

func certRules(needs string) []OptSpec {
	return each(needs,
		whole("cert-days", SectionJudge, "0", "3650", "days", "", "30"),
		whole("cert-critical-days", SectionJudge, "0", "3650", "days", "", "7"),
	)
}

// tlsSpecs are the options of a TLS connection the check opens itself.
func tlsSpecs() []OptSpec {
	out := []OptSpec{toggle("tls", SectionConnect),
		text("servername", SectionConnect, "mail.example.com").needs("tls"),
		toggle("insecure", SectionConnect).needs("tls")}
	return append(out, certRules("tls")...)
}

func login(k ...OptSpec) []OptSpec {
	return append([]OptSpec{text("user", SectionCheck, "monitor"), secret("password", "example-password")}, k...)
}

// account is login for a service whose password means nothing alone.
func account(k ...OptSpec) []OptSpec {
	out := login(k...)
	out[1] = out[1].needs("user")
	return out
}

var (
	bodyText = []OptSpec{
		text("keyword", SectionJudge, "OK"),
		text("absent", SectionJudge, "Maintenance"),
		text("keyword-regex", SectionJudge, "version [0-9.]+"),
		text("json-path", SectionJudge, "$.status"),
		text("json-expect", SectionJudge, "up").needs("json-path"),
		text("json-expect-num", SectionJudge, "< 500").needs("json-path"),
		choice("assert-match", SectionJudge, "all", "all", "any").needs(NeedAssert),
	}
	webRequest = []OptSpec{
		secret("basic", "user:example-password").in(SectionConnect).oneOf("signin"),
		secret("bearer", "example-token").in(SectionConnect).oneOf("signin"),
		text("host", SectionConnect, "www.example.com"),
		text("user-agent", SectionConnect, "unagikuma"),
		text("proxy", SectionConnect, "http://10.0.0.8:3128"),
		toggle("insecure", SectionConnect).needs(NeedHTTPS),
	}
	rawReply = []OptSpec{
		text("send", SectionCheck, `PING\r\n`).oneOf("send"),
		text("send-hex", SectionCheck, "0a0b0c").oneOf("send"),
		text("expect", SectionJudge, "PONG").help("expect.tcp"),
		text("expect-hex", SectionJudge, "0d0e"),
		text("expect-regex", SectionJudge, `^\+OK`),
		choice("assert-match", SectionJudge, "all", "all", "any").needs(NeedAssert),
	}
	httpStatus    = text("expect", SectionJudge, "200-299").fallback("200-399").help("expect.http").usual("200", "200-299", "200-399", "401")
	hostCheckSpec = OptSpec{Key: "host-check", Kind: OptSwitch, Section: SectionJudge, Values: []string{"on", "off"}, Default: "on"}
)

// typeSpecs are the options of a type's own check.
func typeSpecs(typ string) []OptSpec {
	switch typ {
	case "HTTP":
		out := []OptSpec{httpStatus}
		out = append(out, bodyText...)
		out = append(out, valueRules()...)
		out = append(out, certRules(NeedHTTPS)...)
		out = append(out, choice("method", SectionConnect, "GET", "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"),
			OptSpec{Key: "body", Kind: OptLong, Section: SectionConnect, Example: `{"ping":1}`, Needs: "method=POST|PUT|PATCH|DELETE"},
			OptSpec{Key: "header.Authorization", Kind: OptHeaders, Section: SectionConnect, Example: "Bearer example-token"})
		out = append(out, webRequest...)
		return append(out, toggle("no-follow", SectionConnect),
			whole("max-redirects", SectionConnect, "0", "10", "times", "10", "2").needs("!no-follow"),
			toggle("cookies", SectionConnect))
	case "APP":
		app := text("app", SectionCheck, "nginx").must()
		out := []OptSpec{app, text("field", SectionCheck, "active"), text("select", SectionCheck, "proxy=www").needs(NeedLabels), httpStatus}
		out = append(out, valueRules()...)
		return append(append(out, certRules(NeedHTTPS)...), webRequest...)
	case "TCP":
		return append(slices.Clone(rawReply), tlsSpecs()...)
	case "REDIS":
		out := login(text("field", SectionCheck, "used_memory"),
			choice("role", SectionJudge, "", "master", "replica", "sentinel"))
		return append(append(out, valueRules()...), tlsSpecs()...)
	case "POSTGRES", "MYSQL":
		out := login(text("database", SectionCheck, "app"),
			text("query", SectionCheck, "SELECT count(*) FROM orders").needs("user"),
			choice("role", SectionJudge, "", sqlRoles...).needs("user").help("role.sql"))
		return append(append(out, valueRules()...), toggle("ssl", SectionConnect))
	case "SFTP":
		out := login()
		out[0], out[1] = out[0].must(), out[1].must().oneOf("login")
		return append(out,
			secret("key", `-----BEGIN OPENSSH PRIVATE KEY-----\n…`).must().oneOf("login"),
			text("fingerprint", SectionConnect, "SHA256:uNiVztksCsDhcc0u9e8BrFJBmtxETWsQxGWYxIF0VfM"))
	case "GRPC":
		return append([]OptSpec{text("service", SectionCheck, "orders.v1.Orders")}, tlsSpecs()...)
	case "ORACLE":
		out := account(text("query", SectionCheck, "SELECT count(*) FROM orders").needs("user"))
		out[1] = out[1].must()
		out = append([]OptSpec{text("service", SectionCheck, "ORCLPDB1").help("service.oracle")}, out...)
		out = append(out, text("cluster", SectionConnect, "10.0.0.12:1521,10.0.0.13:1521").help("cluster.oracle"))
		return append(append(out, valueRules()...), tlsSpecs()...)
	case "AMQP":
		out := account(text("vhost", SectionCheck, "shop").needs("user"), text("queue", SectionCheck, "orders").needs("user"),
			toggle("roundtrip", SectionCheck).needs("user").help("roundtrip.amqp"),
			choice("field", SectionCheck, "", amqpFields...).needs("queue|roundtrip").help("field.amqp"))
		out[2].Default = "/"
		return append(append(out, valueRules()...), tlsSpecs()...)
	case "KAFKA":
		out := account(choice("mechanism", SectionCheck, "plain", "plain", "scram-sha-256", "scram-sha-512").needs("user"),
			text("topic", SectionCheck, "orders"),
			toggle("roundtrip", SectionCheck).needs("topic").help("roundtrip.kafka"),
			text("message", SectionCheck, "ping").needs("roundtrip"),
			choice("field", SectionCheck, "", kafkaFields...).help("field.kafka"),
			text("cluster", SectionConnect, "10.0.0.12:9092,10.0.0.13:9092").help("cluster.kafka"))
		return append(append(out, valueRules()...), tlsSpecs()...)
	case "MONGODB":
		out := account(text("auth-source", SectionCheck, "admin").needs("user"),
			text("field", SectionCheck, "connections.current").help("field.mongodb").oneOf("reading"),
			text("collection", SectionCheck, "orders").oneOf("reading"),
			text("command", SectionCheck, `{"dbStats":1}`).oneOf("reading"),
			text("database", SectionCheck, "shop").needs("collection|command").help("database.mongodb"),
			text("filter", SectionCheck, `{"status":"failed"}`).needs("collection"),
			text("json-path", SectionCheck, "$.dataSize").needs("command").help("json-path.mongodb"),
			text("json-expect", SectionCheck, "up").needs("json-path"),
			text("json-expect-num", SectionCheck, "< 500").needs("json-path"),
			choice("role", SectionJudge, "", mongoRoles...).help("role.mongodb"))
		out[2].Default = "admin"
		return append(append(out, valueRules()...), tlsSpecs()...)
	case "MSSQL":
		out := account(text("database", SectionCheck, "shop").needs("user"),
			text("query", SectionCheck, "SELECT count(*) FROM orders").needs("user"))
		out = append(out, valueRules()...)
		return append(append(out, toggle("ssl", SectionConnect).needs("user,!tls").help("ssl.mssql")), tlsSpecs()...)
	case "SMTP":
		return append(login(), tlsSpecs()...)
	case "MQTT":
		out := account(text("topic", SectionCheck, "sensors/1").help("topic.mqtt"),
			toggle("roundtrip", SectionCheck).needs("topic").help("roundtrip.mqtt"),
			text("message", SectionCheck, "ping").needs("roundtrip"),
			text("keyword", SectionCheck, "online").needs("topic,!roundtrip").help("keyword.mqtt"),
			text("json-path", SectionCheck, "$.temperature").needs("topic,!roundtrip").help("json-path.mqtt"),
			text("json-expect", SectionCheck, "up").needs("json-path"),
			text("json-expect-num", SectionCheck, "< 500").needs("json-path"))
		return append(append(out, valueRules()...), tlsSpecs()...)
	case "WEBSOCKET":
		p := text("path", SectionCheck, "/socket")
		p.Default = "/"
		return append([]OptSpec{p}, tlsSpecs()...)
	case "PING":
		out := []OptSpec{
			{Key: "loss", Kind: OptPercent, Section: SectionJudge, Example: "20%", Suggest: []string{"10%", "20%", "50%"}},
			span("rtt", SectionJudge, "1ms", "1m", "", "150ms", "50ms", "100ms", "200ms", "500ms"),
			choice("value", SectionJudge, "", "loss", "jitter", "rtt").help("value.ping"),
		}
		out = append(out, valueRules()...)
		return append(out,
			whole("count", SectionConnect, "1", "20", "times", "3", "5"),
			whole("size", SectionConnect, "0", "1400", "bytes", "32", "64"),
			span("echo-timeout", SectionConnect, "100ms", "1m", "", "1s", "500ms", "1s", "2s"),
			text("source", SectionConnect, "192.168.1.10"),
			OptSpec{Key: "fallback", Kind: OptSwitch, Section: SectionConnect, Values: []string{"tcp", "off"}, Default: "tcp"})
	case "UDP":
		tpl := choice("template", SectionCheck, "", "raw", "l1", "echo", "dns", "ntp", "time", "snmp", "snmptrap", "syslog", "tftp", "sunrpc", "sip", "a2s")
		out := []OptSpec{tpl}
		raw := each(NeedRawUDP, slices.Clone(rawReply)...)
		for i := range raw {
			if raw[i].Key == "expect" {
				raw[i] = raw[i].help("expect.udp").usual("any", "none")
			}
		}
		out = append(out, raw...)
		return append(out,
			whole("expect-len", SectionJudge, "1", "65535", "bytes", "", "48").needs(NeedRawUDP),
			hostCheckSpec.needs(NeedRawUDP),
			choice("accept-from", SectionConnect, "connected", "connected", "same-ip", "any-port").needs(NeedRawUDP),
			whole("src-port", SectionConnect, "1", "65535", "", "", "1024").needs(NeedRawUDP))
	case "DNS":
		return []OptSpec{
			text("query", SectionCheck, "www.example.com"),
			choice("qtype", SectionCheck, "A", "A", "AAAA", "CNAME", "MX", "NS", "TXT", "SOA", "PTR", "SRV", "CAA").needs("query"),
			text("expect", SectionJudge, "203.0.113.10").needs("query"),
			text("expect-all", SectionJudge, "10.0.0.1,10.0.0.2").needs("query"),
			choice("rcode", SectionJudge, "NOERROR", "NOERROR", "NXDOMAIN", "SERVFAIL", "REFUSED"),
			whole("min-answers", SectionJudge, "0", "1000", "", "", "2"),
			whole("ttl-min", SectionJudge, "0", "2147483647", "seconds", "", "60").needs("query"),
			whole("ttl-max", SectionJudge, "0", "2147483647", "seconds", "", "300").needs("query"),
			whole("max-cname", SectionJudge, "0", "16", "times", "8", "2").needs("query"),
			toggle("aa", SectionJudge),
			{Key: "recurse", Kind: OptSwitch, Section: SectionConnect, Default: "yes"},
		}
	case "NTP":
		return []OptSpec{
			span("max-offset", SectionJudge, "1ms", "24h", "", "500ms", "100ms", "500ms", "1s", "5s"),
			whole("max-stratum", SectionJudge, "1", "16", "", "15", "4"),
		}
	case "SNMP":
		out := []OptSpec{
			choice("version", SectionCheck, "2c", "1", "2c", "3", "3-discovery"),
			secret("community", "example-community").needs("version=2c|1"),
			text("user", SectionCheck, "monitor").needs("version=3").must(),
			choice("auth", SectionCheck, "", "md5", "sha", "sha256", "sha512").needs("version=3"),
			secret("auth-pass", "example-password").atLeast("8").needs("auth").must(),
			choice("priv", SectionCheck, "", "des", "aes").needs("auth"),
			secret("priv-pass", "example-password").atLeast("8").needs("priv").must(),
			text("oid", SectionCheck, "1.3.6.1.2.1.1.3.0").needs("version=2c|1|3").oneOf("read"),
			text("port", SectionCheck, "Gi0/1").needs("version=2c|1|3").oneOf("read"),
			text("sensor", SectionCheck, "Inlet").needs("version=2c|1|3").oneOf("read"),
			choice("value", SectionCheck, "", "util", "in", "out").needs("port").help("value.snmp"),
			whole("if-index", SectionCheck, "1", "2147483647", "", "", "5").needs("port"),
			choice("profile", SectionCheck, "entity", "entity", "huawei", "h3c", "cisco").needs("sensor"),
			text("expect", SectionJudge, "Linux").needs("oid").help("expect.snmp"),
			text("expect-num", SectionJudge, "> 0").needs("oid"),
			choice("assert-match", SectionJudge, "all", "all", "any").needs(NeedAssert),
		}
		return append(out, valueRules()...)
	case "SYSLOG":
		return []OptSpec{hostCheckSpec}
	case "RADIUS":
		return []OptSpec{secret("secret", "example-secret").must()}
	case "DOCKER":
		return []OptSpec{
			toggle("health", SectionJudge).needs("!job"),
			span("start-grace", SectionJudge, "0s", "1h", "30s", "1m", "10s", "30s", "1m", "5m").needs("health"),
			toggle("job", SectionJudge).needs("!health"),
			span("max-runtime", SectionJudge, "1s", "24h", "1h", "30m", "10m", "30m", "1h", "6h").needs("job"),
			text("socket", SectionConnect, "/var/run/docker.sock"),
		}
	case "DOMAIN":
		return []OptSpec{
			whole("days", SectionJudge, "0", "3650", "days", "30", "60"),
			whole("critical-days", SectionJudge, "0", "3650", "days", "7", "14"),
			text("rdap", SectionConnect, "https://rdap.example.net/"),
			text("whois", SectionConnect, "whois.example.net"),
			text("proxy", SectionConnect, "http://10.0.0.8:3128").help("proxy.domain"),
		}
	case "EXEC":
		return []OptSpec{text("args", SectionCheck, "-w 20% -c 10%"), text("address", SectionCheck, "10.0.0.21")}
	case "SERVICE":
		return []OptSpec{choice("manager", SectionCheck, "system", "system", "pm2"), text("address", SectionCheck, "10.0.0.21").help("address.host")}
	case "TAILSCALE":
		return []OptSpec{whole("count", SectionConnect, "1", "5", "times", "1", "3"), text("address", SectionConnect, "10.0.0.21").help("address.host")}
	case "MANUAL":
		return []OptSpec{choice("status", SectionCheck, "", "up", "down").must().example("up"), text("message", SectionCheck, "Planned work until 18:00")}
	case "COMPOSITE":
		return []OptSpec{
			{Key: "members", Kind: OptMonitors, Section: SectionCheck, Required: true, Example: "core-gw,web-1"},
			whole("need", SectionJudge, "1", "2", "", "", "1"),
		}
	case "PUSH":
		return []OptSpec{
			span("period", SectionCheck, "1s", "366d", "", "24h", "5m", "1h", "24h", "7d"),
			span("grace", SectionCheck, "0s", "30d", "", "2h", "1m", "5m", "30m", "2h"),
			span("max-age", SectionJudge, "1s", "24h", "", "15m", "5m", "15m", "1h"),
		}
	}
	return nil
}

func (s OptSpec) example(v string) OptSpec { s.Example = v; return s }

// udpTypes are the types that check over UDP.
var udpTypes = []string{"UDP", "DNS", "NTP", "SNMP", "SYSLOG", "SIP", "RADIUS", "STEAM"}

// localTypes reach nothing over the network by an address of their own.
var localTypes = []string{"DOCKER", "DOMAIN", "EXEC", "SERVICE", "TAILSCALE", "MANUAL", "COMPOSITE", "PUSH"}

// OptionSpecs describes every option a monitor of typ takes in the form:
// the check's own ones, those of every check over the network, and the
// monitor's own timing and alerting where they apply to the type. A push
// monitor waits instead of checking, so it has no timeout, attempts or
// latency; a domain registration has no latency either.
func OptionSpecs(typ string) []OptSpec {
	out := slices.Clone(typeSpecs(typ))
	udp, net := slices.Contains(udpTypes, typ), !slices.Contains(localTypes, typ)
	if udp {
		out = append(out, whole("retransmit", SectionConnect, "0", "5", "times", "1", "2"))
	}
	if net {
		out = append(out, choice("family", SectionConnect, "", "4", "6"))
	}
	if udp {
		// Answers that can be used to reflect traffic at someone are only
		// asked of servers marked as one's own.
		out = append(out, toggle("authorized", SectionConnect))
	}
	if net {
		out = append(out, toggle("allow-metadata", SectionConnect))
	}
	if typ != "PUSH" && typ != "COMPOSITE" && typ != "MANUAL" {
		timeout := span("timeout", SectionTiming, "100ms", "10m", "", "10s", "2s", "5s", "10s", "30s", "1m")
		if typ != "DOMAIN" {
			// Slower than this is shown as slow.
			out = append(out, span("degraded", SectionJudge, "1ms", "10m", "", "800ms", "300ms", "500ms", "1s", "3s"))
		}
		out = append(out, timeout,
			span("retry", SectionTiming, "500ms", "720h", "", "30s", "5s", "15s", "30s", "1m"),
			whole("attempts", SectionTiming, "1", "100", "times", "", "5"),
			whole("recover-attempts", SectionTiming, "1", "100", "times", "", "2"))
	}
	if net || typ == "DOCKER" {
		out = append(out, choice("scope", SectionAlert, "auto", "auto", "lan", "wan"))
	}
	if net {
		out = append(out, choice("on-filtered", SectionAlert, "fail", "fail", "abstain"))
	}
	return append(out,
		OptSpec{Key: "parent", Kind: OptMonitors, Section: SectionAlert, Example: "core-gw"},
		text("handler", SectionAlert, "restart.sh $SERVICESTATE$"))
}

// Applies reports whether needs holds for a monitor's options. The
// conditions about the target or the reading (@…) are taken as met.
func Applies(needs string, specs []OptSpec, opts map[string]string) bool {
	val := func(k string) string {
		if v := opts[k]; v != "" {
			return v
		}
		for _, s := range specs {
			if s.Key == k {
				return s.Default
			}
		}
		return ""
	}
	set := func(k string) bool {
		v := val(k)
		return opts[k] != "" && v != "no" && v != "off"
	}
	for _, n := range strings.Split(needs, ",") {
		switch k, want, eq := strings.Cut(n, "="); {
		case n == "" || strings.HasPrefix(n, "@"):
		case strings.HasPrefix(n, "!"):
			if set(n[1:]) {
				return false
			}
		case eq:
			if !slices.Contains(strings.Split(want, "|"), val(k)) {
				return false
			}
		default:
			if !slices.ContainsFunc(strings.Split(n, "|"), set) {
				return false
			}
		}
	}
	return true
}

// How an option stopped a monitor from loading.
const (
	FaultMissing  = "missing"  // it is required and not set
	FaultTogether = "together" // it cannot be set along with Other
	FaultValue    = "value"    // its value is not one it takes
	FaultOther    = "other"    // it does not go with something else set
)

// OptFault is the option a refused monitor was refused for.
type OptFault struct {
	Spec  OptSpec
	Fault string
	Other string
}

// FindFault names the option of a monitor of typ that the validation's
// refusal why is about, or false when it is about none (the target, the
// name). It only explains a refusal; it never makes one.
func FindFault(typ string, opts map[string]string, why string) (OptFault, bool) {
	specs := OptionSpecs(typ)
	group := func(g string) (keys []string) {
		for _, s := range specs {
			if s.OneOf == g && opts[s.Key] != "" {
				keys = append(keys, s.Key)
			}
		}
		return keys
	}
	for _, s := range specs {
		if s.Required && opts[s.Key] == "" && mention(why, s.Key) > 0 && Applies(s.Needs, specs, opts) &&
			(s.OneOf == "" || len(group(s.OneOf)) == 0) {
			return OptFault{Spec: s, Fault: FaultMissing}, true
		}
	}
	best, score, named := OptSpec{}, 0, 0
	for _, s := range specs {
		m := mention(why, s.Key)
		if m > 0 && opts[s.Key] != "" {
			named++
		}
		if m > score && opts[s.Key] != "" {
			best, score = s, m
		}
	}
	if score == 0 {
		// Some refusals quote the value instead of naming its option.
		for _, s := range specs {
			if v := opts[s.Key]; v != "" && s.Kind != OptSecret && strings.Contains(why, strconv.Quote(v)) {
				best, score, named = s, 1, 1
				break
			}
		}
	}
	if score == 0 {
		return OptFault{}, false
	}
	if best.OneOf != "" {
		for _, k := range group(best.OneOf) {
			if k != best.Key && mention(why, k) > 0 {
				return OptFault{Spec: best, Fault: FaultTogether, Other: k}, true
			}
		}
	}
	if !best.takes(opts[best.Key]) || (named == 1 && slices.Contains([]string{OptText, OptLong, OptHeaders, OptSecret}, best.Kind)) {
		return OptFault{Spec: best, Fault: FaultValue}, true
	}
	return OptFault{Spec: best, Fault: FaultOther}, true
}

// takes reports whether v lies within what the table says of the option.
func (s OptSpec) takes(v string) bool {
	switch s.Kind {
	case OptSwitch:
		if len(s.Values) > 0 {
			return slices.Contains(s.Values, v)
		}
		_, err := opts{s.Key: v}.boolOpt(s.Key, false)
		return err == nil
	case OptChoice:
		return slices.ContainsFunc(s.Values, func(x string) bool { return strings.EqualFold(x, v) })
	case OptInt:
		lo, _ := strconv.Atoi(s.Min)
		hi, _ := strconv.Atoi(s.Max)
		_, err := opts{s.Key: v}.intOpt(s.Key, 0, lo, hi)
		return err == nil
	case OptDuration:
		d, err := parseDuration(v)
		if err != nil || d < 0 {
			return false
		}
		if lo, err := parseDuration(s.Min); err == nil && d < lo {
			return false
		}
		if hi, err := parseDuration(s.Max); err == nil && d > hi {
			return false
		}
	case OptPercent:
		_, err := opts{s.Key: v}.percent(s.Key, 0)
		return err == nil
	case OptSecret:
		n, _ := strconv.Atoi(s.Min)
		return len(v) >= n || strings.Contains(v, "${")
	}
	return true
}

// mention rates how plainly msg speaks of option key: 3 at its start, 2
// written as key=, 1 as a word of the sentence, 0 not at all.
func mention(msg, key string) int {
	part := func(c byte) bool { return c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' }
	best := 0
	for i := 0; ; {
		j := strings.Index(msg[i:], key)
		if j < 0 {
			return best
		}
		at, end := i+j, i+j+len(key)
		i = end
		if at > 0 && part(msg[at-1]) || end < len(msg) && part(msg[end]) {
			continue
		}
		switch {
		case at == 0:
			return 3
		case end < len(msg) && msg[end] == '=':
			best = max(best, 2)
		default:
			best = max(best, 1)
		}
	}
}
