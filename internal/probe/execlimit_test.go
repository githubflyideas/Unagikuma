package probe

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Lowering the plugin limit while plugins run: none starts until fewer
// than the new limit run; raising it lets waiting ones start at once;
// a wait ends with its context.
func TestSlotsResize(t *testing.T) {
	l := newSlots(4)
	for range 4 {
		if !l.acquire(context.Background()) {
			t.Fatal("a free slot was refused")
		}
	}
	l.setLimit(2)
	var started atomic.Int32
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if l.acquire(ctx) {
				started.Add(1)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	l.release()
	l.release() // 2 running, limit 2
	time.Sleep(50 * time.Millisecond)
	if n := started.Load(); n != 0 {
		t.Fatalf("%d started with 2 running and a limit of 2", n)
	}
	l.release() // 1 running: one may start
	time.Sleep(50 * time.Millisecond)
	if n := started.Load(); n != 1 {
		t.Fatalf("%d started with one free slot", n)
	}
	l.setLimit(4) // room for the other two
	wg.Wait()
	if n := started.Load(); n != 3 {
		t.Fatalf("%d of 3 started after raising the limit", n)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if l.acquire(ctx) {
		t.Fatal("a slot beyond the limit was given")
	}
	for range 4 {
		l.release()
	}
	if l.n != 0 {
		t.Fatalf("%d slots still taken", l.n)
	}
}
