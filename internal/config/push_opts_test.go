package config

import (
	"strings"
	"testing"
)

// Value rules and unknown options on a PUSH monitor are errors: nothing
// would ever judge them.
func TestPushRefusesCheckOptions(t *testing.T) {
	for _, line := range []string{"p IN PUSH period=1m warn=5", "p IN PUSH period=1m crit=banana", "p IN PUSH period=1m totally-unknown=1"} {
		_, _, d := Load("monitors.conf", []byte("$FILE revision=1\n"+line+"\n"), Options{})
		if !HasErrors(d) || !strings.Contains(diagText(d), "PUSH monitor takes no") {
			t.Errorf("%q accepted: %v", line, d)
		}
	}
	_, _, d := Load("monitors.conf", []byte("$FILE revision=1\np IN PUSH period=1m grace=30s title=\"Backup\"\n"), Options{})
	if HasErrors(d) {
		t.Fatalf("plain push refused: %v", d)
	}
}

func diagText(d []Diagnostic) string {
	var b strings.Builder
	for _, x := range d {
		b.WriteString(x.Msg + "\n")
	}
	return b.String()
}

// A service target written as a URL gets one clear error, not a second one
// about a type nothing could be checked for.
func TestServiceTargetAsURLOneError(t *testing.T) {
	_, _, d := Load("monitors.conf", []byte("$FILE revision=1\ndb IN POSTGRES postgres://app@10.0.0.5:5432/app query=\"SELECT 1\"\n"), Options{})
	n := 0
	for _, x := range d {
		if x.Severity == SevError {
			n++
			if !strings.Contains(x.Msg, "host and port only") {
				t.Errorf("unhelpful: %s", x.Msg)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d errors: %v", n, d)
	}
}

// max-age= is bounded, refused when out of range or on another type,
// and carried to the monitor.
func TestPushMaxAge(t *testing.T) {
	_, cfg, d := Load("monitors.conf", []byte("$FILE revision=1\np IN PUSH period=1m max-age=90s\n"), Options{})
	if HasErrors(d) {
		t.Fatalf("max-age=90s refused: %v", d)
	}
	if m := cfg.FindMonitor("p"); m == nil || m.MaxAge.Seconds() != 90 {
		t.Fatalf("max-age not carried: %+v", m)
	}
	for _, line := range []string{
		"p IN PUSH period=1m max-age=0s",
		"p IN PUSH period=1m max-age=500ms",
		"p IN PUSH period=1m max-age=25h",
		"p IN PUSH period=1m max-age=soon",
		"p IN TCP 192.0.2.1:22 max-age=1m",
	} {
		_, _, d := Load("monitors.conf", []byte("$FILE revision=1\n"+line+"\n"), Options{})
		if !HasErrors(d) || !strings.Contains(diagText(d), "max-age") {
			t.Errorf("%q accepted: %v", line, d)
		}
	}
}
