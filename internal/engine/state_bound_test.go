package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/hostclock"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

// Replacing the monitors again and again, each set failing and
// recovering with incidents open, leaves no per-monitor state behind for
// the monitors that are gone: what the engine holds is bounded by what
// is configured now, not by everything ever configured.
func TestStateBoundedAcrossReplacements(t *testing.T) {
	e := New(Deps{
		Probe: func(_ context.Context, s probe.Spec) probe.Result {
			if strings.HasSuffix(s.Name, "-down") {
				return probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonConnRefused}
			}
			return probe.Result{Vote: probe.VoteOK, Reason: probe.ReasonOK}
		},
		Sink: newMemSink(), HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways: func() ([]netscope.Gateway, error) { return nil, nil },
	})
	const per = 20
	cfg := func(gen int) Config {
		ts, err := tunables.New(map[string]string{
			"engine.first-round-delay": "0s", "suspend.recheck-spread": "0s", "engine.round-grace": "0s",
			"localnet.enabled": "off",
		})
		if err != nil {
			t.Fatal(err)
		}
		var ms []MonitorSpec
		for i := range per {
			n := fmt.Sprintf("g%d-%d", gen, i)
			if i%2 == 0 {
				n += "-down"
			}
			target := fmt.Sprintf("10.%d.%d.1:80", gen, i)
			ms = append(ms, MonitorSpec{Name: n, Title: n, Probe: probe.Spec{Name: n, Type: "TCP", Target: target, Timeout: time.Second},
				Interval: 20 * time.Millisecond, Attempts: 1, RecoverAttempts: 1, DefHash: n})
		}
		return Config{Tunables: ts, Location: time.UTC, Monitors: ms}
	}
	e.Apply(cfg(0))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	defer func() {
		cancel()
		<-done
	}()
	open := func() int {
		n := 0
		for _, r := range e.Rows() {
			if r.Status == "critical" {
				n++
			}
		}
		return n
	}
	for gen := 1; gen <= 30; gen++ {
		e.Apply(cfg(gen))
		for deadline := time.Now().Add(5 * time.Second); open() < per/2; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("generation %d: %d of %d monitors down", gen, open(), per/2)
			}
		}
	}
	var sizes map[string]int
	e.do(func() {
		sizes = map[string]int{
			"monitors": len(e.monitors), "states": len(e.states), "incidents": len(e.incidents),
			"byMonitor": len(e.byMonitor), "lowByMon": len(e.lowByMon), "regional": len(e.regional),
			"children": len(e.children), "maintOf": len(e.maintOf), "handling": len(e.handling),
			"outageSeen": len(e.outageSeen), "agentRT": len(e.agentRT), "nextStart": len(e.nextStart),
			"intents": len(e.intents),
		}
	})
	for k, n := range sizes {
		if n > per {
			t.Errorf("%s holds %d entries after 30 replacements of %d monitors", k, n, per)
		}
	}
	t.Logf("%v", sizes)
}
