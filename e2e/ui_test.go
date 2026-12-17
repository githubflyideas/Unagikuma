//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestUI runs the browser tests in ui.mjs (Node and Playwright) against a
// fresh server. Without them it is skipped, unless UNAGIKUMA_E2E_UI=1.
func TestUI(t *testing.T) {
	need := os.Getenv("UNAGIKUMA_E2E_UI") == "1"
	if err := exec.Command("node", "-e", "require.resolve('playwright')").Run(); err != nil {
		if need {
			t.Fatalf("node with playwright is required: %v", err)
		}
		t.Skip("node with playwright not found")
	}
	s := start(t, "ui", fmt.Sprintf(soa, "ui")+"$SET api.login-rate=100/s\n"+`public IN STATUSPAGE "Public status" select="type:TCP"`+"\n"+
		// Failures are delivered, so the pages show channel statistics.
		"alerts IN CHANNEL log\ndefault IN POLICY chain=alerts\n")
	out := os.Getenv("UNAGIKUMA_E2E_OUT")
	if out == "" {
		out = t.TempDir()
	}
	cfg, _ := filepath.Abs("../internal/importer/testdata/nagios.cfg")
	cmd := exec.Command("node", "ui.mjs", s.url(""), out, cfg)
	b, err := cmd.CombinedOutput()
	t.Logf("\n%s", b)
	if err != nil {
		t.Fatalf("browser tests failed (screenshots in %s)", out)
	}
}

const localeBind = `
public IN STATUSPAGE "Public status" select="type:TCP"
web IN HTTP http://192.168.1.10/ title="Web site" group=public
db IN TCP 192.168.1.20:5432 title="Database primary"
pay IN HTTP https://pay.example.com/checkout title="Payment gateway"
`

// TestUILocales checks every language: the Modern Dashboard menu stays
// on one row at 1024 and 1280; in every style the monitor list fits its
// card without a sideways scroll, every column shown lies inside it, the
// header elements do not overlap and the search box and brand line end in
// an ellipsis when cut. At 1280 the version is fully visible and table
// headers, navigation, tabs, chips and buttons stay on one line.
// Screenshots are written to UNAGIKUMA_E2E_OUT when set.
func TestUILocales(t *testing.T) {
	need := os.Getenv("UNAGIKUMA_E2E_UI") == "1"
	if err := exec.Command("node", "-e", "require.resolve('playwright')").Run(); err != nil {
		if need {
			t.Fatalf("node with playwright is required: %v", err)
		}
		t.Skip("node with playwright not found")
	}
	s := start(t, "ui-locales", fmt.Sprintf(soa, "ui-locales")+localeBind)
	out := os.Getenv("UNAGIKUMA_E2E_OUT")
	if out == "" {
		out = t.TempDir()
	}
	cmd := exec.Command("node", "locales.mjs", s.url(""), out)
	b, err := cmd.CombinedOutput()
	t.Logf("\n%s", b)
	if err != nil {
		t.Fatalf("locale layout tests failed (screenshots in %s)", out)
	}
}

// TestUINagiosFiles runs nagios-files.cjs: the import tab appends,
// removes and invalidates Nagios files, and preview/apply send the
// named files together. It renders the real tab against a stub API,
// so no server is started.
func TestUINagiosFiles(t *testing.T) {
	need := os.Getenv("UNAGIKUMA_E2E_UI") == "1"
	if err := exec.Command("node", "-e", "require.resolve('playwright')").Run(); err != nil {
		if need {
			t.Fatalf("node with playwright is required: %v", err)
		}
		t.Skip("node with playwright not found")
	}
	cmd := exec.Command("node", "e2e/nagios-files.cjs")
	cmd.Dir = ".."
	b, err := cmd.CombinedOutput()
	t.Logf("\n%s", b)
	if err != nil {
		t.Fatalf("nagios file browser tests failed")
	}
}

// TestAPICSRFRetry runs api-csrf.mjs: the UI client retries a write once
// on csrf_invalid with the refreshed token and never replays other 403s.
// Plain Node, no browser or server.
func TestAPICSRFRetry(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		if os.Getenv("UNAGIKUMA_E2E_UI") == "1" {
			t.Fatalf("node is required: %v", err)
		}
		t.Skip("node not found")
	}
	cmd := exec.Command("node", "e2e/api-csrf.mjs")
	cmd.Dir = ".."
	b, err := cmd.CombinedOutput()
	t.Logf("\n%s", b)
	if err != nil {
		t.Fatalf("api csrf retry tests failed")
	}
}

// TestUIRegistrationAndEvents runs registration-events.mjs: a colour kept
// right after registering in the console, an uploaded wide logo drawn at
// full height in every style, the event search, and the time machine from
// an alert held back by the notification limit (max=1, so the failing
// monitor "down" reaches it with its first notification).
func TestUIRegistrationAndEvents(t *testing.T) {
	need := os.Getenv("UNAGIKUMA_E2E_UI") == "1"
	if err := exec.Command("node", "-e", "require.resolve('playwright')").Run(); err != nil {
		if need {
			t.Fatalf("node with playwright is required: %v", err)
		}
		t.Skip("node with playwright not found")
	}
	// "up" answers: a port this test listens on.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	s := start(t, "reg", fmt.Sprintf(soa, "reg")+"$SET api.login-rate=100/s\n"+
		"alerts IN CHANNEL log\ndefault IN POLICY chain=alerts max=1\n"+
		"down IN TCP 127.0.0.1:1\n"+
		fmt.Sprintf("up IN TCP %s\n", ln.Addr()))
	dir := t.TempDir()
	b, err := json.Marshal(testLicence(t))
	if err != nil {
		t.Fatal(err)
	}
	lic := filepath.Join(dir, "test.lic")
	if err := os.WriteFile(lic, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out := os.Getenv("UNAGIKUMA_E2E_OUT")
	if out == "" {
		out = dir
	}
	cmd := exec.Command("node", "registration-events.mjs", s.url(""), out, lic)
	res, err := cmd.CombinedOutput()
	t.Logf("\n%s", res)
	if err != nil {
		t.Fatalf("browser tests failed (screenshots in %s)", out)
	}
}
