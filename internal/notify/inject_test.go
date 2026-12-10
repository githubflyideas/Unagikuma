package notify

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

// TestTemplateTagsJSON: a tag with quotes stays inside its JSON string.
func TestTemplateTagsJSON(t *testing.T) {
	m := &Message{Kind: "PROBLEM", Monitor: "web", Title: "web", Tags: []string{`a","x":"1`}}
	out, err := renderTemplate(`{"tags":"{{.Tags}}","t":"{{index .Tags 0}}"}`, templateData(m, nil, true))
	var v map[string]any
	if err != nil || json.Unmarshal([]byte(out), &v) != nil || len(v) != 2 || v["t"] != `a","x":"1` {
		t.Fatalf("%s %v %v", out, err, v)
	}
}

// TestChatMentionsInert: text a monitored service or a monitor title
// carries cannot ping everyone or disguise a link.
func TestChatMentionsInert(t *testing.T) {
	m := &Message{Kind: "PROBLEM", Monitor: "web", Title: "@everyone <!channel>", Detail: "220 <http://evil|ok> @here"}
	for _, kind := range []string{"discord", "slack"} {
		req, _, err := (&Sender{}).build(t.Context(), Channel{Name: "c", Kind: kind, Opts: map[string]string{"url": "https://example.invalid/hook"}}, m)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(req.Body)
		body := string(raw)
		var v map[string]any
		_ = json.Unmarshal([]byte(body), &v)
		switch kind {
		case "discord":
			am, _ := v["allowed_mentions"].(map[string]any)
			if p, ok := am["parse"].([]any); !ok || len(p) != 0 {
				t.Errorf("discord: mentions not disabled: %s", body)
			}
		case "slack":
			txt, _ := v["text"].(string)
			if strings.ContainsAny(txt, "<>") || !strings.Contains(txt, "&lt;!channel&gt;") {
				t.Errorf("slack: control sequences left: %s", body)
			}
		}
	}
}
