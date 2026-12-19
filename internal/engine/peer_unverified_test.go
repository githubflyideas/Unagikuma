package engine

import (
	"strings"
	"testing"
	"time"
)

// While the peer_unverified incident is open, a change of the nodes that
// refuse this master's proof updates its detail in place: no second
// incident, and no second notice or "opened" event.
func TestPeerUnverifiedDetailFollowsNodes(t *testing.T) {
	sink := &traceSink{memSink: newMemSink()}
	e := New(Deps{Sink: sink})
	e.Apply(Config{Lang: "en", Location: time.UTC})

	incidents := func() (all, open int, detail string, id int64) {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		for _, inc := range sink.incidents {
			if inc.System == SystemPeerUnverified {
				all++
				if inc.State.Open() {
					open++
					detail, id = inc.Detail, inc.ID
				}
			}
		}
		return
	}
	opened := func() int {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		n := 0
		for _, ev := range sink.events {
			if ev.Data["audit"] == "system_opened" && ev.Data["system"] == SystemPeerUnverified {
				n++
			}
		}
		return n
	}
	intents := func() int {
		sink.tmu.Lock()
		defer sink.tmu.Unlock()
		return len(sink.trace)
	}

	e.PeerUnverified([]string{"10.0.0.2:8443"})
	all, open, first, id := incidents()
	if all != 1 || open != 1 || !strings.Contains(first, "10.0.0.2:8443") {
		t.Fatalf("opened: %d incidents, %d open, detail %q", all, open, first)
	}
	n0 := intents()

	// The same nodes again: nothing changes.
	e.PeerUnverified([]string{"10.0.0.2:8443"})
	if _, _, d, _ := incidents(); d != first {
		t.Fatalf("same nodes changed the detail: %q", d)
	}

	// A second node refuses the proof.
	e.PeerUnverified([]string{"10.0.0.2:8443", "10.0.0.3:8443"})
	all, open, d, id2 := incidents()
	if all != 1 || open != 1 || id2 != id {
		t.Fatalf("second node: %d incidents, %d open, id %d (was %d)", all, open, id2, id)
	}
	if !strings.Contains(d, "10.0.0.2:8443") || !strings.Contains(d, "10.0.0.3:8443") {
		t.Fatalf("second node not named in the open incident: %q", d)
	}

	// The first node is verified again, the second still refuses.
	e.PeerUnverified([]string{"10.0.0.3:8443"})
	all, open, d, id2 = incidents()
	if all != 1 || open != 1 || id2 != id {
		t.Fatalf("one recovered: %d incidents, %d open, id %d (was %d)", all, open, id2, id)
	}
	if strings.Contains(d, "10.0.0.2:8443") || !strings.Contains(d, "10.0.0.3:8443") {
		t.Fatalf("recovered node still named, or remaining one missing: %q", d)
	}
	if n := opened(); n != 1 {
		t.Fatalf("system_opened events: %d, want 1", n)
	}
	if n := intents(); n != n0 {
		t.Fatalf("notices after the address set changed: %d, want %d", n, n0)
	}

	// All verified again: resolved; a later refusal opens a new incident.
	e.PeerUnverified(nil)
	if _, open, _, _ = incidents(); open != 0 {
		t.Fatalf("still open after all were verified: %d", open)
	}
	e.PeerUnverified([]string{"10.0.0.4:8443"})
	if all, open, d, _ = incidents(); open != 1 || !strings.Contains(d, "10.0.0.4:8443") || strings.Contains(d, "10.0.0.3:8443") {
		t.Fatalf("reopened: %d incidents, %d open, detail %q", all, open, d)
	}
}
