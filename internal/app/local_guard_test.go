package app

import (
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// A saved check may reach this machine only when its written aim is
// this machine: every other check runs with the dial guard on, so a
// name or a redirect cannot take it here, and a record cannot switch
// the guard off.
func TestSavedChecksGuardLocalDial(t *testing.T) {
	text := `@ IN SOA unagikuma. admin.localhost. ( 2026102801 1m 15s 5s 2 )
lan IN HTTP http://192.168.1.10/
pub IN HTTP http://192.0.2.1/ no-local=no
self IN HTTP http://127.0.0.1:8518/
named IN HTTP http://localhost:8518/
meta IN HTTP http://169.254.169.254/ allow-metadata=yes
lifted IN HTTP http://192.0.2.1/ allow-metadata=yes
proxied IN HTTP http://192.0.2.1/ proxy=http://127.0.0.1:3128
box IN DOCKER web
`
	_, cfg, diags := config.Load("monitors.conf", []byte(text), config.Options{})
	if config.HasErrors(diags) {
		t.Fatalf("load: %v", diags)
	}
	want := map[string]string{
		"lan": "yes", "pub": "yes", "self": "", "named": "",
		"meta": "yes", "lifted": "yes", "proxied": "", "box": "",
	}
	for name, guard := range want {
		m := cfg.FindMonitor(name)
		if m == nil {
			t.Fatalf("no monitor %s", name)
		}
		ms := monitorSpec(m, cfg, nil, false, nil)
		if got := ms.Probe.Opts[probe.NoLocal]; got != guard {
			t.Errorf("%s: %s=%q, want %q", name, probe.NoLocal, got, guard)
		}
	}
}
