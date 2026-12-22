package notify

import (
	"strings"
	"testing"
)

// A check with no depth shows no empty brackets, in any locale's punctuation.
func TestCheckLineWithoutDepthHasNoEmptyBrackets(t *testing.T) {
	for _, lang := range []string{"en", "zh", "ja"} {
		_, body := Render(&Message{Kind: "PROBLEM", Monitor: "web-01", Title: "web-01", Type: "HTTP", Target: "https://www.example.com/", Status: "critical", Lang: lang})
		if strings.Contains(body, "()") || strings.Contains(body, "（）") || !strings.Contains(body, "https://www.example.com/") {
			t.Errorf("%s: %q", lang, body)
		}
	}
	_, body := Render(&Message{Kind: "PROBLEM", Monitor: "web-01", Type: "HTTP", Target: "https://www.example.com/", Depth: "L7", Lang: "en"})
	if !strings.Contains(body, "(L7)") {
		t.Errorf("a depth is still shown: %q", body)
	}
}

// ntfy shows the title from a header; the body names the monitor too, for
// clients and relays that keep only the body.
func TestNtfyBodyNamesTheMonitor(t *testing.T) {
	var got capturedReq
	srv := specServer(t, 200, `{"id":"x"}`, &got)
	defer srv.Close()
	a := specDeliver(t, srv, "ntfy", map[string]string{"topic": "t"}, Message{Kind: "PROBLEM", Monitor: "web-01", Title: "web-01", Type: "HTTP", Target: "https://www.example.com/", DeliveryID: "d"})
	if !a.OK || !strings.HasPrefix(string(got.rawBody), "web-01\n") {
		t.Fatalf("%+v body %q", a, got.rawBody)
	}
}
