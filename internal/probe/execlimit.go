package probe

import (
	"context"
	"sync"
)

// slots bounds how many callers hold a slot at once, with a limit that
// can change while slots are held: a lowered limit lets the holders
// finish and gives no new slot until fewer than the new limit are held.
type slots struct {
	mu    sync.Mutex
	n     int           // held
	limit int           // at least 1
	wake  chan struct{} // closed and replaced when a slot may have freed
}

func newSlots(limit int) *slots {
	return &slots{limit: max(1, limit), wake: make(chan struct{})}
}

// acquire waits for a slot; false when ctx ends first.
func (s *slots) acquire(ctx context.Context) bool {
	for {
		s.mu.Lock()
		if s.n < s.limit {
			s.n++
			s.mu.Unlock()
			return true
		}
		wake := s.wake
		s.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return false
		}
	}
}

func (s *slots) release() {
	s.mu.Lock()
	s.n--
	s.signal()
	s.mu.Unlock()
}

func (s *slots) setLimit(limit int) {
	s.mu.Lock()
	s.limit = max(1, limit)
	s.signal()
	s.mu.Unlock()
}

// signal wakes every waiter to look again; mu is held.
func (s *slots) signal() {
	close(s.wake)
	s.wake = make(chan struct{})
}
