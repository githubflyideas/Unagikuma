package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/hostclock"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

// sent is every message a channel was asked to carry.
type sent struct {
	mu   sync.Mutex
	msgs map[string][]notify.Message
}

func (s *sent) add(ch string, m *notify.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.msgs == nil {
		s.msgs = map[string][]notify.Message{}
	}
	s.msgs[ch] = append(s.msgs[ch], *m)
}

func (s *sent) of(ch string) []notify.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]notify.Message(nil), s.msgs[ch]...)
}

// oneFailingMonitor alerts through the chain in the given mode; send is the
// channels' answer.
func oneFailingMonitor(t *testing.T, set map[string]string, mode string, chain []string, send func(ctx context.Context, ch string, m *notify.Message) notify.Attempt) *sent {
	t.Helper()
	rec := &sent{}
	e := New(Deps{
		Probe: func(context.Context, probe.Spec) probe.Result {
			return probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonHTTPStatus, Detail: "HTTP 500", Evidence: &probe.Evidence{}}
		},
		Send: func(ctx context.Context, ch notify.Channel, m *notify.Message) notify.Attempt {
			rec.add(ch.Name, m)
			return send(ctx, ch.Name, m)
		},
		Sink: newMemSink(), HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways: func() ([]netscope.Gateway, error) { return nil, nil },
	})
	all := map[string]string{
		"engine.first-round-delay": "0s", "suspend.recheck-spread": "0s", "engine.round-grace": "0s", "localnet.enabled": "off",
		"notify.backstop-max": "0", "notify.channel-rate": "6000/m", "notify.retry-backoff": "0s",
	}
	for k, v := range set {
		all[k] = v
	}
	ts, err := tunables.New(all)
	if err != nil {
		t.Fatal(err)
	}
	channels := map[string]ChannelSpec{}
	for _, c := range chain {
		channels[c] = spec(c, "webhook")
	}
	e.Apply(Config{Tunables: ts, Location: time.UTC, Channels: channels,
		Monitors: []MonitorSpec{{Name: "m", Title: "m", Policy: "p", DefHash: "m", Interval: 50 * time.Millisecond, Attempts: 1, RecoverAttempts: 1,
			Probe: probe.Spec{Name: "m", Type: "HTTP", Target: "http://10.0.0.1/m", Timeout: 100 * time.Millisecond}}},
		Policies: map[string]PolicySpec{"p": {Name: "p", Chain: chain, Mode: mode, Notify: DefaultNotifyPolicy(ts)}}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return rec
}

func waitSent(t *testing.T, rec *sent, ch string, n int) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); len(rec.of(ch)) < n; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s was asked %d times, want %d", ch, len(rec.of(ch)), n)
		}
	}
}

// When the first channel takes the alert, the others never hear of it, and
// the alert is not sent again while the monitor stays down.
func TestFirstChannelThatDeliversIsTheOnlyOne(t *testing.T) {
	rec := oneFailingMonitor(t, nil, DeliverFallback, []string{"a", "b"}, func(context.Context, string, *notify.Message) notify.Attempt {
		return notify.Attempt{OK: true}
	})
	waitSent(t, rec, "a", 1)
	time.Sleep(400 * time.Millisecond)
	if n := len(rec.of("a")); n != 1 {
		t.Fatalf("a carried the alert %d times", n)
	}
	if n := len(rec.of("b")); n != 0 {
		t.Fatalf("b was asked %d times though a delivered", n)
	}
}

// In "all" mode every channel carries it once.
func TestAllModeEveryChannelOnce(t *testing.T) {
	rec := oneFailingMonitor(t, nil, DeliverAll, []string{"a", "b", "c"}, func(context.Context, string, *notify.Message) notify.Attempt {
		return notify.Attempt{OK: true}
	})
	for _, ch := range []string{"a", "b", "c"} {
		waitSent(t, rec, ch, 1)
	}
	time.Sleep(400 * time.Millisecond)
	for _, ch := range []string{"a", "b", "c"} {
		if n := len(rec.of(ch)); n != 1 {
			t.Fatalf("%s carried the alert %d times", ch, n)
		}
	}
}

// One alert is one delivery id on every try and every channel, so a service
// that receives it twice (a retry whose first answer was lost) can tell.
func TestRetriesAndFallbackKeepOneDeliveryID(t *testing.T) {
	rec := oneFailingMonitor(t, nil, DeliverFallback, []string{"a", "b"}, func(_ context.Context, ch string, _ *notify.Message) notify.Attempt {
		return notify.Attempt{OK: ch == "b", Error: "HTTP 503", Status: 503}
	})
	waitSent(t, rec, "a", 2) // retried at least once
	waitSent(t, rec, "b", 1)
	ids := map[string]bool{}
	for _, ch := range []string{"a", "b"} {
		for _, m := range rec.of(ch) {
			if m.Kind != "PROBLEM" || m.DeliveryID == "" {
				t.Fatalf("%s got kind=%q delivery_id=%q", ch, m.Kind, m.DeliveryID)
			}
			ids[m.DeliveryID] = true
		}
	}
	if len(ids) != 1 {
		t.Fatalf("one alert carried %d delivery ids: %v", len(ids), ids)
	}
}

// A channel that stays silent until its deadline must not hold the alert:
// when the time for one channel is up, the next one gets it. (Every sender
// of the product gives up at the context's deadline.)
func TestASilentChannelDoesNotHoldTheAlert(t *testing.T) {
	rec := oneFailingMonitor(t, map[string]string{"notify.channel-timeout": "1s"}, DeliverFallback, []string{"a", "b"}, func(ctx context.Context, ch string, _ *notify.Message) notify.Attempt {
		if ch == "a" {
			<-ctx.Done()
			return notify.Attempt{Error: "timeout"}
		}
		return notify.Attempt{OK: true}
	})
	waitSent(t, rec, "a", 1)
	waitSent(t, rec, "b", 1)
}
