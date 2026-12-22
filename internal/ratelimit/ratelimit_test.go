package ratelimit

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

func TestBucket(t *testing.T) {
	b := New(20.0/60, 3) // 20/m, burst 3
	for i := 0; i < 3; i++ {
		if !b.Allow(t0) {
			t.Fatalf("burst %d", i)
		}
	}
	if b.Allow(t0) {
		t.Fatal("over burst")
	}
	if d := b.Delay(t0); d != 3*time.Second {
		t.Fatalf("delay %v", d)
	}
	if !b.Allow(t0.Add(3 * time.Second)) {
		t.Fatal("refilled")
	}
	if b.Allow(t0.Add(3 * time.Second)) {
		t.Fatal("only one token refilled")
	}
	// Long idle never exceeds the burst.
	n := 0
	for b.Allow(t0.Add(time.Hour)) {
		n++
	}
	if n != 3 {
		t.Fatalf("burst cap %d", n)
	}
	// Clock going backwards does not mint tokens.
	if b.Allow(t0) {
		t.Fatal("backwards clock")
	}
}

func TestUnlimited(t *testing.T) {
	b := New(0, 1)
	for i := 0; i < 1000; i++ {
		if !b.Allow(t0) {
			t.Fatal("unlimited")
		}
	}
	if b.Delay(t0) != 0 {
		t.Fatal("delay")
	}
}

func TestSetRate(t *testing.T) {
	b := New(1, 10)
	b.SetRate(1, 2)
	n := 0
	for b.Allow(t0) {
		n++
	}
	if n != 2 {
		t.Fatalf("burst shrink: %d", n)
	}
}

func TestKeyed(t *testing.T) {
	k := NewKeyed(1, 1, 3)
	if ok, _ := k.Allow("a", t0); !ok {
		t.Fatal("a")
	}
	ok, wait := k.Allow("a", t0)
	if ok || wait != time.Second {
		t.Fatalf("a twice: %v %v", ok, wait)
	}
	if ok, _ := k.Allow("b", t0); !ok {
		t.Fatal("b independent")
	}
	// Flood of distinct keys stays bounded.
	for i := 0; i < 100; i++ {
		k.Allow(fmt.Sprint("ip", i), t0.Add(time.Duration(i)*time.Millisecond))
	}
	if k.Len() > 3 {
		t.Fatalf("unbounded: %d", k.Len())
	}
	k.SetRate(10, 5)
}

func TestKeyedConcurrent(t *testing.T) {
	k := NewKeyed(1000, 1000, 0)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				k.Allow(fmt.Sprint(g%3), t0.Add(time.Duration(i)*time.Millisecond))
			}
		}(g)
	}
	wg.Wait()
}

// A window never lets more than Max events into any span of Per, also
// right after a quiet minute (where a bucket would allow a full burst
// and then a minute's worth again).
func TestWindowCountsAnySpan(t *testing.T) {
	w := &Window{Max: 20, Per: time.Minute}
	t0 := time.Unix(1_700_000_000, 0)
	for i := 0; i < 20; i++ {
		if !w.Allow(t0.Add(time.Duration(i) * time.Second)) {
			t.Fatalf("event %d refused", i)
		}
	}
	for _, d := range []time.Duration{20 * time.Second, 40 * time.Second, 59 * time.Second} {
		if w.Allow(t0.Add(d)) {
			t.Fatalf("a 21st event was let in at %s", d)
		}
	}
	// The first event leaves the window after a minute: room for one.
	if !w.Allow(t0.Add(60*time.Second)) || w.Allow(t0.Add(60*time.Second+500*time.Millisecond)) {
		t.Fatal("exactly one event fits when the oldest one leaves")
	}
	if !(&Window{}).Allow(t0) {
		t.Fatal("a window without a limit allows everything")
	}
}

// Len returns the number of tracked keys.
func (k *Keyed) Len() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.m)
}

// A flood of new keys that fills the map does not empty the buckets of
// the keys that are in use: the least recently used go first.
func TestKeyedFloodKeepsBusyBuckets(t *testing.T) {
	now := time.Unix(1000, 0)
	k := NewKeyed(0.1, 2, 100) // one token every 10 s; the flood lasts 1 s
	k.Allow("real", now)
	k.Allow("real", now) // empty: the next one would be refused
	for i := 0; i < 1000; i++ {
		now = now.Add(time.Millisecond)
		k.Allow(fmt.Sprintf("junk%d", i), now)
		k.Allow(fmt.Sprintf("junk%d", i), now) // keep them from being "full"
		if i%50 == 0 {
			k.Allow("real", now) // the real key stays in use
		}
	}
	if ok, _ := k.Allow("real", now); ok {
		t.Fatal("a flood of other keys refilled a bucket in use")
	}
	k.mu.Lock()
	n := len(k.m)
	k.mu.Unlock()
	if n > 100 {
		t.Fatalf("%d keys kept, limit 100", n)
	}
}

// Peek tells whether a key has a token, without taking it.
func TestKeyedPeek(t *testing.T) {
	now := time.Unix(1000, 0)
	k := NewKeyed(1, 1, 10)
	if ok, _ := k.Peek("a", now); !ok {
		t.Fatal("a new key has a token")
	}
	if ok, _ := k.Peek("a", now); !ok {
		t.Fatal("Peek took the token")
	}
	k.Allow("a", now)
	if ok, wait := k.Peek("a", now); ok || wait <= 0 {
		t.Fatalf("Peek after the token went: %v %v", ok, wait)
	}
}
