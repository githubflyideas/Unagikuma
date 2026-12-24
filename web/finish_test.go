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

// One filled primary per view: the per-row Acknowledge buttons of a list
// are secondary, and every control shows hover, focus and disabled.
func TestControlsHaveOneHierarchyAndEveryState(t *testing.T) {
	if strings.Contains(readUI(t, "js/views/problems.js"), `class="btn sm primary" onClick=${() => setAcking(inc)}`) {
		t.Error("each row's Acknowledge is a primary button again")
	}
	css := readUI(t, "app.css")
	for _, want := range []string{
		".btn:hover {", ".btn:active {", ".btn.primary:hover {", ".btn.danger:hover {", ".btn.ghost:hover {",
		".btn:disabled, .btn[aria-disabled=\"true\"]", ".btn:focus-visible, .chip:focus-visible",
		":where(a, button, summary, [tabindex]):focus-visible", ":is(input, select, textarea):disabled",
		".card .tbl tbody tr:hover > td", "font-variant-numeric: tabular-nums", ".empty:has(> b)::before",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lost %q", want)
		}
	}
}

// The Nodes card counts the rows it lists, this machine included, as the
// top bar does ("5/5 online"): a header of "4 of 4" over five rows, one of
// them "this machine", reads as a node missing.
func TestNodesCardCountsEveryRowItShows(t *testing.T) {
	s := readUI(t, "js/views/overview.js")
	i := strings.Index(s, "function NodesCard")
	if i < 0 {
		t.Fatal("no NodesCard")
	}
	card := s[i:]
	if j := strings.Index(card, "\n}\n"); j > 0 {
		card = card[:j]
	}
	if strings.Contains(card, "const remote") || strings.Contains(card, "nodes.filter(n => !n.self)") {
		t.Error("the Nodes card leaves this machine out of the count it shows above its own row")
	}
	if !strings.Contains(card, "n: nodes.length") {
		t.Error("the Nodes card does not count every row it lists")
	}
}

// The overview says one conclusion, on top of the fault path map: what is
// wrong and where it is come before every other card, and once.
func TestOverviewPathMapIsFirst(t *testing.T) {
	s := readUI(t, "js/views/overview.js")
	i := strings.Index(s, "export function Overview()")
	if i < 0 {
		t.Fatal("no Overview")
	}
	body := s[i:]
	sit, path, rest := strings.Index(body, "<${Situation}"), strings.Index(body, "<${FaultPath}"), strings.Index(body, `class="ov-o1"`)
	if sit < 0 || path < sit || rest < path {
		t.Error("the conclusion and the fault path map do not come first on the overview")
	}
	for _, x := range []string{"<${Situation}", "<${FaultPath}"} {
		if strings.Count(body, x) != 1 {
			t.Errorf("%s is on the overview %d times", x, strings.Count(body, x))
		}
	}
	if strings.Contains(body, "<${Headline}") || strings.Contains(body, "<${Story}") {
		t.Error("the overview has a second conclusion again")
	}
}
