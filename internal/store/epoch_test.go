package store

import (
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"testing"
	"time"
)

func TestRestoreEpochKeepsHistoryAndStartsANewNamespace(t *testing.T) {
	s, _, _ := open(t)
	first := &engine.Incident{Kind: engine.IncidentNormal, Monitor: "web", SourceNode: "solo", State: engine.IncidentState{OpenedAt: time.Now(), Acked: true, AckedBy: "operator"}}
	if err := s.SaveIncident(first); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveIntent(&engine.Intent{ID: "queued", IncidentID: first.ID, State: engine.IntentPending, Kind: "PROBLEM", Message: notify.Message{IncidentID: first.ID}}); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Incident(first.ID)
	queue, _ := s.PendingIntents()
	if before.State.Closed || !before.State.Acked || len(queue) != 1 {
		t.Fatalf("lost state %+v %+v", before, queue)
	}
	oldEpoch, _ := s.DBEpoch()
	if err := s.RotateDBEpoch("solo"); err != nil {
		t.Fatal(err)
	}
	nextEpoch, _ := s.DBEpoch()
	after, _ := s.Incident(first.ID)
	if oldEpoch == nextEpoch || before.GlobalID != after.GlobalID {
		t.Fatal("restore reused epoch or changed history", oldEpoch, nextEpoch, before, after)
	}
	next := &engine.Incident{Kind: engine.IncidentNormal, Monitor: "next", SourceNode: "solo"}
	if err := s.SaveIncident(next); err != nil {
		t.Fatal(err)
	}
	if next.SourceEpoch != nextEpoch {
		t.Fatal("new incident reused old namespace", next)
	}
}

func TestHistorySourceIDsSurviveFullRetentionPrune(t *testing.T) {
	s, _, _ := open(t)
	if _, err := s.hist.Exec("INSERT INTO rounds(rowid,mid,at,st,flags) VALUES(50,1,1,1,0)"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hist.Exec("DELETE FROM rounds"); err != nil {
		t.Fatal(err)
	}
	res, err := s.hist.Exec("INSERT INTO rounds(mid,at,st,flags) VALUES(1,2,1,0)")
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil || id <= 50 {
		t.Fatal("pruning recycled an exported source ID/cursor", id, err)
	}
}
