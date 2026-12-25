package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/observation"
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
	// Twenty results are recorded in no time: each of them used to wait for
	// the lock on its own, and the checks and the console with it.
	begun := time.Now()
	for i := range 20 {
		if err := s.RecordSiteObservation(observation.Row{MonitorID: fmt.Sprint("m", i), NodeID: "n", Status: "down", CheckedAt: c.now(), IntervalMS: 1000, DefHash: "h"}); err != nil {
			t.Fatalf("an observation was lost: %v", err)
		}
	}
	for range 6000 { // more than a batch: that is written by the writer, not by who adds to it
		s.Counter("x", 1)
	}
	if d := time.Since(begun); d > 500*time.Millisecond {
		t.Fatalf("recording took %v while the database was locked", d)
	}
	// What was just seen is in the alert, written or not.
	if snap, err := s.SiteObservationSnapshot("m3", "h", []string{"n"}, c.now()); err != nil || snap.Rows[0].Status != "down" {
		t.Fatalf("%+v %v", snap, err)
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
	if err := s.core.QueryRow(`SELECT COUNT(*) FROM site_observations WHERE node='n'`).Scan(&n); err != nil || n != 20 {
		t.Fatalf("%d observations were written after the lock, want 20: %v", n, err)
	}
	if err := s.core.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='system.restarted'`).Scan(&n); err != nil || n < 1 {
		t.Fatalf("the audit entry was lost: %d %v", n, err)
	}
}

func TestRetryPendingConcurrentAuditEvictionAndIntents(t *testing.T) {
	s, c, _ := open(t)
	// Fill the audit queue to capacity so another goroutine appending one more
	// evicts the head while retryPending is writing it.
	for i := range maxPending {
		s.pending.audit(AuditEntry{
			At:     c.now(),
			Actor:  "system",
			Action: fmt.Sprintf("test.evict.%d", i),
		})
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 20 {
			s.pending.audit(AuditEntry{
				At:     c.now(),
				Actor:  "system",
				Action: fmt.Sprintf("test.concurrent.%d", i),
			})
			s.pending.intent(&engine.Intent{
				ID:        fmt.Sprintf("concurrent-%d", i),
				State:     "pending",
				CreatedAt: c.now(),
			})
		}
	}()
	go func() {
		defer wg.Done()
		s.retryPending()
	}()
	wg.Wait()
	s.retryPending()

	var n int
	if err := s.core.QueryRow(`SELECT COUNT(*) FROM audit WHERE action LIKE 'test.concurrent.%'`).Scan(&n); err != nil || n != 20 {
		t.Fatalf("expected all 20 concurrent audit entries to be persisted, got %d (%v)", n, err)
	}
}

// The same, when nothing else in this process holds the write mutex: the
// engine's write takes it at once and then meets SQLite's lock, held by
// another process. SQLite's own busy wait (ten seconds for everything
// else) must not hold the engine: the write gives up in about a second,
// and the data is kept for later.
func TestEngineWritesGiveUpOnAnotherProcesssLock(t *testing.T) {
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
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS lockme(x)`); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func() error{
		"SaveIntent": func() error { return s.SaveIntent(&engine.Intent{ID: "i2", State: "pending", CreatedAt: c.now()}) },
		"SaveIncident": func() error {
			return s.SaveIncident(&engine.Incident{Monitor: "web", SourceEpoch: "e", SourceNode: "n"})
		},
		"audit": func() error {
			return s.auditWithin(AuditEntry{At: c.now(), Actor: "system", Action: "system.test"}, engineWait)
		},
	} {
		start := time.Now()
		err := f()
		if d := time.Since(start); d > 2500*time.Millisecond {
			t.Errorf("%s took %v while another process held the database", name, d)
		}
		if !IsBusy(err) {
			t.Errorf("%s: %v, want a busy error", name, err)
		}
	}
	tx.Commit()
	s.Flush()
	var n int
	if err := s.core.QueryRow(`SELECT COUNT(*) FROM intents WHERE id='i2'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the intent was not kept for later: %d %v", n, err)
	}
	// Other writers keep their usual patience afterwards.
	var bt int
	if err := s.core.QueryRow(`PRAGMA busy_timeout`).Scan(&bt); err != nil || bt != 10000 {
		t.Fatalf("busy_timeout afterwards: %d %v", bt, err)
	}
}

// A machine with twenty services that goes away while a backup holds the
// database is some sixty writes one after the other: they wait for the lock
// once, not once each, and all of it is there afterwards.
func TestManyEngineWritesWaitOnceForALock(t *testing.T) {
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
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS lockme(x)`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for i := range 20 {
		_ = s.SaveIncident(&engine.Incident{Monitor: "web", SourceEpoch: "e", SourceNode: "n"})
		_ = s.SaveIntent(&engine.Intent{ID: fmt.Sprintf("m%d", i), State: "pending", CreatedAt: c.now()})
		_ = s.SaveIntent(&engine.Intent{ID: fmt.Sprintf("m%d", i), State: "merged", CreatedAt: c.now()})
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("60 writes held the engine loop for %v", d)
	}
	tx.Commit()
	s.Flush()
	var n int
	if err := s.core.QueryRow(`SELECT COUNT(*) FROM intents WHERE state='merged'`).Scan(&n); err != nil || n != 20 {
		t.Fatalf("%d of 20 kept for later: %v", n, err)
	}
	if err := s.SaveIntent(&engine.Intent{ID: "after", State: "pending", CreatedAt: c.now()}); err != nil {
		t.Fatalf("the lock is gone: %v", err)
	}
}

// A state kept in memory while the database was busy must never be written
// back over a newer one that reached the database later: that is what made a
// restart send every pending notification again.
func TestKeptIntentNeverOverwritesANewerState(t *testing.T) {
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
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS lockme(x)`); err != nil {
		t.Fatal(err)
	}
	pending := &engine.Intent{ID: "dup1", State: "pending", CreatedAt: c.now(), UpdatedAt: c.now()}
	if err := s.SaveIntent(pending); !IsBusy(err) {
		t.Fatalf("want busy, got %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	// the database is free again: the next state is written directly
	delivered := *pending
	delivered.State = "delivered"
	delivered.UpdatedAt = c.now().Add(time.Second)
	if err := s.SaveIntent(&delivered); err != nil {
		t.Fatal(err)
	}
	s.retryPending()
	var st string
	if err := s.core.QueryRow(`SELECT state FROM intents WHERE id='dup1'`).Scan(&st); err != nil || st != "delivered" {
		t.Fatalf("state after the retry: %q %v, want delivered", st, err)
	}
	if pend, _ := s.PendingIntents(); len(pend) != 0 {
		t.Fatalf("%d intents would be sent again after a restart", len(pend))
	}
}

// The same when the newer state lands between the retry reading what it
// kept and writing it.
func TestRetryDoesNotWriteWhatWasReplacedMeanwhile(t *testing.T) {
	s, c, _ := open(t)
	old := &engine.Intent{ID: "dup2", State: "pending", CreatedAt: c.now(), UpdatedAt: c.now()}
	s.pending.intent(old)
	s.retryHook = func() {
		s.retryHook = nil
		d := *old
		d.State = "delivered"
		d.UpdatedAt = c.now().Add(time.Second)
		if err := s.SaveIntent(&d); err != nil {
			t.Error(err)
		}
	}
	s.retryPending()
	var st string
	if err := s.core.QueryRow(`SELECT state FROM intents WHERE id='dup2'`).Scan(&st); err != nil || st != "delivered" {
		t.Fatalf("state: %q %v, want delivered", st, err)
	}
}

// Hundreds of pages and alerts may read at once. What the engine loop has
// to write does not wait behind them for a connection.
func TestEngineWritesHaveAConnectionOfTheirOwn(t *testing.T) {
	s, c, _ := open(t)
	for range 8 { // more than there are; those that find none wait
		go func() {
			conn, err := s.core.Conn(t.Context())
			if err == nil {
				<-t.Context().Done()
				conn.Close()
			}
		}()
	}
	for s.core.Stats().InUse < s.core.Stats().MaxOpenConnections {
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	inc := &engine.Incident{Monitor: "web", SourceNode: "n"}
	if err := s.SaveIncident(inc); err != nil || inc.ID == 0 || inc.SourceEpoch == "" {
		t.Fatalf("%+v %v", inc, err)
	}
	if err := s.SaveIntent(&engine.Intent{ID: "i1", State: "pending", CreatedAt: c.now()}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("the engine's writes took %v while others read", d)
	}
}
