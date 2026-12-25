package notify

import (
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/observation"
)

// An alert's site line says, for every other site, whether its word came
// after the failure began here or from before it, and how long before.
// The sending site and sites with no recent word get no such note.
func TestObservationText(t *testing.T) {
	since := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	s := &observation.Snapshot{Since: since, Rows: []observation.Row{
		{NodeID: "a", Status: "down", ReceivedAt: since.Add(30 * time.Second)},
		{NodeID: "b", Status: "up", ReceivedAt: since.Add(8 * time.Second), AgeMS: 2000},
		{NodeID: "c", Status: "up", ReceivedAt: since.Add(-10 * time.Second), AgeMS: 30000},
		{NodeID: "d", Status: "up", Stale: true},
	}}
	s.Mark("a")
	got := ObservationText("en", s, "a")
	for _, want := range []string{"a ✗", "b ✓ (checked after the failure)", "c ✓ (40s before the failure)", "d ⊘"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "a ✗ (") || strings.Contains(got, "d ⊘ (") {
		t.Errorf("note on the sender or a stale site: %q", got)
	}
	// Not about a failure (no Since): marks only.
	plain := ObservationText("en", &observation.Snapshot{Rows: s.Rows}, "a")
	if strings.Contains(plain, "(") {
		t.Errorf("notes without a failure: %q", plain)
	}
	if zh := ObservationText("zh", s, "a"); !strings.Contains(zh, "失败后复查") || !strings.Contains(zh, "故障前") {
		t.Errorf("zh: %q", zh)
	}
}

// A recovery says the same of the moment it was back: a site that still
// calls it down has not checked since.
func TestObservationTextOfARecovery(t *testing.T) {
	back := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	s := &observation.Snapshot{Since: back, Recovery: true, Rows: []observation.Row{
		{NodeID: "a", Status: "up", ReceivedAt: back.Add(-time.Second)},
		{NodeID: "b", Status: "down", ReceivedAt: back.Add(-20 * time.Second)},
		{NodeID: "c", Status: "down", Down: 2, Of: 2, ReceivedAt: back.Add(-20 * time.Second)},
		{NodeID: "d", Status: "up", ReceivedAt: back.Add(3 * time.Second)},
	}}
	s.Mark("a")
	if got, want := ObservationText("en", s, "a"), "a ✓, b ✗ (20s before the recovery), c ✗ 2/2 (20s before the recovery), d ✓ (checked after the recovery)"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if zh := ObservationText("zh", s, "a"); !strings.Contains(zh, "恢复前 20") || !strings.Contains(zh, "恢复后复查") {
		t.Errorf("zh: %q", zh)
	}
	for i, want := range []bool{false, true, true, false} {
		if s.Rows[i].Before != want {
			t.Errorf("%s: before=%v", s.Rows[i].NodeID, s.Rows[i].Before)
		}
	}
}
