package store

import (
	"database/sql"
	"strings"
	"testing"
	"time"
)

// Every table the hourly clean-up cuts by age can be cut without reading
// all of it: a thousand monitors for months must not make Prune scan.
func TestPruneCutsUseIndexes(t *testing.T) {
	s, _, _ := open(t)
	for _, c := range []struct {
		db           *sql.DB
		table, where string
	}{
		{s.core, "events", "at<1"},
		{s.core, "deliveries", "at<1"},
		{s.core, "incidents", "closed=1 AND updated_at<1"},
		{s.core, "decisions", "at<1"},
		{s.core, "intents", "state!='pending' AND updated_at<1"},
		{s.core, "saved_alerts", "at<1"},
		{s.core, "value_samples", "at<1"},
		{s.core, "evidence", "at<1"},
		{s.core, "acks", "at<1"},
		{s.core, "sessions", "expires_at<1"},
		{s.hist, "rounds", "at<1"},
		{s.hist, "agg5m", "t<1"},
		{s.hist, "hourly", "t<1"},
	} {
		rows, err := c.db.Query("EXPLAIN QUERY PLAN SELECT 1 FROM " + c.table + " WHERE " + c.where + " LIMIT 5000")
		if err != nil {
			t.Fatalf("%s: %v", c.table, err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		if p := strings.Join(plan, " | "); !strings.Contains(p, "USING") || strings.Contains(p, "SCAN "+c.table+" ") || strings.HasSuffix(p, "SCAN "+c.table) {
			t.Errorf("%s: the age cut reads the whole table: %s", c.table, p)
		}
	}
}

// A clean-up of a lot of old rows lets the writers in between: no one
// waits for all of it.
func TestPruneReleasesTheWriteLock(t *testing.T) {
	s, c, _ := open(t)
	old := c.t.Add(-400 * 24 * time.Hour)
	const n = 400000
	tx, err := s.core.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`WITH RECURSIVE g(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM g WHERE i<?)
		INSERT INTO events(at,type,severity,monitor,message) SELECT ?+i,'check','info','m','x' FROM g`, n, old.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	// How long the clean-up itself held the lock, batch by batch: a slow
	// disk (a checkpoint, a virus scanner) stalls any writer for as long as
	// one statement takes, and that is not the clean-up hoarding the lock.
	var longest time.Duration
	var batches int
	pruneObserve = func(d time.Duration) {
		batches++
		if d > longest {
			longest = d
		}
	}
	defer func() { pruneObserve = nil }()
	done := make(chan error, 1)
	go func() {
		done <- s.Prune(Retention{Raw: time.Hour, Agg5m: time.Hour, Agg1h: time.Hour, Events: time.Hour, Audit: time.Hour})
	}()
	var worst time.Duration
	for waiting := true; waiting; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			waiting = false
		default:
			t0 := time.Now()
			s.wmu.Lock()
			if d := time.Since(t0); d > worst {
				worst = d
			}
			s.wmu.Unlock()
			time.Sleep(time.Millisecond)
		}
	}
	var left int
	s.core.QueryRow(`SELECT count(*) FROM events`).Scan(&left)
	if left != 0 {
		t.Fatalf("%d old events left", left)
	}
	// A writer waits for at most the statement that holds the lock, plus
	// scheduling slack; and the clean-up came in many small pieces.
	if worst > longest+150*time.Millisecond {
		t.Errorf("a writer waited %v; the longest batch held the lock %v", worst, longest)
	}
	if batches < 40 {
		t.Errorf("the clean-up of %d rows took %d batches: it holds the lock too long at a time", n, batches)
	}
	t.Logf("%d batches, longest %v, worst wait %v", batches, longest, worst)
}

// A database from before the indexes gets them when it is opened.
func TestPruneIndexesAreAddedToOlderDatabases(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{CommitInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP INDEX intents_updated`, `DROP INDEX evidence_at`, `DROP INDEX value_samples_at`, `DROP INDEX acks_at`, `DROP INDEX sessions_expires`, `DROP INDEX incidents_closed_updated`, `PRAGMA user_version=1005`} {
		if _, err := s.core.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	for _, q := range []string{`DROP INDEX agg5m_t`, `DROP INDEX hourly_t`, `PRAGMA user_version=1001`} {
		if _, err := s.hist.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	s.Close()
	s, err = Open(dir, Options{CommitInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for db, names := range map[*sql.DB][]string{
		s.core: {"intents_updated", "evidence_at", "value_samples_at", "acks_at", "sessions_expires", "incidents_closed_updated"},
		s.hist: {"agg5m_t", "hourly_t"},
	} {
		for _, n := range names {
			var c int
			db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='index' AND name=?`, n).Scan(&c)
			if c != 1 {
				t.Errorf("index %s was not added", n)
			}
		}
	}
}

// The batch follows the disk: a slow batch halves the next one, a fast one
// doubles it, within bounds.
func TestPruneBatchFollowsTheSpeedOfTheDisk(t *testing.T) {
	if got := nextPruneBatch(1000, 200*time.Millisecond); got != 500 {
		t.Errorf("slow: %d", got)
	}
	if got := nextPruneBatch(1000, time.Millisecond); got != 2000 {
		t.Errorf("fast: %d", got)
	}
	if got := nextPruneBatch(1000, pruneTarget); got != 1000 {
		t.Errorf("on target: %d", got)
	}
	if got := nextPruneBatch(pruneBatchMin, time.Second); got != pruneBatchMin {
		t.Errorf("floor: %d", got)
	}
	if got := nextPruneBatch(pruneBatchMax, time.Microsecond); got != pruneBatchMax {
		t.Errorf("ceiling: %d", got)
	}
}
