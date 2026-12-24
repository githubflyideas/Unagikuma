package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
)

// Another program holding the database's write lock must not stall the
// caller (the engine loop): the state is kept and written once the lock
// is gone, and the write health says so meanwhile.
func TestSaveStateDoesNotWaitForALock(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{CommitInterval: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "core.db")+"?_pragma=busy_timeout(1000)")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	tx, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES('lock','1') ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	s.SaveState(engine.StateRecord{Name: "web", Status: "DOWN"})
	if d := time.Since(start); d > time.Second {
		t.Fatalf("SaveState waited %s for the lock", d)
	}
	tx.Rollback()
	deadline := time.Now().Add(30 * time.Second)
	for {
		st, _ := s.States()
		if len(st) == 1 && st[0].Status == "DOWN" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("state never written after the lock went: %+v", st)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
