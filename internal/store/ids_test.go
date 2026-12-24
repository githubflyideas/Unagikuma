package store

import (
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
)

func TestRenameKeepsHistoryAndRetiredComeBack(t *testing.T) {
	s, c, _ := open(t)
	if err := s.SyncMonitors([]MonitorDef{{"web", "h1"}, {"db", "h2"}}); err != nil {
		t.Fatal(err)
	}
	id := s.MonitorID("web")
	at := t0
	for i := 0; i < 30; i++ {
		s.Verdict(verdict("web", at, "ok", true, 10))
		at = at.Add(time.Minute)
	}
	s.Flush()
	inc := &engine.Incident{Monitor: "web", Kind: engine.IncidentNormal}
	if err := s.SaveIncident(inc); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameMonitor("web", "site"); err != nil {
		t.Fatal(err)
	}
	// A round queued under the old name lands on the renamed monitor.
	s.Verdict(verdict("web", at, "ok", true, 10))
	s.Flush()
	if err := s.SyncMonitors([]MonitorDef{{"site", "h1"}, {"db", "h2"}}); err != nil {
		t.Fatal(err)
	}
	c.t = at.Add(time.Minute)
	if s.MonitorID("site") != id || s.MonitorID("web") != id {
		t.Fatalf("ids: site=%d web=%d want %d", s.MonitorID("site"), s.MonitorID("web"), id)
	}
	u, _ := s.UptimeOf("site", t0, c.t)
	if u.Ratio == nil || *u.Ratio != 1 || u.UpS < 29*60 {
		t.Fatalf("history lost on rename: %+v", u)
	}
	if got, _ := s.Incident(inc.ID); got.Monitor != "site" {
		t.Fatalf("incident not moved: %+v", got)
	}

	// Deleted, then back with the same definition (a rollback): same id.
	if err := s.SyncMonitors([]MonitorDef{{"db", "h2"}}); err != nil {
		t.Fatal(err)
	}
	if s.MonitorID("site") != 0 {
		t.Fatal("deleted monitor still active")
	}
	if err := s.SyncMonitors([]MonitorDef{{"site", "h1"}, {"db", "h2"}}); err != nil {
		t.Fatal(err)
	}
	if s.MonitorID("site") != id {
		t.Fatal("restored monitor did not get its history back")
	}
	// A new monitor reusing the name for another check starts afresh.
	s.SyncMonitors([]MonitorDef{{"db", "h2"}})
	s.SyncMonitors([]MonitorDef{{"site", "other"}, {"db", "h2"}})
	if s.MonitorID("site") == id {
		t.Fatal("a different check under an old name must not inherit its history")
	}
	if u, _ := s.UptimeOf("site", t0, c.t); u.Ratio != nil {
		t.Fatalf("new monitor has old history: %+v", u)
	}
}

func TestFailingFromTheStartIsZero(t *testing.T) {
	s, c, _ := open(t)
	at := t0
	// attempts=3: two SOFT rounds, then HARD.
	for i := 0; i < 60; i++ {
		s.Verdict(verdict("new", at, "critical", i >= 2, 0))
		at = at.Add(time.Minute)
	}
	s.Flush()
	c.t = at
	u, _ := s.UptimeOf("new", t0, at)
	if u.Ratio == nil || *u.Ratio != 0 {
		t.Fatalf("a monitor that never worked must be 0%%: %+v", u)
	}
	day, _ := s.UptimeOf("new", at.Add(-24*time.Hour), at)
	if day.Coverage > 0.05 {
		t.Fatalf("one hour is not a day of data: coverage %.2f", day.Coverage)
	}
	// A SOFT failure that recovers counts as up.
	at = at.Add(time.Minute)
	for i := 0; i < 10; i++ {
		st := "ok"
		if i == 3 || i == 4 {
			st = "critical"
		}
		s.Verdict(verdict("flap", at, st, st == "ok", 0))
		at = at.Add(time.Minute)
	}
	s.Flush()
	c.t = at
	if u, _ := s.UptimeOf("flap", t0, at); u.Ratio == nil || *u.Ratio != 1 {
		t.Fatalf("recovered SOFT failure counted down: %+v", u)
	}
}

func TestDegradedTimeIsCounted(t *testing.T) {
	s, c, _ := open(t)
	at := t0
	for i := 0; i < 20; i++ {
		st := "ok"
		if i >= 10 {
			st = "degraded"
		}
		s.Verdict(verdict("slow", at, st, true, 900))
		at = at.Add(time.Minute)
	}
	s.Flush()
	c.t = at
	u, _ := s.UptimeOf("slow", t0, at)
	if u.Ratio == nil || *u.Ratio != 1 || u.DegradedS < 9*60 || u.DegradedS > 10*60 {
		t.Fatalf("%+v", u)
	}
}
