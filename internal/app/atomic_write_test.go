package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A file the cluster hands over by is written whole or not at all: a crash or
// a full disk part-way leaves the previous copy, never half of the new one.
func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")
	if err := os.WriteFile(p, []byte(strings.Repeat("old ", 100)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(p, []byte(`{"term":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != `{"term":3}` {
		t.Fatalf("content %q", b)
	}
	if fi, _ := os.Stat(p); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 { // Windows has no Unix modes
		t.Fatalf("mode %v, want 0600", fi.Mode().Perm())
	}
	// The rename cannot replace a non-empty directory: the write fails, the
	// directory stays, and no temporary file is left behind.
	blocked := filepath.Join(dir, "blocked")
	if err := os.MkdirAll(filepath.Join(blocked, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(blocked, []byte("new"), 0o600); err == nil {
		t.Fatal("writing over a directory must fail")
	}
	assertNoTemp(t, dir)
}

// The handover files are written through writeFileAtomic and readable only
// by the server's own user.
func TestHandoverFilesAreWrittenWhole(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Options{DataDir: dir, Listen: "127.0.0.1:18079", Probe: (&fakeProbes{}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	a.supersede(4, "other")
	a.savePromoted(promoted{Self: "b", OldMaster: "a", Term: 2})
	if err := os.MkdirAll(a.dataPath(standbyDir), 0o700); err != nil {
		t.Fatal(err)
	}
	a.saveStandby(StandbyState{})
	for _, name := range []string{supersededFile, promotedFile, filepath.Join(standbyDir, stateMetaFile)} {
		fi, err := os.Stat(a.dataPath(name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, want 0600", name, fi.Mode().Perm())
		}
	}
	assertNoTemp(t, dir)
}

func assertNoTemp(t *testing.T, dir string) {
	t.Helper()
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && strings.HasPrefix(fi.Name(), ".tmp-") {
			t.Errorf("temporary file left behind: %s", p)
		}
		return nil
	})
}
