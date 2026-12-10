package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
)

// Another process holding the database locked must not stall what the
// engine loop writes: its saves give up within a second, say the database is
// busy, and what can be kept is written once the lock is gone.
func TestEngineWritesDoNotStallOnLockedDatabase(t *testing.T) {
	s, c, dir := open(t)
	ext, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "core.db")+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer ext.Close()
	tx, err := ext.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS lockme(x)`); err != nil { // takes the write lock
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			released = true
			tx.Commit()
		}
	}
	defer release()

	// the batch writer is stuck waiting for the lock, holding the write mutex
	go s.Flush()
	s.Event(engine.Event{At: c.now(), Type: engine.EventSystem, Message: "x"})
	time.Sleep(200 * time.Millisecond)

	slow := func(name string, f func()) {
		t.Helper()
		start := time.Now()
		f()
		if d := time.Since(start); d > 2500*time.Millisecond {
			t.Fatalf("%s took %v while the database was locked", name, d)
		}
	}
	var intentErr, incErr error
	slow("SaveIntent", func() { intentErr = s.SaveIntent(&engine.Intent{ID: "i1", State: "pending", CreatedAt: c.now()}) })
	slow("SaveIncident", func() { incErr = s.SaveIncident(&engine.Incident{Monitor: "web", SourceEpoch: "e", SourceNode: "n"}) })
	slow("Audit", func() {
		s.Event(engine.Event{At: c.now(), Type: engine.EventSystem, Message: "restarted", Data: map[string]any{"msg": "restarted"}})
	})
	for name, e := range map[string]error{"intent": intentErr, "incident": incErr} {
		if e == nil || !IsBusy(e) {
			t.Fatalf("%s: want a busy error, got %v", name, e)
		}
	}
	release()
	s.Flush()
	var n int
	if err := s.core.QueryRow(`SELECT COUNT(*) FROM intents WHERE id='i1'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the intent was not kept for later: %d %v", n, err)
	}
	if err := s.core.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='system.restarted'`).Scan(&n); err != nil || n < 1 {
		t.Fatalf("the audit entry was lost: %d %v", n, err)
	}
}
