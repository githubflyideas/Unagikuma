// Package ratelimit provides token buckets with explicit time, used for
// channel send rates, probe packet rates and API request limits.
package ratelimit

import (
	"slices"
	"sync"
	"time"
)

// Bucket is a token bucket: it refills at Rate tokens per second up to
// Burst. The zero value allows nothing; use New. Not safe for concurrent
// use; see Keyed for a concurrent map of buckets.
type Bucket struct {
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

// New returns a full bucket. A rate <= 0 means unlimited.
func New(perSecond float64, burst int) *Bucket {
	b := &Bucket{rate: perSecond, burst: float64(max(1, burst))}
	b.tokens = b.burst
	return b
}

func (b *Bucket) refill(now time.Time) {
	if b.last.IsZero() {
		b.last = now
		return
	}
	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		b.tokens = min(b.burst, b.tokens+dt*b.rate)
		b.last = now
	}
}

// full reports whether the bucket would be full at now. Unlike refill it
// leaves last alone, which eviction sorts by.
func (b *Bucket) full(now time.Time) bool {
	t := b.tokens
	if dt := now.Sub(b.last).Seconds(); !b.last.IsZero() && dt > 0 {
		t += dt * b.rate
	}
	return t >= b.burst
}

// Allow takes one token if available.
func (b *Bucket) Allow(now time.Time) bool {
	if b.rate <= 0 {
		return true
	}
	b.refill(now)
	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

// Delay reports how long until one token is available (0 = now).
func (b *Bucket) Delay(now time.Time) time.Duration {
	if b.rate <= 0 {
		return 0
	}
	b.refill(now)
	if b.tokens >= 1 {
		return 0
	}
	return time.Duration((1 - b.tokens) / b.rate * float64(time.Second))
}

// SetRate changes the rate and burst, keeping the current fill level.
func (b *Bucket) SetRate(perSecond float64, burst int) {
	b.rate, b.burst = perSecond, float64(max(1, burst))
	b.tokens = min(b.tokens, b.burst)
}

// Keyed is a concurrent set of buckets, one per key (token, IP, channel).
// Idle buckets are forgotten once the map exceeds maxKeys, so a flood of
// distinct keys cannot grow memory without bound.
type Keyed struct {
	mu      sync.Mutex
	rate    float64
	burst   int
	maxKeys int
	m       map[string]*Bucket
}

// NewKeyed creates a keyed limiter; maxKeys <= 0 means 10000.
func NewKeyed(perSecond float64, burst, maxKeys int) *Keyed {
	if maxKeys <= 0 {
		maxKeys = 10000
	}
	return &Keyed{rate: perSecond, burst: burst, maxKeys: maxKeys, m: map[string]*Bucket{}}
}

// Allow takes a token from key's bucket; when denied it also returns how
// long the caller should wait (for Retry-After).
func (k *Keyed) Allow(key string, now time.Time) (bool, time.Duration) {
	k.mu.Lock()
	defer k.mu.Unlock()
	b := k.m[key]
	if b == nil {
		if len(k.m) >= k.maxKeys {
			k.evict(now)
		}
		b = New(k.rate, k.burst)
		k.m[key] = b
	}
	if b.Allow(now) {
		return true, 0
	}
	return false, b.Delay(now)
}

// SetRate updates every bucket (hot reload of a tunable).
func (k *Keyed) SetRate(perSecond float64, burst int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.rate, k.burst = perSecond, burst
	for _, b := range k.m {
		b.SetRate(perSecond, burst)
	}
}

// evict drops buckets that are full again (idle long enough that keeping
// them changes nothing). If the map is still full, the least recently used
// go until a quarter is free: a flood of new keys pushes out keys nobody
// uses any more, not the buckets of the ones in use.
func (k *Keyed) evict(now time.Time) {
	for key, b := range k.m {
		if b.full(now) {
			delete(k.m, key)
		}
	}
	if len(k.m) < k.maxKeys {
		return
	}
	type kb struct {
		key  string
		last time.Time
	}
	all := make([]kb, 0, len(k.m))
	for key, b := range k.m {
		all = append(all, kb{key, b.last})
	}
	slices.SortFunc(all, func(a, b kb) int { return a.last.Compare(b.last) })
	for _, e := range all[:len(all)-k.maxKeys*3/4] {
		delete(k.m, e.key)
	}
}

// Peek reports whether key's bucket has a token, without taking it, and
// otherwise how long until it has one. A key with no bucket has a token.
func (k *Keyed) Peek(key string, now time.Time) (bool, time.Duration) {
	k.mu.Lock()
	defer k.mu.Unlock()
	b := k.m[key]
	if b == nil {
		return true, 0
	}
	if d := b.Delay(now); d > 0 {
		return false, d
	}
	return true, 0
}

// Window allows at most Max events in any span of Per: the way chat
// services count their limits ("20 messages a minute"). A token bucket
// lets a full burst follow a full minute; a window does not.
type Window struct {
	Max int
	Per time.Duration
	at  []time.Time
}

// Allow records one event at now if the window has room.
func (w *Window) Allow(now time.Time) bool {
	if w.Max <= 0 {
		return true
	}
	keep := w.at[:0]
	for _, t := range w.at {
		if now.Sub(t) < w.Per {
			keep = append(keep, t)
		}
	}
	w.at = keep
	if len(w.at) >= w.Max {
		return false
	}
	w.at = append(w.at, now)
	return true
}
