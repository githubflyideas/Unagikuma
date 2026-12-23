package web

import (
	"io/fs"
	"strings"
	"testing"
)

// Problems, events and the overview's Needs attention list keep their
// dense layout: a problem's age, notifications and report on one line,
// tight event rows, and an overview list that scrolls inside its card
// inside its card.
func TestListsStayDense(t *testing.T) {
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, err := fs.ReadFile(ui, name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	css := read("app.css")
	prob := read("js/views/problems.js")
	i := strings.Index(prob, `class="nowrap small muted hide-sm inc-meta"`)
	if i < 0 {
		t.Fatal("the problem table lost its meta column")
	}
	if cell := prob[i : i+strings.Index(prob[i:], "</td>")]; strings.Contains(cell, "<div") {
		t.Errorf("the problem meta is stacked on several lines again: %s", cell)
	}
	if !strings.Contains(read("js/views/events.js"), `class="tbl ev-rows"`) || !strings.Contains(css, ".page.list .tbl.ev-rows tbody td { padding-block: var(--sp-1); }") {
		t.Error("event rows lost their compact padding")
	}
	if d := block(t, css, ".ov-o2 > .bd {"); !strings.Contains(d, "overflow: auto") || !strings.Contains(d, "100vh") {
		t.Errorf("the overview's Needs attention list does not scroll inside the window: %s", d)
	}
	ov := read("js/views/overview.js")
	if a, b := strings.Index(ov, `class="ov-path"`), strings.Index(ov, `class="ov-o2"`); a < 0 || b < 0 || a > b {
		t.Error("the path map should come before Needs attention")
	}
}

// On a list page only the scrolling list shrinks: a card above it (the
// setup problems on Problems) keeps its height instead of being cut to a
// thin bar with half a button.
func TestListPageCardsAboveTheListKeepTheirHeight(t *testing.T) {
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(ui, "app.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), ".page.list > :not(.card.scroll), .page.list .col:has(.card.scroll) > :not(.card.scroll) { flex-shrink: 0; }") {
		t.Error("cards above a scrolling list may shrink and be clipped")
	}
}

// The Config page has no Host list tab, and its old address opens Import.
func TestConfigHasNoHostListTab(t *testing.T) {
	cfg := readUI(t, "js/views/config.js")
	if strings.Contains(cfg, "#/config/hosts") || strings.Contains(cfg, "HostListTab") {
		t.Error("the Config page still has a Host list tab")
	}
	if !strings.Contains(readUI(t, "js/app.js"), "p[1] === 'hosts' ? 'import'") {
		t.Error("the old #/config/hosts address no longer opens Import")
	}
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(ui, "js/views/hostlist.js"); err == nil {
		t.Error("js/views/hostlist.js is back")
	}
}

// A monitor row is two lines by default: name, type, group and target on
// the first, the site chips alone on the second. The chips are told apart
// by kind (site, type, group), not one neutral tag for everything.
func TestMonitorRowSiteChipsOnTheirOwnLine(t *testing.T) {
	mon := readUI(t, "js/views/monitors.js")
	line := strings.Index(mon, `class="row nowrap mon-line"`)
	sites := strings.Index(mon, `class="mon-sites"`)
	if line < 0 || sites < 0 || sites < line {
		t.Fatal("the site chips are not on a line below the name line")
	}
	if cell := mon[line:sites]; strings.Contains(cell, "ObservationMarks") {
		t.Error("the site chips are back on the name line")
	}
	for _, want := range []string{`class="tag type"`, `class="tag group"`} {
		if !strings.Contains(mon, want) {
			t.Errorf("monitors.js lacks %s", want)
		}
	}
	css := readUI(t, "app.css")
	if strings.Contains(css, ".page.list .mon-name .sub { display: inline") {
		t.Error("the monitor sub-line is inline again, wrapping only when squeezed")
	}
	for _, want := range []string{".tag.obs {", "--obs-bg: color-mix(in srgb, color-mix(in srgb, var(--text) 88%, #000) 90%, var(--panel))", ".tag.type {", "var(--accent2) 14%", ".tag.group { border-style: dashed; }"} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %s", want)
		}
	}
}

// Site chips are plain status, never a jump to a node's sign-in page,
// in the monitor list and in the monitor detail table alike.
func TestListSiteChipsAreNotLinks(t *testing.T) {
	obs := readUI(t, "js/observations.js")
	a := strings.Index(obs, "export function ObservationMarks")
	b := strings.Index(obs, "export function ObservationCell")
	if a < 0 || b < 0 || b < a {
		t.Fatal("ObservationMarks not found")
	}
	if seg := obs[a:b]; strings.Contains(seg, "siteName") || strings.Contains(seg, "<a ") || strings.Contains(seg, "↗") {
		t.Errorf("list site chips link out again: %s", seg)
	}
	for _, bad := range []string{"siteName", "<a ", "↗", "target=\"_blank\""} {
		if strings.Contains(obs, bad) {
			t.Errorf("observations.js still links a site out (%s)", bad)
		}
	}
}
