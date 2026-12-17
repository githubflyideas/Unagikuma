package app

import (
	"testing"
	"time"
)

// A handover steps the old master down after a wait. The wait belongs to
// the app: ending the app ends it, without stepping down on a closed
// database, and nothing is left running.
func TestHandoverStepDownEndsWithTheApp(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	a.opts.HandoverWait = time.Hour
	a.scheduleSupersede(5, "peer")
	a.scheduleSupersede(6, "peer") // a second one is no different
	done := make(chan struct{})
	go func() { a.stopBackground(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the app cannot end while a step-down waits")
	}
	if s := a.SupersededBy(); s != nil {
		t.Fatalf("stepped down at shutdown: %+v", s)
	}
	// After the app ended, no new wait starts.
	a.opts.HandoverWait = time.Millisecond
	a.scheduleSupersede(7, "peer")
	time.Sleep(50 * time.Millisecond)
	if s := a.SupersededBy(); s != nil {
		t.Fatalf("a step-down started after the app ended: %+v", s)
	}
}

// With the app running, the step-down still happens after the wait.
func TestHandoverStepDownHappensAfterTheWait(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	a.opts.HandoverWait = 20 * time.Millisecond
	a.scheduleSupersede(5, "peer")
	deadline := time.Now().Add(3 * time.Second)
	for a.SupersededBy() == nil {
		if time.Now().After(deadline) {
			t.Fatal("never stepped down")
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.stopBackground()
}
