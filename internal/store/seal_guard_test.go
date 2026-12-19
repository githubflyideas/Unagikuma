package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnboundSecretsRefusedAtOpenSchemaAndRestore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Secrets(twofaKEK()).Put("tok", "s3cr3t", nil); err != nil {
		t.Fatal(err)
	}
	// Simulate a pre-3.9.23 unbound secret row (no v2: prefix).
	if _, err := s.core.Exec(`UPDATE secrets SET value = 'legacy-unbound-ciphertext' WHERE name = 'tok'`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	if err := CheckSchema(dir); err == nil || !strings.Contains(err.Error(), "3.9.23") {
		t.Fatalf("CheckSchema: want pre-3.9.23 error, got %v", err)
	}
	if err := CheckRestoreKey(dir, dir); err == nil || !strings.Contains(err.Error(), "3.9.23") {
		t.Fatalf("CheckRestoreKey: want pre-3.9.23 error, got %v", err)
	}
	if _, err := Open(dir, Options{}); err == nil || !strings.Contains(err.Error(), "3.9.23") {
		t.Fatalf("Open: want pre-3.9.23 error, got %v", err)
	}
}

func TestUnboundTwoFARefusedAtOpenSchemaAndRestore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO user_2fa(user_id, key_id, secret, enabled_at) VALUES(1, 'kid', 'legacy-unbound-2fa', 1)`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}

	if err := CheckSchema(dir); err == nil || !strings.Contains(err.Error(), "two-factor") {
		t.Fatalf("CheckSchema: want pre-3.9.23 two-factor error, got %v", err)
	}
	if err := CheckRestoreKey(dir, dir); err == nil || !strings.Contains(err.Error(), "two-factor") {
		t.Fatalf("CheckRestoreKey: want pre-3.9.23 two-factor error, got %v", err)
	}
	if _, err := Open(dir, Options{}); err == nil || !strings.Contains(err.Error(), "two-factor") {
		t.Fatalf("Open: want pre-3.9.23 two-factor error, got %v", err)
	}
}
