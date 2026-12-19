package ratelimit

import (
	"cmp"
	"slices"
	"sync"
	"time"
)

// Failures counts failed attempts per key (an address, an account) and
// locks a key out for a while once too many failures land inside a
// window. It complements the token buckets: a bucket prices every
// request the same, while this prices only failures — a success clears
// the key's count, and a locked key is refused before the caller does
// any of the expensive work a failure would pay for (checking a
// password costs far more than refusing it).
//
// The map is bounded like Keyed's: entries whose window has passed and
// whose lock has expired are forgotten once the map grows past maxKeys,
// then counts that are not locks, single failures first (see evict). A
// running lock is never dropped to make room: only a map full of running
// locks leaves a new key untracked until some end.
type Failures struct {
	mu       sync.Mutex
	maxFails int
	window   time.Duration
	lockFor  time.Duration
	maxKeys  int
	m        map[string]*failState
}

type failState struct {
	first time.Time // start of the current failure window
	n     int       // failures inside the window
	lock  time.Time // locked until (zero: not locked)
}

// NewFailures creates a failure limiter: maxFails failures within
// window lock the key for lockFor. maxKeys <= 0 means 10000.
func NewFailures(maxFails int, window, lockFor time.Duration, maxKeys int) *Failures {
	if maxKeys <= 0 {
		maxKeys = 10000
	}
	return &Failures{maxFails: maxFails, window: window, lockFor: lockFor, maxKeys: maxKeys,
		m: map[string]*failState{}}
}

// Locked reports whether key is locked out at now, and for how much
// longer. It records nothing.
func (f *Failures) Locked(key string, now time.Time) (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.m[key]
	if st == nil || st.lock.IsZero() || !now.Before(st.lock) {
		return 0, false
	}
	return st.lock.Sub(now), true
}

// Fail records one failed attempt by key at now. Reaching maxFails
// inside the window starts the lockout and restarts the count, so the
// key begins clean when the lock ends. Attempts during a lockout are
// not counted: the lock never extends itself.
func (f *Failures) Fail(key string, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail(key, now)
}

func (f *Failures) fail(key string, now time.Time) {
	st := f.m[key]
	if st != nil && !st.lock.IsZero() && now.Before(st.lock) {
		return
	}
	if st == nil {
		if len(f.m) >= f.maxKeys {
			f.evict(now)
		}
		if len(f.m) >= f.maxKeys {
			return // full of live entries: untracked, see the type comment
		}
		st = &failState{first: now}
		f.m[key] = st
	} else if now.Sub(st.first) > f.window {
		st.n, st.first = 0, now
	}
	st.n++
	if st.n >= f.maxFails {
		st.lock = now.Add(f.lockFor)
		st.n, st.first = 0, now
	}
}

// OK forgets key's failures (a success needs no memory of them).
func (f *Failures) OK(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.m, key)
}

// evict drops entries that no longer change anything (window passed,
// lock expired). If the map is still full, it makes room by dropping
// counts that are not locks, the single failures first and the oldest
// first: a flood of names tried once does not push out the count of an
// account under attack. Running locks always stay.
func (f *Failures) evict(now time.Time) {
	type entry struct {
		key   string
		n     int
		first time.Time
	}
	var open []entry
	for key, st := range f.m {
		locked := !st.lock.IsZero() && now.Before(st.lock)
		switch {
		case locked:
		case now.Sub(st.first) > f.window:
			delete(f.m, key)
		default:
			open = append(open, entry{key, st.n, st.first})
		}
	}
	if len(f.m) < f.maxKeys {
		return
	}
	slices.SortFunc(open, func(a, b entry) int {
		if c := cmp.Compare(a.n, b.n); c != 0 {
			return c
		}
		return a.first.Compare(b.first)
	})
	for _, e := range open {
		if len(f.m) <= f.maxKeys*3/4 {
			break
		}
		delete(f.m, e.key)
	}
}

// Reserve is Locked and Fail in one step: when key is not locked it
// counts the attempt now, before the expensive check, so attempts that
// arrive together cannot all pass the check before the first failure is
// recorded. A success then clears the key with OK; an attempt that was
// not decided (the check could not run) is given back with Release.
func (f *Failures) Reserve(key string, now time.Time) (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st := f.m[key]; st != nil && !st.lock.IsZero() && now.Before(st.lock) {
		return st.lock.Sub(now), true
	}
	f.fail(key, now)
	return 0, false
}

// Release gives back one attempt Reserve counted when it was not decided.
// It does not lift a lock that attempt may have started.
func (f *Failures) Release(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st := f.m[key]; st != nil && st.n > 0 {
		st.n--
	}
}
