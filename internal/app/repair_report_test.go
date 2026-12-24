package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// In repair mode nothing is monitored, so the daily report must not say
// everything is fine; it says so again once the file is fixed.
func TestRepairModeReportIsNotOK(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "monitors.conf"), []byte(brokenConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{DataDir: dir, Probe: (&fakeProbes{fail: map[string]bool{}}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	defer func() { cancel(); <-done }()
	if !a.InRepair() {
		t.Fatal("InRepair = false in repair mode")
	}
	if r := a.Engine().DailyReport(); r.OK {
		t.Fatalf("repair mode report says OK: %q", r.Title)
	}
	if _, err := a.SaveConfig([]byte(testConfig), a.Config().ETag(), "test", "fix"); err != nil {
		t.Fatal(err)
	}
	if a.InRepair() {
		t.Fatal("InRepair still true after the fix")
	}
	if r := a.Engine().DailyReport(); strings.Contains(r.Title, "monitors.conf") {
		t.Fatalf("report after the fix still says broken: %q", r.Title)
	}
}
