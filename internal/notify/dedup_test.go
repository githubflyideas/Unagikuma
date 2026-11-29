package notify

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/observation"
)

// fromSite is problem() as one site of a cluster sent it, with what the
// sites last said about the monitor.
func fromSite(site, kind string, rows ...observation.Row) *Message {
	m := problem()
	m.Site, m.Kind, m.Instance = site, kind, "host-"+site
	m.GlobalIncidentID = site + ":epoch:7" // differs per site, as in a cluster
	m.Observations = &observation.Snapshot{Rows: rows}
	return m
}

func row(node, status string, stale bool) observation.Row {
	return observation.Row{NodeID: node, Status: status, Stale: stale}
}

// Every site files the same problem under one key; alone, nothing changes.
func TestDedupKeyIsOneForTheCluster(t *testing.T) {
	a, b := fromSite("a", "PROBLEM"), fromSite("b", "PROBLEM")
	if a.DedupKey() != b.DedupKey() || a.DedupKey() != "unagikuma-core-ntp" {
		t.Fatalf("keys differ: %q %q", a.DedupKey(), b.DedupKey())
	}
	if k := problem().DedupKey(); k != "unagikuma-home:epoch-test:42" {
		t.Fatalf("a single machine's key changed: %q", k)
	}
	sys := fromSite("a", "SYSTEM")
	if sys.DedupKey() != "unagikuma-a:epoch:7" {
		t.Fatalf("a site's own notice must keep its own key: %q", sys.DedupKey())
	}
}

func TestOthersDown(t *testing.T) {
	cases := []struct {
		name string
		rows []observation.Row
		want bool
	}{
		{"all up", []observation.Row{row("a", "up", false), row("b", "up", false)}, false},
		{"another still down", []observation.Row{row("a", "up", false), row("b", "down", false)}, true},
		{"only this site down", []observation.Row{row("a", "down", false)}, false},
		{"another's word is old", []observation.Row{row("a", "up", false), row("b", "down", true)}, false},
	}
	for _, c := range cases {
		if got := fromSite("a", "RECOVERY", c.rows...).OthersDown(); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if problem().OthersDown() {
		t.Error("a single machine has no other sites")
	}
}

// The site that recovers first leaves the service's alert open; the last
// one closes it. The problem itself is sent by every site, under one key.
func TestPagerDutyStaysOpenUntilTheLastSiteRecovers(t *testing.T) {
	cap := &capture{}
	srv := cap.server(t)
	s := &Sender{Client: &http.Client{Transport: rewrite{srv.URL}}}
	ch := Channel{Name: "pd", Kind: "webhook", Opts: map[string]string{"preset": "pagerduty", "routing-key": "rk"}}
	send := func(m *Message) Attempt { return s.Send(context.Background(), ch, m) }

	for _, site := range []string{"a", "b"} {
		if a := send(fromSite(site, "PROBLEM")); !a.OK {
			t.Fatalf("problem from %s: %+v", site, a)
		}
		if _, body := cap.last(); !strings.Contains(string(body), `"dedup_key":"unagikuma-core-ntp"`) || !strings.Contains(string(body), `"event_action":"trigger"`) {
			t.Fatalf("problem from %s: %s", site, body)
		}
	}
	sent := len(cap.reqs)
	// a recovers while b still sees the failure: delivered, but nothing sent.
	a := send(fromSite("a", "RECOVERY", row("a", "up", false), row("b", "down", false)))
	if !a.OK || !strings.Contains(a.Response, "held") || len(cap.reqs) != sent {
		t.Fatalf("held recovery: %+v, %d requests (was %d)", a, len(cap.reqs), sent)
	}
	// b recovers last: now it closes the alert.
	if a := send(fromSite("b", "RECOVERY", row("a", "up", false), row("b", "up", false))); !a.OK {
		t.Fatalf("last recovery: %+v", a)
	}
	if _, body := cap.last(); !strings.Contains(string(body), `"event_action":"resolve"`) || !strings.Contains(string(body), `"dedup_key":"unagikuma-core-ntp"`) {
		t.Fatalf("last recovery: %s", body)
	}
	// A single machine recovers as before.
	m := problem()
	m.Kind = "RECOVERY"
	send(m)
	if _, body := cap.last(); !strings.Contains(string(body), `"event_action":"resolve"`) {
		t.Fatalf("single machine: %s", body)
	}
}
