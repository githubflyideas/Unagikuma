package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
)

// The event log's search box finds a part of a monitor's name or of the
// recorded text, whatever the case; % and _ are plain characters there.
// Since and Until cut the log to a window of time (the time machine).
func TestEventsTextAndWindow(t *testing.T) {
	s, _, _ := open(t)
	add := func(sec int, mon, msg string) {
		s.Event(engine.Event{At: t0.Add(time.Duration(sec) * time.Second), Type: engine.EventState, Severity: "critical", Monitor: mon, Message: msg})
	}
	add(0, "web-shop", "ok -> critical")
	add(10, "db-main", "connection refused")
	add(20, "web_api", "100% packet loss")
	add(30, "", "configuration applied")
	add(40, "mail", "Certificate expires soon")
	s.Flush()
	got := func(f EventFilter) []string {
		t.Helper()
		p, err := s.Events(f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range p.Items {
			out = append(out, e.Monitor+"|"+e.Message)
		}
		return out
	}
	eq := func(name string, a []string, want ...string) {
		t.Helper()
		if len(a) != len(want) {
			t.Fatalf("%s: got %q, want %q", name, a, want)
		}
		for i := range a {
			if a[i] != want[i] {
				t.Fatalf("%s: got %q, want %q", name, a, want)
			}
		}
	}
	eq("part of a name", got(EventFilter{Text: "WEB"}), "web_api|100% packet loss", "web-shop|ok -> critical")
	eq("part of the text", got(EventFilter{Text: "refused"}), "db-main|connection refused")
	eq("case of the text", got(EventFilter{Text: "certificate EXPIRES"}), "mail|Certificate expires soon")
	eq("% is literal", got(EventFilter{Text: "100%"}), "web_api|100% packet loss")
	eq("_ is literal", got(EventFilter{Text: "web_"}), "web_api|100% packet loss")
	eq("a lone % finds only a %", got(EventFilter{Text: "%"}), "web_api|100% packet loss")
	eq("nothing", got(EventFilter{Text: "nowhere"}))
	eq("with the exact monitor", got(EventFilter{Text: "critical", Monitor: "web-shop"}), "web-shop|ok -> critical")

	eq("window", got(EventFilter{Since: t0.Add(10 * time.Second), Until: t0.Add(30 * time.Second)}),
		"|configuration applied", "web_api|100% packet loss", "db-main|connection refused")
	eq("since only", got(EventFilter{Since: t0.Add(35 * time.Second)}), "mail|Certificate expires soon")
	eq("until only", got(EventFilter{Until: t0.Add(5 * time.Second)}), "web-shop|ok -> critical")
	eq("window and text", got(EventFilter{Text: "web", Until: t0.Add(15 * time.Second)}), "web-shop|ok -> critical")

	// A team member's search stays within the monitors they may see.
	only := []string{"db-main"}
	eq("search within a group", got(EventFilter{Text: "web", Only: &only}))
}

// A search whose caller has gone away stops: the request's context reaches
// the query, so a cancelled search does not go on scanning the log.
func TestEventsStopWhenTheCallerLeaves(t *testing.T) {
	s, _, _ := open(t)
	s.Event(engine.Event{At: t0, Type: engine.EventState, Severity: "critical", Monitor: "web", Message: "down"})
	s.Flush()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.EventsContext(ctx, EventFilter{Text: "down"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled search: %v, want context.Canceled", err)
	}
	if p, err := s.EventsContext(context.Background(), EventFilter{Text: "down"}); err != nil || len(p.Items) != 1 {
		t.Fatalf("search: %v %v", p, err)
	}
}
