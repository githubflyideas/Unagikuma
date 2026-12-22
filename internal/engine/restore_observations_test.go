package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/observation"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

type restoreObsSink struct {
	*memSink
}

func (s *restoreObsSink) RecordSiteObservation(observation.Row) error { return nil }
func (s *restoreObsSink) SiteObservationSnapshot(string, string, []string, time.Time) (*observation.Snapshot, error) {
	return &observation.Snapshot{Rows: []observation.Row{{NodeID: "a", Status: "down"}, {NodeID: "b", Status: "up"}}}, nil
}

// Startup order is Restore, then the first Apply. A pending alert restored
// from the store must still carry the sites' observations.
func TestRestoredPendingAlertGetsObservationsAfterFirstApply(t *testing.T) {
	e := New(Deps{Sink: &restoreObsSink{memSink: newMemSink()}})
	in := &Intent{ID: "i1", State: IntentPending, Kind: "PROBLEM", Message: notify.Message{Kind: "PROBLEM", Monitor: "web", Title: "web", Lang: "en", Site: "a"}}
	e.Restore(nil, nil, []*Intent{in})

	ts, _ := tunables.New(nil)
	e.Apply(Config{Tunables: ts, Location: time.UTC, SourceNode: "a", Nodes: []NodeSpec{{Name: "b"}},
		ObservationSites: map[string][]string{"web": {"a", "b"}},
		Monitors:         []MonitorSpec{{Name: "web", DefHash: "h", Interval: time.Minute}}})

	got := e.intents["i1"]
	if got == nil || got.obs == nil {
		t.Fatal("restored pending alert has no observation lookup after the first Apply")
	}
	if snap := got.obs.get(); snap == nil || len(snap.Rows) != 2 {
		t.Fatalf("observation lookup returned %+v", snap)
	}
	deadline := time.Now().Add(2 * time.Second)
	var line string
	for time.Now().Before(deadline) {
		line = digestLine(got)
		if strings.Contains(line, "a ✗, b ✓") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("digest line of restored alert missing observations: %q", line)
}

// The digest is built in the engine loop: a slow store must not hold it.
func TestDigestLineDoesNotWaitForSlowObservations(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	in := &Intent{
		Kind:    "PROBLEM",
		Message: notify.Message{Kind: "PROBLEM", Monitor: "web", Title: "web", Lang: "en", Site: "a"},
		obs: &obsFetch{
			read: func() (*observation.Snapshot, error) {
				<-release
				return &observation.Snapshot{Rows: []observation.Row{{NodeID: "a", Status: "down"}}}, nil
			},
			wait: 3 * time.Second,
			log:  func(string, ...any) {},
		},
	}
	in.obs.prefetch()
	start := time.Now()
	line := digestLine(in)
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("digestLine waited %v for a slow observation read", d)
	}
	if strings.Contains(line, "✗") {
		t.Fatalf("unfinished read was used: %q", line)
	}
}
