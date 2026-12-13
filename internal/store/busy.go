package store

import (
	"context"
	"errors"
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
	}
	if _, ok := p.intents[in.ID]; !ok {
		if len(p.order) >= maxPending {
			delete(p.intents, p.order[0])
			p.order = p.order[1:]
		}
		p.order = append(p.order, in.ID)
	}
	p.intents[in.ID] = *in // the newest state of it wins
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
		p.mu.Unlock()
		if !ok {
			continue
		}
		if err := s.saveIntent(&in, engineWait); IsBusy(err) {
			return
		}
		p.mu.Lock()
		delete(p.intents, id)
		for i, o := range p.order {
			if o == id {
				p.order = append(p.order[:i:i], p.order[i+1:]...)
				break
			}
		}
		p.mu.Unlock()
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
