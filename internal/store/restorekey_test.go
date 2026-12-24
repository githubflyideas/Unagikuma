package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A backup holding secrets but not their key (one made without a
// passphrase, restored on another server) is refused before it is staged;
// with the right key, from the backup or the running installation, it passes.
func TestCheckRestoreKey(t *testing.T) {
	src := t.TempDir()
	s, err := Open(src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	kek, err := LoadOrCreateKey(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Secrets(kek).Put("tok", "v", nil); err != nil {
		t.Fatal(err)
	}
	s.Close()
	keyFile, _ := os.ReadFile(filepath.Join(src, "unagikuma.key"))
	os.Remove(filepath.Join(src, "unagikuma.key"))

	other := t.TempDir() // another installation, its own key
	if _, err := LoadOrCreateKey(other); err != nil {
		t.Fatal(err)
	}
	if err := CheckRestoreKey(src, other); err == nil || !strings.Contains(err.Error(), "key") {
		t.Fatalf("secrets without their key: %v", err)
	}
	if err := CheckRestoreKey(src, t.TempDir()); err == nil {
		t.Fatal("secrets with no key at all passed")
	}
	same := t.TempDir()
	os.WriteFile(filepath.Join(same, "unagikuma.key"), keyFile, 0o600)
	if err := CheckRestoreKey(src, same); err != nil {
		t.Fatalf("the running installation's own key: %v", err)
	}
	os.WriteFile(filepath.Join(src, "unagikuma.key"), keyFile, 0o600)
	if err := CheckRestoreKey(src, other); err != nil {
		t.Fatalf("key carried in the backup: %v", err)
	}
	if err := CheckRestoreKey(t.TempDir(), other); err != nil {
		t.Fatalf("no database: %v", err)
	}
}
