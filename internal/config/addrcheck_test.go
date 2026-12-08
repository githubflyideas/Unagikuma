package config

import (
	"strings"
	"testing"
)

// A file that already holds an impossible or ambiguous address form
// keeps loading: the form is named as a warning, never an error, so
// an upgrade cannot put an existing installation into repair mode.
// New input is refused at the door instead (quick-add, the monitor
// form, host-list import).
func TestAddressFormWarningNotError(t *testing.T) {
	src := `@ IN SOA unagikuma. admin.localhost. ( 2026102301 1s 500ms 300ms 2 )
typo    IN PING 10.0.0.256
short   IN PING 127.1
padded  IN TCP  010.0.0.1:22
nas1    IN PING nas
zone    IN TCP  [fe80::1%eth0]:22
dot     IN HTTP https://example.com./
`
	_, cfg, ds := load(t, src)
	if errs := errorsOf(ds); len(errs) != 0 {
		t.Fatalf("legacy address forms must not error: %v", errs)
	}
	var warns []string
	for _, d := range ds {
		if d.Code == "address_form" {
			if d.Severity != SevWarning {
				t.Fatalf("address_form severity = %v, want warning", d.Severity)
			}
			warns = append(warns, d.Msg)
		}
	}
	if len(warns) != 3 {
		t.Fatalf("address_form warnings = %v, want 3", warns)
	}
	joined := strings.Join(warns, "\n")
	for _, want := range []string{"10.0.0.256", "write 127.0.0.1", "write 10.0.0.1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings %q lack %q", joined, want)
		}
	}
	for _, name := range []string{"typo", "short", "padded", "nas1", "zone", "dot"} {
		if cfg.FindMonitor(name) == nil {
			t.Errorf("monitor %s missing after load", name)
		}
	}
}
