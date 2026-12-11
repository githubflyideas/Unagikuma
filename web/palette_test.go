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

// The default palette is quiet when healthy and loud when broken: one ink
// blue accent that reads on white and carries white text, text and status
// colours that pass WCAG AA, an OK status drawn as a dot rather than a
// filled pill, and grey for healthy sparkline slots. The dark palette
// keeps the same meanings legible on its own panels.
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
	panel := token(t, light, "--panel")
	accent := token(t, light, "--accent")
	if r := contrast(accent, "#ffffff"); r < 4.5 {
		t.Errorf("accent %s on white is %.2f:1, want AA (4.5:1)", accent, r)
	}
	if l := luminance(accent); l > luminance("#2b4c7e")+0.01 || l < luminance("#1f3a5f")-0.01 {
		t.Errorf("accent %s is not an ink blue between #1f3a5f and #2b4c7e", accent)
	}
	for _, n := range []string{"--text", "--muted", "--faint", "--link", "--ok", "--degraded", "--critical", "--pending"} {
		if r := contrast(token(t, light, n), panel); r < 4.5 {
			t.Errorf("light %s on the panel is %.2f:1, want 4.5:1", n, r)
		}
	}
	dark := block(t, css, `:root[data-theme="ink"]`)
	for _, n := range []string{"--text", "--muted", "--faint", "--link", "--ok", "--critical"} {
		if r := contrast(token(t, dark, n), token(t, dark, "--panel")); r < 4.5 {
			t.Errorf("dark %s on the panel is %.2f:1, want 4.5:1", n, r)
		}
	}
	if !strings.Contains(css, ".pill.ok { background: transparent;") || !strings.Contains(css, ".pill.ok::before") {
		t.Error("an OK status should be a dot with an outline, not a filled pill")
	}
	if !regexp.MustCompile(`\.beats i\.ok \{ background: color-mix\(in srgb, var\(--faint\)`).MatchString(css) {
		t.Error("healthy sparkline slots should be grey")
	}
}
