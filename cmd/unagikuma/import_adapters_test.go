package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/store"
)

func TestAdapterImportCLI(t *testing.T) {
	for _, source := range []string{"gatus", "checkmate"} {
		t.Run(source, func(t *testing.T) {
			dir := t.TempDir()
			data := filepath.Join(dir, "data")
			report := filepath.Join(dir, "reports")
			ext := ".json"
			if source == "gatus" {
				ext = ".yaml"
			}
			input := filepath.Join("..", "..", "internal", "importer", "testdata", source+ext)
			if err := runImport([]string{source, "--dry-run", "--data", data, "--report", report, input}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(data, "monitors.conf")); !os.IsNotExist(err) {
				t.Fatal("dry-run wrote configuration")
			}
			if err := runImport([]string{source, "--data", data, "--report", report, input}); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(data, "monitors.conf")
			raw, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			_, cfg, ds := config.Load(p, raw, config.Options{})
			if config.HasErrors(ds) {
				t.Fatal(ds)
			}
			m := cfg.FindMonitor(source + "-example")
			if m == nil || !m.Disabled {
				t.Fatalf("monitor %+v", m)
			}
			// A second run of the same import is safe: it finds everything
			// already here and changes nothing.
			if err := runImport([]string{source, "--data", data, "--report", report, input}); err != nil {
				t.Fatalf("second run: %v", err)
			}
			again, _ := os.ReadFile(p)
			if string(again) != string(raw) {
				t.Fatal("a second run changed the config")
			}
		})
	}
}

// A failed import into a new directory leaves its databases but no
// monitors.conf; once the input is fixed, the import still works.
func TestImportRetryAfterFailedFreshImport(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	report := filepath.Join(dir, "reports")
	bad := filepath.Join(dir, "bad.db")
	if err := os.WriteFile(bad, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runImport([]string{"kuma", "--data", data, "--report", report, bad}); err == nil {
		t.Fatal("a broken input imported")
	}
	if _, err := os.Stat(filepath.Join(data, "monitors.conf")); !os.IsNotExist(err) {
		t.Fatal("a failed import wrote configuration")
	}
	if _, err := os.Stat(filepath.Join(data, "core.db")); err != nil {
		t.Skip("no databases left behind: nothing to retry over")
	}
	good := filepath.Join("..", "..", "internal", "importer", "testdata", "kuma-v2.db")
	if err := runImport([]string{"kuma", "--data", data, "--report", report, good}); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "monitors.conf")); err != nil {
		t.Fatal("retry wrote no configuration")
	}
}

// A data directory a server has run on keeps refusing a missing
// monitors.conf: that is a lost configuration, not a new installation.
func TestImportRefusesLostConfig(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	st, err := store.Open(data, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	good := filepath.Join("..", "..", "internal", "importer", "testdata", "kuma-v2.db")
	if err := runImport([]string{"kuma", "--data", data, "--report", filepath.Join(dir, "r"), good}); err == nil {
		t.Fatal("imported over a lost monitors.conf")
	}
}
