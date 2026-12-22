package notify

import (
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/observation"
)

func TestObservationSummaryOnProblemAndRecovery(t *testing.T) {
	for _, kind := range []string{"PROBLEM", "RECOVERY"} {
		m := &Message{Kind: kind, Monitor: "web", Lang: "zh", Observations: &observation.Snapshot{Rows: []observation.Row{{NodeID: "a", Status: "down"}, {NodeID: "b", Status: "up"}, {NodeID: "c", Status: "up"}}, Gateway: "down", Uplink: "wan_down"}}
		_, body := Render(m)
		// The snapshot still carries gateway/uplink as structured data, but
		// the rendered line must end after the node list: no gateway/uplink
		// suffix, whatever the values are.
		if !strings.Contains(body, "a ✗, b ✓, c ✓") || strings.Contains(body, "2/3") ||
			strings.Contains(body, "网关") || strings.Contains(body, "上联") || strings.Contains(body, "wan_down") {
			t.Fatal(kind, body)
		}
	}
	// Same rule in English, pinned to the exact line.
	m := &Message{Kind: "PROBLEM", Monitor: "web", Lang: "en", Observations: &observation.Snapshot{Rows: []observation.Row{{NodeID: "a", Status: "down"}, {NodeID: "b", Status: "up"}}, Gateway: "ok", Uplink: "ok"}}
	_, body := Render(m)
	if !strings.Contains(body, "Observations: a ✗, b ✓") || strings.Contains(body, "gateway:") || strings.Contains(body, "uplink:") {
		t.Fatal(body)
	}
	m = &Message{Kind: "PROBLEM", Lang: "zh"}
	_, body = Render(m)
	if strings.Contains(body, "各站观测") {
		t.Fatal("single node has cluster context", body)
	}
}

func TestObservationsInTemplatesAndPausedMark(t *testing.T) {
	m := &Message{
		Kind:    "PROBLEM",
		Monitor: "web",
		Title:   "Web",
		Status:  "critical",
		Site:    "Beijing",
		Lang:    "zh",
		Observations: &observation.Snapshot{
			Since: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			Rows: []observation.Row{
				{NodeID: "master", Title: "Beijing", Status: "down", CheckedAt: time.Date(2026, 6, 1, 12, 0, 1, 0, time.UTC)},
				{NodeID: "b", Status: "paused", CheckedAt: time.Date(2026, 6, 1, 11, 50, 0, 0, time.UTC)},
				{NodeID: "c", Status: "up", CheckedAt: time.Date(2026, 6, 1, 12, 0, 2, 0, time.UTC)},
			},
		},
	}
	text := ObservationText("zh", m.Observations, m.Site)
	if !strings.Contains(text, "Beijing ✗") || strings.Contains(text, "Beijing ✗ (") {
		t.Fatalf("self matched by title should not carry peer suffix: %q", text)
	}
	if !strings.Contains(text, "b ⏸") || strings.Contains(text, "b ⏸ (") {
		t.Fatalf("paused node should render pause mark without age suffix: %q", text)
	}
	if !strings.Contains(text, "c ✓ (") {
		t.Fatalf("other active node should carry timing suffix: %q", text)
	}
	_, body := textOf(map[string]string{"template": "{{.Name}}\n{{.ObservationsText}}"}, m)
	if !strings.Contains(body, "Beijing ✗") || !strings.Contains(body, "b ⏸") || !strings.Contains(body, "c ✓") {
		t.Fatalf("template missing ObservationsText: %q", body)
	}
}

// A channel template that never mentions the observations still
// carries every site's state, once; one that names them is not doubled.
func TestTemplateWithoutObservationsStillCarriesSites(t *testing.T) {
	m := &Message{Kind: "PROBLEM", Monitor: "web", Title: "Web", Lang: "en", Site: "osa",
		Observations: &observation.Snapshot{Rows: []observation.Row{
			{NodeID: "chiba", Status: "up"}, {NodeID: "osa", Status: "down"}, {NodeID: "unagikuma", Status: "up"}}}}
	_, body := textOf(map[string]string{"template": "{{.Name}} down"}, m)
	if !strings.Contains(body, "chiba ✓, osa ✗, unagikuma ✓") {
		t.Fatalf("template alert lacks site states: %q", body)
	}
	_, body = textOf(map[string]string{"template": "{{.Name}}\n{{.ObservationsText}}"}, m)
	if strings.Count(body, "osa ✗") != 1 {
		t.Fatalf("site states doubled: %q", body)
	}
	// The example a channel test sends shows the site line too.
	_, body = Render(sampleMessage(nil))
	if !strings.Contains(body, "chiba ✓, osa ✗, unagikuma ✓") {
		t.Fatalf("sample alert lacks site states: %q", body)
	}
}
