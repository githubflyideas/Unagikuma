package notify

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/observation"
)

// A webhook body template that never mentions the sites still carries
// every site's state, whatever shape the body takes; one that names
// them is not doubled.
func TestWebhookBodyStillCarriesSites(t *testing.T) {
	m := &Message{Kind: "PROBLEM", Monitor: "web", Title: "Web", Type: "HTTP",
		Target: "https://example.com", Lang: "zh", Site: "osa",
		Observations: &observation.Snapshot{Rows: []observation.Row{
			{NodeID: "chiba", Status: "up"}, {NodeID: "osa", Status: "down"}, {NodeID: "unagikuma", Status: "up"}}}}
	send := func(opts map[string]string) string {
		t.Helper()
		s := newStandIn(t)
		a := s.sender().Send(t.Context(), Channel{Name: "c", Kind: "webhook", Opts: opts}, m)
		if !a.OK || len(s.reqs) != 1 {
			t.Fatalf("send failed: %+v", a)
		}
		return string(s.reqs[0].body)
	}
	// Custom JSON body naming only the title gains the fields.
	body := send(map[string]string{"url": "https://hook.example.com/in", "body": `{"text":"{{.Title}} down"}`})
	var obj map[string]any
	if err := json.Unmarshal([]byte(body), &obj); err != nil {
		t.Fatalf("webhook body not JSON: %v %s", err, body)
	}
	if obj["observations"] == nil || !strings.Contains(body, "chiba ✓, osa ✗, unagikuma ✓") {
		t.Fatalf("custom webhook body lacks site states: %s", body)
	}
	// A body that already carries them is left alone, once.
	body = send(map[string]string{"url": "https://hook.example.com/in", "body": `{"text":"{{.Text}}"}`})
	if strings.Count(body, "osa ✗") != 1 || strings.Contains(body, "observations_text") {
		t.Fatalf("site states doubled or fields added: %s", body)
	}
	// Form and text bodies gain the line too.
	body = send(map[string]string{"url": "https://hook.example.com/in", "content-type": "form", "body": "text={{.Title}}"})
	if !strings.Contains(body, "observations_text="+url.QueryEscape("各站观测：chiba ✓, osa ✗, unagikuma ✓")) {
		t.Fatalf("form webhook body lacks site states: %s", body)
	}
	body = send(map[string]string{"url": "https://hook.example.com/in", "content-type": "text", "body": "{{.Title}} down"})
	if !strings.Contains(body, "各站观测：chiba ✓, osa ✗, unagikuma ✓") {
		t.Fatalf("text webhook body lacks site states: %s", body)
	}
	// A title-only preset (SMS) names the sites in the title.
	body = send(map[string]string{"preset": "clicksend", "username": "u", "api-key": "k", "to": "+100", "from": "x"})
	if !strings.Contains(body, "chiba ✓, osa ✗, unagikuma ✓") {
		t.Fatalf("title-only preset lacks site states: %s", body)
	}
	// A preset carrying the text keeps the line once.
	body = send(map[string]string{"preset": "mattermost", "url": "https://mm.example.com/hooks/x"})
	if strings.Count(body, "osa ✗") != 1 {
		t.Fatalf("preset site states missing or doubled: %s", body)
	}
	// Single machine: nothing is added anywhere.
	single := *m
	single.Observations = nil
	s := newStandIn(t)
	a := s.sender().Send(t.Context(), Channel{Name: "c", Kind: "webhook",
		Opts: map[string]string{"url": "https://hook.example.com/in", "body": `{"text":"{{.Title}}"}`}}, &single)
	if !a.OK || strings.Contains(string(s.reqs[0].body), "observations") {
		t.Fatalf("single-machine webhook gained observations: %s", s.reqs[0].body)
	}
}
