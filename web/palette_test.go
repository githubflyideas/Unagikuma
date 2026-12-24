package web

import (
	"io/fs"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// block returns the declarations of the first rule whose selector starts
// with sel.
func block(t *testing.T, css, sel string) string {
	t.Helper()
	i := strings.Index(css, sel)
	if i < 0 {
		t.Fatalf("no rule %q in app.css", sel)
	}
	open := strings.Index(css[i:], "{")
	end := strings.Index(css[i+open:], "}")
	return css[i+open+1 : i+open+end]
}

func token(t *testing.T, decls, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?:^|[;\s])` + regexp.QuoteMeta(name) + `:\s*(#[0-9a-fA-F]{6})`).FindStringSubmatch(decls)
	if m == nil {
		t.Fatalf("%s is not a #rrggbb colour", name)
	}
	return m[1]
}

func luminance(hex string) float64 {
	var c [3]float64
	for i := range c {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		s := float64(v) / 255
		if s <= 0.03928 {
			c[i] = s / 12.92
		} else {
			c[i] = math.Pow((s+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// The default palette is Matcha (swapped with the old brand green on
// 2026-12-16; the Matcha theme now carries #127544 and #2fbf82). The accent reads on white
// and carries white text, text and status colours pass WCAG AA on every
// surface of the mode, an OK status is drawn as a dot rather than a filled
// pill, and a healthy slot of the 24-hour strip is a light green one. The dark palette keeps the
// same meanings legible on its own panels.
func TestDefaultPaletteIsQuietAndReadable(t *testing.T) {
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(ui, "app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	light := block(t, css, `:root, :root[data-theme="paper"]`)
	accent := token(t, light, "--accent")
	if r := contrast(accent, "#ffffff"); r < 4.5 {
		t.Errorf("accent %s on white is %.2f:1, want AA (4.5:1)", accent, r)
	}
	if accent != "#596b2f" {
		t.Errorf("the default light accent is %s, want the Matcha #596b2f", accent)
	}
	for _, n := range []string{"--text", "--muted", "--faint", "--link", "--ok", "--degraded", "--critical", "--pending"} {
		for _, s := range []string{"--bg", "--panel", "--panel-2", "--side"} {
			if r := contrast(token(t, light, n), token(t, light, s)); r < 4.5 {
				t.Errorf("light %s on %s is %.2f:1, want 4.5:1", n, s, r)
			}
		}
	}
	dark := block(t, css, `:root[data-theme="ink"]`)
	if a := token(t, dark, "--accent"); a != "#c4d68b" {
		t.Errorf("the default dark accent is %s, want the Matcha #c4d68b", a)
	}
	if r := contrast(token(t, dark, "--accent-text"), token(t, dark, "--accent")); r < 4.5 {
		t.Errorf("dark accent text on the accent is %.2f:1, want 4.5:1", r)
	}
	for _, n := range []string{"--text", "--muted", "--faint", "--link", "--ok", "--degraded", "--critical", "--accent"} {
		for _, s := range []string{"--bg", "--panel", "--panel-2", "--side"} {
			if r := contrast(token(t, dark, n), token(t, dark, s)); r < 4.5 {
				t.Errorf("dark %s on %s is %.2f:1, want 4.5:1", n, s, r)
			}
		}
	}
	// The system-dark copy of the stock palette is the same one.
	if sys := block(t, css, `:root:not([data-theme])`); token(t, sys, "--accent") != "#c4d68b" || token(t, sys, "--bg") != token(t, dark, "--bg") {
		t.Error("the follow-the-device dark palette differs from the dark one")
	}
	// An OK state is a green dot and a word, never a filled block; only
	// trouble is filled.
	if ok := block(t, css, "\n.pill.ok {"); !strings.Contains(ok, "background: transparent") {
		t.Errorf("an OK status is a filled pill: %s", ok)
	}
	if dot := block(t, css, "\n.pill.ok::before {"); !strings.Contains(dot, "var(--ok-mark)") {
		t.Errorf("an OK status lost its dot: %s", dot)
	}
	// In the 24-hour strip "it was well" and "nobody looked" must not look
	// alike: one is a tint of the green mark, the other the empty colour.
	if slot := block(t, css, "\n.beats i.ok {"); !strings.Contains(slot, "var(--ok-mark)") {
		t.Errorf("healthy slots are not green, so they read as no data: %s", slot)
	}
	// Every palette brings its marks, and the three states of a strip stay
	// apart from its panel and from each other.
	for name, pal := range map[string]string{"light": light, "dark": dark} {
		panel := token(t, pal, "--panel")
		if r := contrast(token(t, pal, "--critical-mark"), panel); r < 3 {
			t.Errorf("%s: the critical mark on the panel is %.2f:1, want 3:1", name, r)
		}
		for _, n := range []string{"--ok-mark", "--degraded-mark", "--maint-mark", "--unknown-mark"} {
			if r := contrast(token(t, pal, n), panel); r < 2 {
				t.Errorf("%s: %s on the panel is %.2f:1, want 2:1", name, n, r)
			}
		}
	}
}
