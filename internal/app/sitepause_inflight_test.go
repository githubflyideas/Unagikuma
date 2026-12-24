package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/observation"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// blockingProbe answers at once until armed; then the next "web" round
// waits until it is released, so a check can be in flight while the
// monitor is paused.
type blockingProbe struct {
	mu      sync.Mutex
	armed   bool
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (p *blockingProbe) run(ctx context.Context, s probe.Spec) probe.Result {
	p.mu.Lock()
	armed := p.armed
	p.mu.Unlock()
	if armed && s.Name == "web" {
		p.once.Do(func() { close(p.started) })
		<-p.release
	}
	return probe.Result{Vote: probe.VoteOK, Reason: probe.ReasonOK, Latency: 3 * time.Millisecond}
}

func localObservation(t *testing.T, a *App) observation.Row {
	t.Helper()
	hash := a.EffectiveConfig().FindMonitor("web").DefHash
	snap, err := a.store.SiteObservationSnapshot("web", hash, []string{a.nodeName()}, time.Now())
	if err != nil || snap == nil || len(snap.Rows) != 1 {
		t.Fatalf("snapshot: %v %+v", err, snap)
	}
	return snap.Rows[0]
}

func waitForObservation(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

// A check that was already running when the monitor was paused here must
// not overwrite the "paused" observation the other sites are shown.
func TestInFlightCheckDoesNotOverwritePausedObservation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "monitors.conf"), []byte(testConfig+"b IN NODE Beijing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := &blockingProbe{started: make(chan struct{}), release: make(chan struct{})}
	a, err := New(Options{DataDir: dir, Probe: p.run, Instance: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.store.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	defer func() { cancel(); <-done }()

	waitForObservation(t, "first up observation", func() bool { return localObservation(t, a).Status == "up" })

	p.mu.Lock()
	p.armed = true
	p.mu.Unlock()
	select {
	case <-p.started:
	case <-time.After(15 * time.Second):
		t.Fatal("no web round started")
	}
	if n, err := a.SetLocalPaused([]string{"web"}, true, "admin"); err != nil || n != 1 {
		t.Fatalf("pause n=%d err=%v", n, err)
	}
	if got := localObservation(t, a).Status; got != "paused" {
		t.Fatalf("right after pause: %s", got)
	}
	close(p.release)
	time.Sleep(1500 * time.Millisecond)
	if got := localObservation(t, a).Status; got != "paused" {
		t.Fatalf("the in-flight check overwrote the paused observation: %s", got)
	}
}
