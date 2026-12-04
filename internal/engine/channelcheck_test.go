package engine

import (
	"context"
	"errors"
	"strings"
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

// checkEnv runs an engine whose channels are checked every second.
func checkEnv(t *testing.T, interval string, verify func(ch notify.Channel) (bool, error)) (notices func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	e := New(Deps{
		Probe: func(context.Context, probe.Spec) probe.Result { return probe.Result{} },
		Send: func(_ context.Context, ch notify.Channel, m *notify.Message) notify.Attempt {
			if m.Kind == "SYSTEM" {
				mu.Lock()
				got = append(got, ch.Name+": "+m.Body)
				mu.Unlock()
			}
			return notify.Attempt{OK: true}
		},
		Verify: func(_ context.Context, ch notify.Channel) (bool, error) { return verify(ch) },
		Sink:   newMemSink(), HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways: func() ([]netscope.Gateway, error) { return nil, nil },
	})
	ts, err := tunables.New(map[string]string{"engine.first-round-delay": "0s", "localnet.enabled": "off", "notify.backstop-max": "0",
		"notify.channel-rate": "6000/m", "notify.retry-backoff": "0s", "notify.verify-interval": interval})
	if err != nil {
		t.Fatal(err)
	}
	pol := PolicySpec{Name: "system", Chain: []string{"ops"}, Mode: DeliverFallback, Notify: DefaultNotifyPolicy(ts)}
	e.Apply(Config{Tunables: ts, Location: time.UTC, Policies: map[string]PolicySpec{"system": pol, "default": pol},
		Channels: map[string]ChannelSpec{"ops": spec("ops", "webhook"), "mail": spec("mail", "email"), "bot": spec("bot", "telegram"), "chat": spec("chat", "slack")}})
	e.nextChannelCheck = time.Now().Add(-time.Second) // the first round at once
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

func waitNotice(t *testing.T, notices func() []string, n int) []string {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if got := notices(); len(got) >= n {
			return got
		}
		if time.Now().After(end) {
			t.Fatalf("%d notices, want %d: %v", len(notices()), n, notices())
		}
	}
}

// A channel that stops working is told once, with why; and when it works again.
func TestChannelThatStopsWorkingIsToldOnceAndOnReturn(t *testing.T) {
	var broken atomic.Bool
	var rounds atomic.Int32
	notices := checkEnv(t, "1s", func(ch notify.Channel) (bool, error) {
		if ch.Name == "bot" {
			rounds.Add(1)
			if broken.Load() {
				return true, errors.New("HTTP 401: Unauthorized")
			}
			return true, nil
		}
		if ch.Name == "mail" {
			return false, nil // cannot be asked: never reported
		}
		return true, nil
	})
	for rounds.Load() < 2 { // two rounds with the bot fine: nothing said
		time.Sleep(20 * time.Millisecond)
	}
	if got := notices(); len(got) != 0 {
		t.Fatalf("a channel that works was reported: %v", got)
	}
	broken.Store(true)
	got := waitNotice(t, notices, 1)
	if !strings.HasPrefix(got[0], "ops:") || !strings.Contains(got[0], "bot") || !strings.Contains(got[0], "401") {
		t.Fatalf("%v", got)
	}
	// Still broken in the rounds after: said once.
	before := rounds.Load()
	for rounds.Load() < before+2 {
		time.Sleep(20 * time.Millisecond)
	}
	if got := notices(); len(got) != 1 {
		t.Fatalf("told %d times: %v", len(got), got)
	}
	broken.Store(false)
	got = waitNotice(t, notices, 2)
	if !strings.Contains(got[1], "bot") || strings.Contains(got[1], "401") {
		t.Fatalf("%v", got)
	}
	for _, n := range got {
		if strings.Contains(n, "mail") || strings.Contains(n, "chat") {
			t.Fatalf("a channel that cannot be checked or works was named: %v", got)
		}
	}
}

// 0 turns the checks off.
func TestChannelChecksCanBeTurnedOff(t *testing.T) {
	var asked atomic.Int32
	notices := checkEnv(t, "0s", func(notify.Channel) (bool, error) { asked.Add(1); return true, errors.New("broken") })
	time.Sleep(2500 * time.Millisecond)
	if asked.Load() != 0 || len(notices()) != 0 {
		t.Fatalf("asked %d times, %v", asked.Load(), notices())
	}
}
