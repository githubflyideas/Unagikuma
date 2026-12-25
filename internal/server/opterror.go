package server

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// targetExample is a target each kind of check can use, for the message
// about one it cannot.
var targetExample = map[string]string{
	"HTTP": "https://example.com/health", "APP": "http://10.0.0.5:8404", "TCP": "10.0.0.5:5432", "UDP": "10.0.0.1:ntp",
	"DOMAIN": "example.com", "EXEC": "check_disk", "SERVICE": "nginx", "DOCKER": "web", "TAILSCALE": "nas",
}

// monitorError answers a refused monitor. It names the option at fault
// ("option") and says in the caller's language what it takes, so the form
// can put the message beside the field. The diagnostics of the whole file
// stay in the answer as they were.
func (s *Server) monitorError(err error, spec config.RecordSpec) error {
	ae := s.configError(err)
	ie, ok := app.IsInvalid(err)
	if !ok {
		return ae
	}
	out, isAPI := ae.(*APIError)
	if !isAPI || out.Code != CodeInvalid {
		return ae
	}
	d, ok := errorOf(ie.Diags, spec.Name)
	if !ok {
		return ae
	}
	why := strings.TrimPrefix(d.Msg, spec.Name+": ")
	option, e := explain(spec, d.Code, why)
	if e == nil {
		e = Errorf(http.StatusBadRequest, CodeInvalid, "%s", why)
	}
	out.Message, out.format, out.args = e.Message, e.format, e.args
	out.Location = &Location{File: config.PublicFile(d.Pos.File), Line: d.Pos.Line, Col: d.Pos.Col}
	if option != "" {
		out.Extra["option"] = option
	}
	return out
}

// targetError marks a refused address as the target's fault.
func targetError(err error) error {
	err = addrAPIError(err)
	if ae, ok := err.(*APIError); ok {
		ae.Extra = map[string]any{"option": "target"}
	}
	return err
}

// errorOf is the error that names the record, or else the first one: an
// earlier monitor's error or warning is not what stopped this one.
func errorOf(diags []config.Diagnostic, name string) (config.Diagnostic, bool) {
	var first *config.Diagnostic
	for i, d := range diags {
		if d.Severity != config.SevError {
			continue
		}
		if strings.HasPrefix(d.Msg, name+": ") {
			return d, true
		}
		if first == nil {
			first = &diags[i]
		}
	}
	if first == nil {
		return config.Diagnostic{}, false
	}
	return *first, true
}

var (
	intervalMsg = regexp.MustCompile(`^(interval |invalid interval)`)
	// "user needs version=3: …", "change= judges a queue …: set queue= or …"
	withMsg   = regexp.MustCompile(`^([a-z][a-z.-]*)=? (?:needs|goes with|judges .*: set) ([a-z][a-z-]*=[a-z0-9]*)`)
	targetMsg = regexp.MustCompile(`^([A-Z]+ )?target (must|is) `)
)

// explain says which part of the monitor a refusal is about and words it;
// nil keeps the validation's own words.
func explain(spec config.RecordSpec, code, why string) (option string, e *APIError) {
	say := func(format string, args ...any) *APIError {
		return Errorf(http.StatusBadRequest, CodeInvalid, format, args...)
	}
	opts := map[string]string{}
	for _, o := range spec.Opts {
		opts[o.Key] = o.Value
	}
	switch {
	case code == "missing_target":
		return "target", say("%s is required", "target")
	case code == "duplicate_name":
		return "name", say("%s already exists", spec.Name)
	case code == "invalid_keyword" && spec.Type == "UDP":
		return "target", say("%s: invalid value; a valid example is %s", "target", targetExample["UDP"])
	case code == "invalid_target" || targetMsg.MatchString(why):
		ex := targetExample[spec.Type]
		if ex == "" {
			ex = "10.0.0.5"
		}
		return "target", say("%s: invalid value; a valid example is %s", "target", ex)
	case intervalMsg.MatchString(why):
		return "interval", say("%s: must be a time from %s to %s, such as %s", "interval", "1s", "720h", "1m")
	}
	f, ok := probe.FindFault(spec.Type, opts, why)
	if m := withMsg.FindStringSubmatch(why); m != nil && opts[m[1]] != "" && f.Fault != probe.FaultMissing {
		return m[1], say("%s applies only with %s", m[1], m[2])
	}
	if !ok {
		return "", nil
	}
	x := f.Spec
	switch f.Fault {
	case probe.FaultMissing:
		return x.Key, say("%s is required", x.Key)
	case probe.FaultTogether:
		return x.Key, say("%s and %s cannot be used together", x.Key, f.Other)
	case probe.FaultOther:
		return x.Key, nil
	}
	switch x.Kind {
	case probe.OptInt:
		return x.Key, say("%s: must be a whole number from %s to %s", x.Key, x.Min, x.Max)
	case probe.OptDuration:
		if x.Min != "" && x.Max != "" {
			return x.Key, say("%s: must be a time from %s to %s, such as %s", x.Key, x.Min, x.Max, x.Example)
		}
		return x.Key, say("%s: must be a time such as %s", x.Key, x.Example)
	case probe.OptPercent:
		return x.Key, say("%s: must be a percentage such as %s", x.Key, x.Example)
	case probe.OptChoice, probe.OptSwitch:
		vals := x.Values
		if len(vals) == 0 {
			vals = []string{"yes", "no"}
		}
		return x.Key, say("%s: must be one of %s", x.Key, strings.Join(vals, ", "))
	case probe.OptSecret:
		if x.Min != "" {
			return x.Key, say("%s: must be at least %s characters", x.Key, x.Min)
		}
	}
	if x.Example == "" {
		return x.Key, nil
	}
	if x.Key == "query" && readsDatabase(spec.Type, x.Key) {
		return x.Key, say("%s: must be one SELECT that only reads, without a second statement, a comment, INTO, a row lock or a call that changes data; a valid example is %s", x.Key, x.Example)
	}
	return x.Key, say("%s: invalid value; a valid example is %s", x.Key, x.Example)
}
