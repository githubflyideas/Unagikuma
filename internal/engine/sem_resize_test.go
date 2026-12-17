package engine

import (
	"context"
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
	if len(e.sem) != 0 || cap(e.sem) != 3 {
		t.Fatalf("after stopping, %d of %d slots are still taken", len(e.sem), cap(e.sem))
	}
}
