package web

import (
	"io/fs"
	"regexp"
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

// The menu icons are one SVG set (same grid, stroke and caps), not a mix
// of text symbols of different weights.
func TestMenuIconsAreOneSet(t *testing.T) {
	app := readUI(t, "js/app.js")
	i := strings.Index(app, "const NAV = [")
	if i < 0 {
		t.Fatal("no NAV")
	}
	nav := app[i : i+strings.Index(app[i:], "];")]
	ids := regexp.MustCompile(`\['/[a-z]*', 'ui\.nav\.\w+', '(\w+)'\]`).FindAllStringSubmatch(nav, -1)
	if len(ids) < 10 {
		t.Fatalf("NAV entries do not name icons: %s", nav)
	}
	for _, m := range ids {
		if !strings.Contains(app, "  "+m[1]+": () => html`<") {
			t.Errorf("menu icon %q is not drawn", m[1])
		}
	}
	if !strings.Contains(app, `viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"`) {
		t.Error("menu icons lost their common stroke")
	}
}
