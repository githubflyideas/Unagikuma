package web

import (
	"io/fs"
	"strings"
	"testing"
)

func readUI(t *testing.T, name string) string {
	t.Helper()
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(ui, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Getting started on the overview is a short checklist: one line per step
// left (the whole hint is the tooltip), not a row of tall boxes.
func TestOnboardingIsACompactChecklist(t *testing.T) {
	ov := readUI(t, "js/views/overview.js")
	if !strings.Contains(ov, `class="ob-card"`) || !strings.Contains(ov, `<p class="muted small" title=${hint}>`) {
		t.Error("the onboarding card lost its compact form or the hint tooltip")
	}
	css := readUI(t, "app.css")
	if d := block(t, css, ".ob-card .ob-b > p {"); !strings.Contains(d, "white-space: nowrap") || !strings.Contains(d, "text-overflow: ellipsis") {
		t.Errorf("an onboarding hint wraps instead of being cut: %s", d)
	}
}
