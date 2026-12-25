package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
)

// engineWait is how long a write made from the engine loop waits for the
// database before it gives up. The loop must go on judging results while
// another process (a backup tool, a stuck shell) holds the files locked.
var engineWait = time.Second

// A lock held by a backup lasts, and a machine with twenty services that
// goes away is dozens of writes: after one that waited in vain, those of the
// next seconds only look whether the lock is gone. That limits the wait for
// the lock alone: a slow disk still gets its time for the write itself.
const (
	lockedFor  = 5 * time.Second
	lockedWait = 25 * time.Millisecond
)

// loopWait is how long the next write of the engine loop may wait.
func (s *Store) loopWait() time.Duration {
	if time.Now().UnixNano() < s.lockedUntil.Load() {
		return lockedWait
	}
	return engineWait
}

// loopWrote notes how a write of the engine loop ended that could wait for
// wait.
func (s *Store) loopWrote(wait time.Duration, err error) {
	switch {
	case !IsBusy(err):
		s.lockedUntil.Store(0)
	case wait > lockedWait:
		s.lockedUntil.Store(time.Now().Add(lockedFor).UnixNano())
	}
}

// ErrLocked says the database is locked by someone else.
var ErrLocked = errors.New("database busy (SQLITE_BUSY): another process holds the database locked")

// IsBusy reports whether err is a locked-database failure.
func IsBusy(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrLocked) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	m := err.Error()
	return strings.Contains(m, "SQLITE_BUSY") || strings.Contains(m, "database is locked")
}

// withShortBusy runs fn on one connection whose SQLite busy wait is cut
// to wait, then put back. The driver sleeps through SQLite's busy wait
// without looking at ctx, so a deadline alone does not stop a write that
// meets another process's lock: the busy wait itself must be short.
func (s *Store) withShortBusy(ctx context.Context, wait time.Duration, fn func(*sql.Conn) error) error {
	conn, err := s.core.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var old int
	if err := conn.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&old); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`PRAGMA busy_timeout=%d`, max(1, wait.Milliseconds()))); err != nil {
		return err
	}
	defer func() {
		if _, err := conn.ExecContext(context.Background(), fmt.Sprintf(`PRAGMA busy_timeout=%d`, old)); err != nil {
			// Not put back: the connection leaves the pool rather than
			// give a later writer the short wait.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	return fn(conn)
}

// lockWithin takes the write mutex, or gives up after d.
func (s *Store) lockWithin(d time.Duration) bool {
	if s.wmu.TryLock() {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-t.C:
			return false
		case <-tick.C:
			if s.wmu.TryLock() {
				return true
			}
		}
	}
}

// pendingWrites holds writes the database refused as busy, until it lets
// them in (tried at every flush). Bounded; the oldest go first.
type pendingAudit struct {
	seq   uint64
	entry AuditEntry
}

type pendingWrites struct {
	mu      sync.Mutex
	intents map[string]engine.Intent
	vers    map[string]uint64 // which copy of an intent is kept, to tell a replaced one
	order   []string
	audits  []pendingAudit
	nextSeq uint64
}

const maxPending = 1000

func (p *pendingWrites) audit(e AuditEntry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextSeq++
	if len(p.audits) >= maxPending {
		p.audits = p.audits[1:]
	}
	p.audits = append(p.audits, pendingAudit{seq: p.nextSeq, entry: e})
}

func (p *pendingWrites) intent(in *engine.Intent) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.intents == nil {
		p.intents = map[string]engine.Intent{}
		p.vers = map[string]uint64{}
	}
	if _, ok := p.intents[in.ID]; !ok {
		if len(p.order) >= maxPending {
			delete(p.intents, p.order[0])
			delete(p.vers, p.order[0])
			p.order = p.order[1:]
		}
		p.order = append(p.order, in.ID)
	}
	p.intents[in.ID] = *in // the newest state of it wins
	p.nextSeq++
	p.vers[in.ID] = p.nextSeq
}

// forget drops the kept copy of an intent; the caller holds the write mutex
// and has just written a state at least as new.
func (p *pendingWrites) forget(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.intents[id]; !ok {
		return
	}
	delete(p.intents, id)
	delete(p.vers, id)
	for i, o := range p.order {
		if o == id {
			p.order = append(p.order[:i:i], p.order[i+1:]...)
			break
		}
	}
}

// current reports whether copy ver of the intent is still the one kept.
func (p *pendingWrites) current(id string, ver uint64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.vers[id]
	return ok && v == ver
}

// retryPending writes what the database refused earlier; it stops at the
// first busy answer so a locked database costs one short wait per flush.
func (s *Store) retryPending() {
	p := &s.pending
	p.mu.Lock()
	order := slices.Clone(p.order)
	p.mu.Unlock()
	for _, id := range order {
		p.mu.Lock()
		in, ok := p.intents[id]
		ver := p.vers[id]
		p.mu.Unlock()
		if !ok {
			continue
		}
		if s.retryHook != nil {
			s.retryHook()
		}
		// Under the write mutex, written only if this copy is still the
		// one kept: a newer state saved meanwhile has replaced or dropped it.
		err := s.saveIntentGuarded(&in, engineWait, func() bool { return p.current(id, ver) })
		if IsBusy(err) {
			return
		}
	}
	for {
		p.mu.Lock()
		if len(p.audits) == 0 {
			p.mu.Unlock()
			return
		}
		a := p.audits[0]
		p.mu.Unlock()
		if err := s.auditWithin(a.entry, engineWait); IsBusy(err) {
			return
		}
		p.mu.Lock()
		if len(p.audits) > 0 && p.audits[0].seq == a.seq {
			p.audits = p.audits[1:]
		}
		p.mu.Unlock()
	}
}
