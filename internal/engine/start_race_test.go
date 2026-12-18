package engine

import (
	"context"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/hostclock"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

// A configuration applied just as Run starts is applied either before
// the loop reads it or through the loop, never at the same time (the
// race detector checks it).
func TestApplyAsRunStarts(t *testing.T) {
	ts, err := tunables.New(map[string]string{"engine.first-round-delay": "0s", "localnet.enabled": "off"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := func(n string) Config {
		return Config{Tunables: ts, Location: time.UTC, Monitors: []MonitorSpec{{Name: n, Title: n,
			Probe:    probe.Spec{Name: n, Type: "TCP", Target: "10.0.0.1:80", Timeout: time.Second},
			Interval: time.Minute, Attempts: 1, RecoverAttempts: 1, DefHash: n}}}
	}
	for range 30 {
		e := New(Deps{
			Probe: func(context.Context, probe.Spec) probe.Result { return probe.Result{Vote: probe.VoteOK} },
			Sink:  newMemSink(), HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
			Gateways: func() ([]netscope.Gateway, error) { return nil, nil },
		})
		e.Apply(cfg("a"))
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { e.Run(ctx); close(done) }()
		e.Apply(cfg("b"))
		if _, ok := e.Row("b"); !ok {
			t.Fatal("the second configuration was not applied")
		}
		cancel()
		<-done
	}
}
