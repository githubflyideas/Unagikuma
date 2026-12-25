package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/hostclock"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

// kindsSent runs one monitor that fails and is back while the problem is
// still on its way, through a channel that takes a while; answer is what the
// channel says to each try.
func kindsSent(t *testing.T, retries int, answer func(try int32) notify.Attempt) func() []string {
	t.Helper()
	var down atomic.Bool
	var tries atomic.Int32
	var mu sync.Mutex
	var got []string
	down.Store(true)
	e := New(Deps{
		Probe: func(context.Context, probe.Spec) probe.Result {
			if down.Load() {
				return probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonHTTPStatus, Detail: "HTTP 500", Evidence: &probe.Evidence{}}
			}
			return probe.Result{Vote: probe.VoteOK, Reason: probe.ReasonOK}
		},
		Send: func(_ context.Context, _ notify.Channel, m *notify.Message) notify.Attempt {
			down.Store(false) // it recovers while the message is on its way
			time.Sleep(400 * time.Millisecond)
			a := answer(tries.Add(1))
			if a.OK {
				mu.Lock()
				got = append(got, m.Kind)
				mu.Unlock()
			}
			return a
		},
		Sink: newMemSink(), HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways: func() ([]netscope.Gateway, error) { return nil, nil },
	})
	ts, err := tunables.New(map[string]string{
		"engine.first-round-delay": "0s", "suspend.recheck-spread": "0s", "engine.round-grace": "0s", "localnet.enabled": "off",
		"notify.backstop-max": "0", "notify.channel-rate": "6000/m", "notify.retry-backoff": "0s",
	})
	if err != nil {
		t.Fatal(err)
	}
	pol := DefaultNotifyPolicy(ts)
	ch := spec("c", "webhook")
	ch.Retries, ch.RetriesSet = retries, true
	e.Apply(Config{Tunables: ts, Location: time.UTC, Channels: map[string]ChannelSpec{"c": ch},
		Policies: map[string]PolicySpec{"default": {Name: "default", Chain: []string{"c"}, Notify: pol}},
		Monitors: []MonitorSpec{{Name: "web", Title: "web", DefHash: "d", Policy: "default", Interval: 50 * time.Millisecond, Attempts: 1, RecoverAttempts: 1,
			Probe: probe.Spec{Name: "web", Type: "TCP", Target: "10.0.0.1:80", Timeout: 40 * time.Millisecond}}}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

func waitKinds(t *testing.T, got func() []string, want ...string) {
	t.Helper()
	end := time.Now().Add(6 * time.Second)
	for time.Now().Before(end) {
		if g := got(); len(g) >= len(want) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(600 * time.Millisecond) // nothing more may follow
	g := got()
	if len(g) != len(want) {
		t.Fatalf("delivered %v, want %v", g, want)
	}
	for i := range want {
		if g[i] != want[i] {
			t.Fatalf("delivered %v, want %v", g, want)
		}
	}
}

// A problem that is over before its message has arrived still ends with a
// recovery: whoever reads "down" must hear that it is up again.
func TestRecoveryFollowsAProblemStillOnItsWay(t *testing.T) {
	got := kindsSent(t, 0, func(int32) notify.Attempt { return notify.Attempt{OK: true} })
	waitKinds(t, got, "PROBLEM", "RECOVERY")
}

// The same when the message got through only at a later try.
func TestRecoveryFollowsAProblemDeliveredByARetry(t *testing.T) {
	got := kindsSent(t, 2, func(try int32) notify.Attempt { return notify.Attempt{OK: try > 1, Error: "busy"} })
	waitKinds(t, got, "PROBLEM", "RECOVERY")
}
