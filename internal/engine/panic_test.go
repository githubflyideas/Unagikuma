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

// A check that panics costs that round only: the process lives, the
// monitor is not left "running", and it is checked again.
func TestPanickingCheckIsSurvived(t *testing.T) {
	var calls atomic.Int32
	e := New(Deps{
		Probe: func(context.Context, probe.Spec) probe.Result {
			if calls.Add(1) == 1 {
				panic("boom")
			}
			return probe.Result{Vote: probe.VoteOK}
		},
		Sink: newMemSink(), HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways: func() ([]netscope.Gateway, error) { return nil, nil },
	})
	ts, _ := tunables.New(map[string]string{"engine.first-round-delay": "0s", "localnet.enabled": "off"})
	e.Apply(Config{Tunables: ts, Location: time.UTC, Monitors: []MonitorSpec{{Name: "w", Title: "w",
		Probe: probe.Spec{Name: "w", Type: "TCP", Target: "10.0.0.1:80", Timeout: 50 * time.Millisecond}, Interval: 100 * time.Millisecond, Attempts: 1, DefHash: "w"}}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for deadline := time.Now().Add(10 * time.Second); calls.Load() < 3; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the monitor was not checked again after a panic: %d checks", calls.Load())
		}
	}
}
