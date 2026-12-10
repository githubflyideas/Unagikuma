package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
)

func TestConfigRefusesAFloodOfOneHost(t *testing.T) {
	var b strings.Builder
	b.WriteString("@ IN SOA unagikuma. admin.localhost. ( 2026102801 1s 500ms 300ms 1 )\n")
	for i := 0; i < 130; i++ {
		fmt.Fprintf(&b, "web%d IN TCP db.example.net:%d\n", i, 1000+i)
	}
	_, _, diags := config.Load("monitors.conf", []byte(b.String()), config.Options{ValidateMonitor: ValidateMonitor, ValidateTargets: ValidateTargets})
	found := false
	for _, d := range diags {
		if d.Severity == config.SevError && strings.Contains(d.Msg, "db.example.net") && strings.Contains(d.Msg, "per second") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no error naming the host; diagnostics: %v", diags)
	}
	// A hundred on different hosts, or on this machine, load.
	b.Reset()
	b.WriteString("@ IN SOA unagikuma. admin.localhost. ( 2026102801 1s 500ms 300ms 1 )\n")
	for i := 0; i < 130; i++ {
		fmt.Fprintf(&b, "web%d IN TCP 127.0.0.1:%d\n", i, 1000+i)
	}
	_, _, diags = config.Load("monitors.conf", []byte(b.String()), config.Options{ValidateMonitor: ValidateMonitor, ValidateTargets: ValidateTargets})
	for _, d := range diags {
		if d.Severity == config.SevError {
			t.Fatalf("loopback refused: %v", d)
		}
	}
}
