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

// A composite monitor follows the states of its members: all of them by
// default, or need= of them; paused members are not counted.
func TestCompositeFollowsMembers(t *testing.T) {
	var mu sync.Mutex
	failing := map[string]bool{"a": true}
	e := New(Deps{
		Probe: func(_ context.Context, s probe.Spec) probe.Result {
			mu.Lock()
			defer mu.Unlock()
			if failing[s.Name] {
				return probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonTimeout}
			}
			return probe.Result{Vote: probe.VoteOK, Reason: probe.ReasonOK}
		},
		Send:      func(context.Context, notify.Channel, *notify.Message) notify.Attempt { return notify.Attempt{OK: true} },
		Sink:      newMemSink(),
		HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways:  func() ([]netscope.Gateway, error) { return nil, nil },
	})
	ts, err := tunables.New(map[string]string{"engine.first-round-delay": "0s", "localnet.enabled": "off", "suspend.tick": "200ms"})
	if err != nil {
		t.Fatal(err)
	}
	mon := func(name string) MonitorSpec {
		return MonitorSpec{Name: name, Title: name, Attempts: 1, RecoverAttempts: 1, DefHash: name, Interval: 300 * time.Millisecond, Retry: 300 * time.Millisecond,
			Probe: probe.Spec{Name: name, Type: "TCP", Target: "127.0.0.1:1", Timeout: time.Second}}
	}
	comp := func(name string, need int, members ...string) MonitorSpec {
		return MonitorSpec{Name: name, Title: name, Composite: true, Members: members, Need: need, Attempts: 1, RecoverAttempts: 1, DefHash: name + "-d",
			Interval: time.Minute, Probe: probe.Spec{Name: name, Type: "COMPOSITE"}}
	}
	e.Apply(Config{Tunables: ts, Location: time.UTC, Monitors: []MonitorSpec{
		mon("a"), mon("b"), mon("c"), comp("all", 0, "a", "b", "c"), comp("two", 2, "a", "b", "c"), comp("paused", 0, "a", "b"),
	}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	status := func(name string) string { r, _ := e.Row(name); return r.Status }
	waitFor := func(name, want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for status(name) != want {
			if time.Now().After(deadline) {
				t.Fatalf("%s is %q, want %q", name, status(name), want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitFor("all", StatusCritical) // a is down
	waitFor("two", StatusOK)       // b and c are up
	r, _ := e.Row("all")
	if r.Detail == "" || r.Type != "COMPOSITE" {
		t.Errorf("row: type %q detail %q", r.Type, r.Detail)
	}
	mu.Lock()
	failing["a"] = false
	mu.Unlock()
	e.CheckNow("a")
	waitFor("all", StatusOK)
	mu.Lock()
	failing["b"], failing["c"] = true, true
	mu.Unlock()
	e.CheckNow("b")
	e.CheckNow("c")
	waitFor("two", StatusCritical) // only a is up
	if err := e.CheckNow("all"); err == nil {
		t.Error("a composite monitor was checked by hand")
	}
}

func TestCompositeResultCounting(t *testing.T) {
	e := &Engine{monitors: map[string]*MonitorSpec{}, states: map[string]*monRuntime{}}
	add := func(name, avail string, paused bool) {
		e.monitors[name] = &MonitorSpec{Name: name, Paused: paused}
		e.states[name] = &monRuntime{State: MonState{Avail: avail, Hard: true}}
	}
	add("up1", StatusOK, false)
	add("up2", StatusOK, false)
	add("down", StatusCritical, false)
	add("new", StatusPending, false)
	add("off", StatusCritical, true)
	for _, c := range []struct {
		members []string
		need    int
		want    probe.Vote
	}{
		{[]string{"up1", "up2"}, 0, probe.VoteOK},
		{[]string{"up1", "down"}, 0, probe.VoteFail},
		{[]string{"up1", "down"}, 1, probe.VoteOK},
		{[]string{"up1", "off"}, 0, probe.VoteOK},              // a paused member is not counted
		{[]string{"off"}, 0, probe.VoteAbstain},                // nothing is watched
		{[]string{"up1", "new"}, 0, probe.VoteAbstain},         // not every member has been checked yet
		{[]string{"down", "new"}, 0, probe.VoteFail},           // one down is enough to fail "all"
		{[]string{"up1", "down", "new"}, 2, probe.VoteAbstain}, // the new one may still make two
		{[]string{"up1", "down", "down"}, 2, probe.VoteFail},
		{[]string{"up1", "ghost"}, 0, probe.VoteOK}, // a member that is gone is not counted
	} {
		if got := e.compositeResult(&MonitorSpec{Members: c.members, Need: c.need}).Vote; got != c.want {
			t.Errorf("%v need %d: %v, want %v", c.members, c.need, got, c.want)
		}
	}
}

func TestCompositeIgnoresSoftCritical(t *testing.T) {
	e := &Engine{monitors: map[string]*MonitorSpec{
		"a": {Name: "a"},
		"b": {Name: "b"},
	}, states: map[string]*monRuntime{
		"a": {State: MonState{Avail: StatusOK, Hard: true}},
		"b": {State: MonState{Avail: StatusCritical, Hard: false, Attempt: 1}},
	}}
	if got := e.compositeResult(&MonitorSpec{Members: []string{"a", "b"}, Need: 2}).Vote; got == probe.VoteFail {
		t.Fatalf("SOFT critical member caused immediate composite failure")
	}
}

func TestCompositeAllSoftCritical(t *testing.T) {
	// Every member SOFT-critical (attempts not exhausted): the composite
	// neither fails nor reads OK; it abstains until members go HARD.
	e := &Engine{monitors: map[string]*MonitorSpec{
		"a": {Name: "a"},
		"b": {Name: "b"},
	}, states: map[string]*monRuntime{
		"a": {State: MonState{Avail: StatusCritical, Hard: false, Attempt: 1}},
		"b": {State: MonState{Avail: StatusCritical, Hard: false, Attempt: 2}},
	}}
	got := e.compositeResult(&MonitorSpec{Members: []string{"a", "b"}, Need: 1})
	if got.Vote != probe.VoteAbstain {
		t.Fatalf("all-SOFT composite: got %+v, want abstain", got)
	}
}
