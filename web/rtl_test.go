package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// A style that draws something on one side (a shadow with a sideways
// offset, an edge bar, a corner rounded on one side, padding that differs
// left and right, a gradient that runs to the right) is mirrored for a
// right-to-left page: the layout follows the writing direction through
// logical properties, and these declarations have no logical form.
func TestStylesMirrorSideDecorationsInRTL(t *testing.T) {
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := fs.ReadDir(ui, "styles")
	if err != nil {
		t.Fatal(err)
	}
	comment := regexp.MustCompile(`(?s)/\*.*?\*/`)
	rule := regexp.MustCompile(`([^{}@]+)\{([^{}]*)\}`)
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		b, err := fs.ReadFile(ui, "styles/"+d.Name()+"/style.css")
		if err != nil {
			continue
		}
		css := comment.ReplaceAllString(string(b), "")
		for _, m := range rule.FindAllStringSubmatch(css, -1) {
			sel, body := strings.TrimSpace(m[1]), m[2]
			if strings.Contains(sel, `[dir="rtl"]`) || strings.Contains(sel, "%") || sel == "from" || sel == "to" {
				continue // the mirror itself, or a step of an animation
			}
			why := sideDeclaration(body)
			if why == "" {
				continue
			}
			for _, one := range strings.Split(sel, ",") {
				one = strings.TrimSpace(one)
				rest := ""
				switch {
				case strings.HasPrefix(one, `:root[data-style="`+d.Name()+`"]`):
					rest = strings.TrimPrefix(one, `:root[data-style="`+d.Name()+`"]`)
				case strings.HasPrefix(one, `[data-style="`+d.Name()+`"]`):
					rest = strings.TrimPrefix(one, `[data-style="`+d.Name()+`"]`)
				default:
					t.Errorf("%s: %q is not under its style", d.Name(), one)
					continue
				}
				mirror := `:root[dir="rtl"][data-style="` + d.Name() + `"]` + rest
				if !strings.Contains(css, mirror+" {") && !strings.Contains(css, mirror+",") {
					t.Errorf("%s: %q has %s and no right-to-left rule %q", d.Name(), one, why, mirror)
				}
			}
		}
	}
}

var (
	splitTop  = regexp.MustCompile(`\s+`)
	lengthTok = regexp.MustCompile(`^-?[0-9.]+(px|em|rem|%)?$`)
)

// sideDeclaration names what in a declaration block falls to one side.
func sideDeclaration(body string) string {
	for _, decl := range strings.Split(body, ";") {
		k, v, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "box-shadow":
			for _, sh := range topLevel(v, ',') {
				toks := splitTop.Split(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(sh), "inset ")), -1)
				if len(toks) > 1 && lengthTok.MatchString(toks[0]) && !isZero(toks[0]) {
					return "a shadow offset sideways"
				}
			}
		case "padding", "border-width", "margin":
			toks := topLevel(v, ' ')
			if len(toks) == 4 && toks[1] != toks[3] {
				return k + " that differs left and right"
			}
		case "border-radius":
			toks := topLevel(v, ' ')
			if len(toks) == 4 && (toks[0] != toks[1] || toks[3] != toks[2]) {
				return k + " that differs left and right"
			}
		case "background-image", "background":
			if strings.Contains(v, "to right") || strings.Contains(v, "to left") {
				return "a gradient to one side"
			}
		}
	}
	return ""
}

func isZero(s string) bool { return strings.Trim(s, "0.pxemr%") == "" }

// topLevel splits at sep outside parentheses.
func topLevel(s string, sep rune) []string {
	var out []string
	depth, start := 0, 0
	for i, c := range s {
		switch {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == sep && depth == 0:
			if p := strings.TrimSpace(s[start:i]); p != "" {
				out = append(out, p)
			}
			start = i + 1
		}
	}
	if p := strings.TrimSpace(s[start:]); p != "" {
		out = append(out, p)
	}
	return out
}
