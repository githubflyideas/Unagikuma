package notify

import (
	"strings"
	"testing"
)

// TestCheckLineKeepsBracketsInTarget: with no depth only the depth brackets
// go; a "()" that is part of the address stays.
func TestCheckLineKeepsBracketsInTarget(t *testing.T) {
	for _, lang := range []string{"en", "zh-CN", "ja"} {
		m := &Message{Lang: lang, Kind: "ALERT", Monitor: "api", Type: "HTTP", Target: "https://example.com/f()"}
		_, body := Render(m)
		if !strings.Contains(body, "https://example.com/f()") {
			t.Errorf("%s: target brackets lost:\n%s", lang, body)
		}
		if strings.Contains(body, "f() ()") || strings.Contains(body, "（）") {
			t.Errorf("%s: empty depth brackets left:\n%s", lang, body)
		}
	}
}
