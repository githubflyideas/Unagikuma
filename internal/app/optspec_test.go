package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// The option table (probe.OptionSpecs) is what the monitor form is built
// from. These tests hold every line of it against the validation that
// reads monitors.conf: a limit, a choice, an example or a required mark
// that says something else than the program does is a failure here, not a
// surprise for the person filling in the form.

var specTargets = map[string]string{
	"HTTP": "https://example.com/", "APP": "http://10.0.0.5", "TCP": "10.0.0.5:9999", "UDP": "10.0.0.5:9999", "DOMAIN": "example.com",
	"EXEC": "check_x", "SERVICE": "nginx", "DOCKER": "web", "TAILSCALE": "nas", "PUSH": "", "MANUAL": "", "COMPOSITE": "",
}

func specTarget(typ string) string {
	if t, ok := specTargets[typ]; ok {
		return t
	}
	return "10.0.0.5"
}

// specErrors loads one monitor with opts and returns its errors.
func specErrors(t *testing.T, typ string, opts map[string]string) []string {
	t.Helper()
	spec := config.RecordSpec{Name: "x", Type: typ, Target: specTarget(typ)}
	keys := make([]string, 0, len(opts))
	for k := range opts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		spec.Opts = append(spec.Opts, config.Opt{Key: k, Value: opts[k]})
	}
	text := "$FILE revision=2026122401 interval=1h timeout=5s\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\ncore-gw IN TCP 10.0.0.1:80\nweb-1 IN TCP 10.0.0.2:80\n" + spec.Render() + "\n"
	_, _, diags := config.Load("t.conf", []byte(text), config.Options{ValidateMonitor: ValidateMonitor})
	var out []string
	for _, d := range diags {
		if d.Severity == config.SevError {
			out = append(out, d.Msg)
		}
	}
	return out
}

// specBase is a monitor of typ in which option s makes sense: the type's
// required options, what s needs, and a number to judge for the rules.
func specBase(t *testing.T, typ string, s probe.OptSpec) map[string]string {
	t.Helper()
	specs := map[string]probe.OptSpec{}
	for _, x := range probe.OptionSpecs(typ) {
		specs[x.Key] = x
	}
	out := map[string]string{}
	oneOf := map[string]bool{}
	if s.OneOf != "" {
		oneOf[s.OneOf] = true
	}
	for _, x := range probe.OptionSpecs(typ) {
		if !x.Required || x.Needs != "" || x.Key == s.Key {
			continue
		}
		if x.OneOf != "" {
			if oneOf[x.OneOf] {
				continue
			}
			oneOf[x.OneOf] = true
		}
		out[x.Key] = x.Example
	}
	var need func(string)
	need = func(needs string) {
		for _, n := range strings.Split(needs, ",") {
			switch {
			case n == "" || strings.HasPrefix(n, "!") || n == probe.NeedHTTPS || n == probe.NeedRawUDP:
			case n == probe.NeedNumber:
				switch typ {
				case "HTTP":
					out["json-path"] = "$.n"
				case "SNMP":
					out["oid"] = "1.3.6.1.2.1.1.3.0"
				case "PING":
					out["value"] = "loss"
				case "REDIS":
					out["field"] = "connected_clients"
				case "POSTGRES", "MYSQL", "MSSQL":
					out["user"], out["query"] = "u", "SELECT 1"
				case "ORACLE":
					out["user"], out["password"], out["query"] = "u", "p", "SELECT 1 FROM DUAL"
				case "AMQP":
					out["user"], out["queue"] = "u", "q"
				case "MQTT":
					out["topic"] = "t"
				case "MONGODB":
					out["user"], out["field"] = "u", "connections.current"
				}
			case n == probe.NeedAssert:
				if typ == "SNMP" {
					out["oid"] = "1.3.6.1.2.1.1.3.0"
				}
				out["assert.1"] = "contains up"
			case n == probe.NeedLabels:
				out["app"] = "metrics"
			case strings.Contains(n, "="):
				k, v, _ := strings.Cut(n, "=")
				v, _, _ = strings.Cut(v, "|")
				out[k] = v
				need(specs[k].Needs)
			default:
				n, _, _ = strings.Cut(n, "|") // one of them is enough
				x := specs[n]
				switch {
				case x.Kind == probe.OptSwitch:
					out[n] = x.On()
				case x.Example == "":
					out[n] = x.Values[0]
				default:
					out[n] = x.Example
				}
				need(x.Needs)
			}
		}
	}
	need(s.Needs)
	delete(out, s.Key)
	if typ == "SNMP" && out["version"] == "3" && s.Key != "user" {
		out["user"] = "u" // SNMPv3 needs one; the older versions refuse it
	}
	// SNMPv3 passwords go with their algorithm.
	if out["auth"] != "" && s.Key != "auth-pass" {
		out["auth-pass"] = "12345678"
	}
	if out["priv"] != "" && s.Key != "priv-pass" {
		out["priv-pass"] = "12345678"
	}
	if typ == "ORACLE" && s.Key != "password" && (out["user"] != "" || s.Key == "user") {
		out["password"] = "p" // Oracle has no login without one
	}
	switch s.Key {
	case "auth":
		out["auth-pass"] = "12345678"
	case "priv":
		out["priv-pass"] = "12345678"
	case "collection", "filter": // it is in a database
		out["database"] = "shop"
	case "critical-days":
		out["days"] = "3650" // it must not be more than days
	}
	return out
}

func specWith(base map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for a, b := range base {
		if a != k {
			out[a] = b
		}
	}
	return out
}

// Every option the console offers for a type is described, once, and
// nothing is described that the type does not offer.
func TestOptionSpecsCoverEveryOption(t *testing.T) {
	for _, typ := range config.MonitorTypes() {
		seen := map[string]bool{}
		for _, s := range probe.OptionSpecs(typ) {
			if seen[s.Key] {
				t.Errorf("%s: %s is described twice", typ, s.Key)
			}
			seen[s.Key] = true
			if s.Kind == "" || s.Section == "" {
				t.Errorf("%s: %s has no kind or section: %+v", typ, s.Key, s)
			}
			if s.Kind == probe.OptChoice && len(s.Values) < 2 {
				t.Errorf("%s: %s is a choice of %v", typ, s.Key, s.Values)
			}
			if s.Kind != probe.OptChoice && s.Kind != probe.OptSwitch && s.Example == "" {
				t.Errorf("%s: %s has no example", typ, s.Key)
			}
		}
		for _, k := range probe.OptionsFor(typ) {
			if !seen[k] {
				t.Errorf("%s: %s is offered and not described", typ, k)
			}
		}
	}
}

// A monitor with only the options marked required loads, and none of
// them can be left out.
func TestOptionSpecsRequired(t *testing.T) {
	for _, typ := range config.MonitorTypes() {
		all := specBase(t, typ, probe.OptSpec{})
		if e := specErrors(t, typ, all); len(e) > 0 {
			t.Errorf("%s with %v is refused: %v", typ, all, e)
		}
		// Required once another option is set, as a password is with a user.
		for _, s := range probe.OptionSpecs(typ) {
			if !s.Required || s.Needs == "" {
				continue
			}
			base := specBase(t, typ, s)
			if e := specErrors(t, typ, specWith(base, s.Key, s.Example)); len(e) > 0 {
				t.Errorf("%s %s with %v is refused: %v", typ, s.Key, base, e)
			}
			if len(specErrors(t, typ, base)) == 0 {
				t.Errorf("%s: %s is marked required with %v and may be left out", typ, s.Key, base)
			}
		}
		for k := range all {
			less := map[string]string{}
			for a, b := range all {
				if a != k {
					less[a] = b
				}
			}
			if len(specErrors(t, typ, less)) == 0 {
				t.Errorf("%s: %s is marked required and may be left out", typ, k)
			}
		}
	}
}

// What the table shows as an example, a default or a choice is accepted;
// a value past a limit, or not in the list, is refused.
func TestOptionSpecsMatchTheValidation(t *testing.T) {
	checked := 0
	for _, typ := range config.MonitorTypes() {
		for _, s := range probe.OptionSpecs(typ) {
			base := specBase(t, typ, s)
			ok := func(what, v string) {
				t.Helper()
				checked++
				opts := specWith(base, s.Key, v)
				if typ == "SNMP" && s.Key == "version" && v == "3" {
					opts["user"] = "u"
				}
				if e := specErrors(t, typ, opts); len(e) > 0 {
					t.Errorf("%s %s: %s %q is refused: %v", typ, s.Key, what, v, e)
				}
			}
			bad := func(what, v string) {
				t.Helper()
				checked++
				if len(specErrors(t, typ, specWith(base, s.Key, v))) == 0 {
					t.Errorf("%s %s: %s %q is accepted", typ, s.Key, what, v)
				}
			}
			if s.Example != "" {
				ok("the example", s.Example)
			}
			if s.Default != "" {
				ok("the default", s.Default)
			}
			for _, v := range s.Values {
				// The time of a round trip is a number when one is made.
				if with := specWith(base, "roundtrip", "yes"); v == "roundtrip" {
					if typ == "KAFKA" {
						with["topic"] = "t"
					}
					if e := specErrors(t, typ, specWith(with, s.Key, v)); len(e) > 0 {
						t.Errorf("%s %s: %q is refused: %v", typ, s.Key, v, e)
					}
					continue
				}
				ok("the value", v)
			}
			switch s.Kind {
			case probe.OptChoice, probe.OptSwitch:
				bad("a value not in the list", "no-such-value")
			case probe.OptInt:
				lo, hi := s.Min, s.Max
				ok("the lower limit", lo)
				ok("the upper limit", hi)
				l, _ := strconv.Atoi(lo)
				h, _ := strconv.ParseInt(hi, 10, 64)
				bad("below the lower limit", strconv.Itoa(l-1))
				bad("above the upper limit", strconv.FormatInt(h+1, 10))
				bad("a word", "many")
			case probe.OptDuration:
				bad("a word", "soon")
				if s.Min == "" || s.Max == "" {
					t.Errorf("%s %s: a time without limits", typ, s.Key)
				}
				if s.Min != "" {
					ok("the lower limit", s.Min)
				}
				// Large enough to run over: it must not come out small.
				bad("a time too large to hold", "18446744074")
				if s.Min != "0s" && s.Key != "degraded" {
					bad("no time at all", "0s")
				}
				if s.Max != "" && s.Key != "timeout" {
					ok("the upper limit", s.Max)
				}
				if s.Max != "" {
					bad("above the upper limit", "9000h")
				}
			case probe.OptPercent:
				bad("a word", "some")
			}
		}
	}
	if checked < 1500 {
		t.Errorf("only %d values were checked", checked)
	}
	t.Logf("%d values checked", checked)
}

// Credentials are marked so: the form masks them and the server stores
// them encrypted.
func TestOptionSpecsMarkCredentials(t *testing.T) {
	secret := []string{"password", "secret", "key", "community", "auth-pass", "priv-pass", "basic", "bearer"}
	for _, typ := range config.MonitorTypes() {
		for _, s := range probe.OptionSpecs(typ) {
			if got, want := s.Kind == probe.OptSecret, slices.Contains(secret, s.Key); got != want {
				t.Errorf("%s: %s: credential %v, want %v", typ, s.Key, got, want)
			}
		}
	}
}
