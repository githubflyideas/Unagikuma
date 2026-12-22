package server

import (
	"testing"

	"github.com/githubflyideas/unagikuma/internal/observation"
)

func obsRow(name, status string, sites ...observation.Row) rowJSON {
	r := rowJSON{Name: name, Status: status}
	if sites != nil {
		r.Observations = &observation.Snapshot{Rows: sites}
	}
	return r
}

func TestSortRowsWorstNodeParticipates(t *testing.T) {
	up := observation.Row{NodeID: "a", Status: "up"}
	down := observation.Row{NodeID: "b", Status: "down"}
	down2 := observation.Row{NodeID: "c", Status: "down"}
	stale := observation.Row{NodeID: "b", Status: "up", Stale: true}
	rows := []rowJSON{
		obsRow("healthy", "ok", up, up, up),
		obsRow("one-down", "ok", up, down, up),
		obsRow("two-down", "ok", up, down, down2),
		obsRow("one-stale", "ok", up, stale, up),
		obsRow("local-critical", "critical"),
		obsRow("plain-ok", "ok"),
	}
	sortRows(rows, "status", false)
	want := []string{"two-down", "one-down", "local-critical", "one-stale", "healthy", "plain-ok"}
	// local-critical and one-down share rank 0; one-down has a counted
	// bad site, local-critical none, so one-down first. two-down ahead
	// of both.
	for i, w := range want {
		if rows[i].Name != w {
			t.Fatalf("position %d = %s, want %s (order %v)", i, rows[i].Name, w, rows)
		}
	}
}
