package server

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/store"
)

func TestPushRejectsCloseWaitsForInFlightWrite(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var finished atomic.Bool

	p := &pushRejects{
		window: time.Hour,
		write: func(store.AuditEntry) {
			close(started)
			<-release
			finished.Store(true)
		},
	}
	p.add(pushRejectKey{reason: "unknown_token", token: "deadbeef", addr: "127.0.0.1"})
	<-started

	closed := make(chan struct{})
	go func() {
		p.close()
		close(closed)
	}()

	select {
	case <-closed:
		t.Fatal("close() returned while write was still in flight")
	case <-time.After(30 * time.Millisecond):
	}

	close(release)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("close() did not return after write finished")
	}
	if !finished.Load() {
		t.Fatal("write did not finish before close() returned")
	}
}
