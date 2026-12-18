package engine

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/hostclock"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

// Changing probe.max-concurrency while checks are running: each running
// check gives its slot back to the limit it was started under, so the new
// limit is not overrun or left with slots nobody returns, and the engine
// still stops promptly (it waits for every running check).
func TestConcurrencyChangeWhileChecksRun(t *testing.T) {
	release := make(chan struct{})
	var running, peak atomic.Int32
	e := New(Deps{
		Probe: func(ctx context.Context, _ probe.Spec) probe.Result {
			n := running.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			defer running.Add(-1)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return probe.Result{Vote: probe.VoteOK}
		},
		Sink: newMemSink(), HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways: func() ([]netscope.Gateway, error) { return nil, nil },
	})
	cfg := func(limit string) Config {
		ts, err := tunables.New(map[string]string{
			"engine.first-round-delay": "0s", "suspend.recheck-spread": "0s", "engine.round-grace": "0s",
			"localnet.enabled": "off", "probe.max-concurrency": limit,
		})
		if err != nil {
			t.Fatal(err)
		}
		var ms []MonitorSpec
		for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
			ms = append(ms, MonitorSpec{Name: n, Title: n, Probe: probe.Spec{Name: n, Type: "TCP", Target: "10.0.0.1:80", Timeout: 5 * time.Second},
				Interval: 50 * time.Millisecond, Attempts: 1, RecoverAttempts: 1, DefHash: n})
		}
		return Config{Tunables: ts, Location: time.UTC, Monitors: ms}
	}
	e.Apply(cfg("2"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	waitFor("two running checks", func() bool { return running.Load() == 2 })
	e.Apply(cfg("3"))
	time.Sleep(200 * time.Millisecond)
	if p := peak.Load(); p > 2+3 {
		t.Fatalf("%d checks ran at once", p)
	}
	close(release)
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the engine did not stop: a check is still waiting to give its slot back")
	}
	// Every check has ended: the current limit has all its slots back.
	if n := e.inFlight.Load(); n != 0 || e.maxInFlight != 3 {
		t.Fatalf("after stopping, %d checks hold a slot (limit %d)", n, e.maxInFlight)
	}
}

// concEngine runs six always-due monitors whose checks wait until the
// test releases them one by one (or the engine stops), and counts how
// many run at once.
type concEngine struct {
	e       *Engine
	release chan struct{}
	running atomic.Int32
	peak    atomic.Int32
	cancel  context.CancelFunc
	done    chan struct{}
	cfg     func(limit string) Config
}

func newConcEngine(t *testing.T, limit string) *concEngine {
	t.Helper()
	c := &concEngine{release: make(chan struct{}), done: make(chan struct{})}
	c.e = New(Deps{
		Probe: func(ctx context.Context, _ probe.Spec) probe.Result {
			n := c.running.Add(1)
			for {
				p := c.peak.Load()
				if n <= p || c.peak.CompareAndSwap(p, n) {
					break
				}
			}
			defer c.running.Add(-1)
			select {
			case <-c.release:
			case <-ctx.Done():
			}
			return probe.Result{Vote: probe.VoteOK}
		},
		Sink: newMemSink(), HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways: func() ([]netscope.Gateway, error) { return nil, nil },
	})
	c.cfg = func(limit string) Config {
		ts, err := tunables.New(map[string]string{
			"engine.first-round-delay": "0s", "suspend.recheck-spread": "0s", "engine.round-grace": "0s",
			"localnet.enabled": "off", "probe.max-concurrency": limit,
		})
		if err != nil {
			t.Fatal(err)
		}
		var ms []MonitorSpec
		for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
			ms = append(ms, MonitorSpec{Name: n, Title: n, Probe: probe.Spec{Name: n, Type: "TCP", Target: "10.0.0.1:80", Timeout: 5 * time.Second},
				Interval: 20 * time.Millisecond, Attempts: 1, RecoverAttempts: 1, DefHash: n})
		}
		return Config{Tunables: ts, Location: time.UTC, Monitors: ms}
	}
	c.e.Apply(c.cfg(limit))
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	go func() { c.e.Run(ctx); close(c.done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-c.done:
		case <-time.After(3 * time.Second):
		}
	})
	return c
}

func (c *concEngine) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s (%d running)", what, c.running.Load())
		}
	}
}

// releaseOne lets one running check end.
func (c *concEngine) releaseOne(t *testing.T) {
	t.Helper()
	select {
	case c.release <- struct{}{}:
	case <-time.After(5 * time.Second):
		t.Fatal("no running check to release")
	}
}

// stop stops the engine and checks that every slot came back.
func (c *concEngine) stop(t *testing.T, limit int) {
	t.Helper()
	c.cancel()
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
		t.Fatal("the engine did not stop: a check is still waiting to give its slot back")
	}
	if n := c.e.inFlight.Load(); n != 0 || c.e.maxInFlight != limit {
		t.Fatalf("after stopping, %d checks hold a slot (limit %d, want %d)", n, c.e.maxInFlight, limit)
	}
	if n := c.running.Load(); n != 0 {
		t.Fatalf("%d checks still running after the engine stopped", n)
	}
}

// Lowering the limit while more checks run than the new limit allows: no
// new check starts until the running ones are below it.
func TestConcurrencyLowerWhileChecksRun(t *testing.T) {
	c := newConcEngine(t, "4")
	c.waitFor(t, "four running checks", func() bool { return c.running.Load() == 4 })
	c.e.Apply(c.cfg("2"))
	time.Sleep(150 * time.Millisecond)
	if n := c.running.Load(); n != 4 {
		t.Fatalf("%d checks run after lowering the limit to 2 with 4 running", n)
	}
	// Two end: still at the new limit, nothing new may start.
	c.releaseOne(t)
	c.releaseOne(t)
	c.waitFor(t, "two running checks", func() bool { return c.running.Load() == 2 })
	time.Sleep(150 * time.Millisecond)
	if n := c.running.Load(); n != 2 {
		t.Fatalf("%d checks run with a limit of 2", n)
	}
	// From now on, the new limit holds.
	c.peak.Store(c.running.Load())
	for range 10 {
		c.releaseOne(t)
		c.waitFor(t, "a free slot filled", func() bool { return c.running.Load() == 2 })
	}
	if p := c.peak.Load(); p > 2 {
		t.Fatalf("%d checks ran at once with a limit of 2", p)
	}
	c.stop(t, 2)
}

// Changing the limit again and again while checks start and end: no
// check starts above the limit in force when it starts, and once the
// last change settles, the last limit holds.
func TestConcurrencyChangedRepeatedly(t *testing.T) {
	c := newConcEngine(t, "3")
	c.waitFor(t, "three running checks", func() bool { return c.running.Load() == 3 })
	highest := 3
	for i, l := range []int{5, 1, 4, 2, 6, 1, 3} {
		c.e.Apply(c.cfg(fmt.Sprint(l)))
		highest = max(highest, l)
		for range 3 {
			select {
			case c.release <- struct{}{}:
			case <-time.After(50 * time.Millisecond):
			}
		}
		if p := c.peak.Load(); int(p) > highest {
			t.Fatalf("change %d: %d checks ran at once, never allowed more than %d", i, p, highest)
		}
	}
	// Let everything that was started under older limits end.
	for c.running.Load() > 3 {
		c.releaseOne(t)
	}
	c.waitFor(t, "three running checks", func() bool { return c.running.Load() == 3 })
	c.peak.Store(3)
	for range 10 {
		c.releaseOne(t)
		c.waitFor(t, "a free slot filled", func() bool { return c.running.Load() == 3 })
	}
	if p := c.peak.Load(); p > 3 {
		t.Fatalf("%d checks ran at once with a limit of 3", p)
	}
	c.stop(t, 3)
}

// Stopping right after a change, with checks of the old and of the new
// limit still running: the engine stops promptly and every slot is back.
func TestConcurrencyChangeThenStop(t *testing.T) {
	for _, change := range [][2]string{{"2", "5"}, {"5", "2"}} {
		t.Run(change[0]+"to"+change[1], func(t *testing.T) {
			c := newConcEngine(t, change[0])
			want := int32(min(6, atoi(change[0])))
			c.waitFor(t, "running checks", func() bool { return c.running.Load() == want })
			c.e.Apply(c.cfg(change[1]))
			time.Sleep(50 * time.Millisecond)
			c.stop(t, atoi(change[1]))
		})
	}
}

func atoi(s string) int {
	n := 0
	fmt.Sscan(s, &n)
	return n
}
