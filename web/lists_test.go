package web

import (
	"io/fs"
	"strings"
	"testing"
)

// Problems, events and the overview's Needs attention list keep their
// dense layout: a problem's age, notifications and report on one line,
// tight event rows, and an overview list that scrolls inside its card
// above the path map.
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
	if !strings.Contains(read("js/views/events.js"), `class="tbl ev-rows"`) || !strings.Contains(css, ".page.list .tbl.ev-rows tbody td { padding-block: 3px; }") {
		t.Error("event rows lost their compact padding")
	}
	if d := block(t, css, ".ov-o2 > .bd {"); !strings.Contains(d, "overflow: auto") || !strings.Contains(d, "100vh") {
		t.Errorf("the overview's Needs attention list does not scroll inside the window: %s", d)
	}
	ov := read("js/views/overview.js")
	if a, b := strings.Index(ov, `class="ov-o2"`), strings.Index(ov, `class="ov-path"`); a < 0 || b < 0 || a > b {
		t.Error("Needs attention should come before the path map")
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
