package web

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Six scene themes are not plain colours: the page behind the cards and
// the menu carry a drawn pattern (a small SVG tile). A pattern is a data
// URI that holds only shapes (no script, link or nested URL), stays small,
// draws in at most two inks under one group opacity, and every text that
// sits on it still meets AA where the ink is drawn: each ink, laid over
// the surface at that opacity, is checked against the text colours.
func TestScenePatternsAreSafeAndReadable(t *testing.T) {
	scene := map[string]bool{"rock": true, "mecha": true, "volt": true, "solar": true, "voyage": true, "yoga": true}
	uri := regexp.MustCompile(`^url\("data:image/svg\+xml,([^"()\\]*)"\)$`)
	ink := regexp.MustCompile(`%23([0-9a-f]{6})`)
	op := regexp.MustCompile(`opacity='([0-9.]+)'`)
	bad := regexp.MustCompile(`(?i)script|href|url|foreignobject|on[a-z]+=|style|image|use|%3cimg`)
	found := 0
	for _, x := range loadThemes(t) {
		for mode, v := range map[string]map[string]string{"light": x.Light, "dark": x.Dark} {
			for _, k := range []struct {
				token, surface string
				texts          []string
			}{
				{"--pattern", "--bg", []string{"--text", "--muted", "--faint", "--link"}},
				{"--side-pattern", "--side", []string{"--side-text", "--side-muted"}},
			} {
				p, ok := v[k.token]
				if !scene[x.ID] {
					if ok {
						t.Errorf("%s %s: %s on a plain theme", x.ID, mode, k.token)
					}
					continue
				}
				if !ok {
					t.Errorf("%s %s: scene theme without %s", x.ID, mode, k.token)
					continue
				}
				found++
				m := uri.FindStringSubmatch(p)
				if m == nil || len(p) > 2400 {
					t.Errorf("%s %s %s: not a small svg data URI (%d bytes)", x.ID, mode, k.token, len(p))
					continue
				}
				body := m[1]
				if !strings.HasPrefix(body, "%3csvg ") || bad.MatchString(strings.ReplaceAll(body, "%3csvg", "")) {
					t.Errorf("%s %s %s: holds more than shapes", x.ID, mode, k.token)
				}
				ops := op.FindAllStringSubmatch(body, -1)
				if len(ops) != 1 {
					t.Errorf("%s %s %s: want one group opacity, got %d", x.ID, mode, k.token, len(ops))
					continue
				}
				a, _ := strconv.ParseFloat(ops[0][1], 64)
				inks := map[string]bool{}
				for _, c := range ink.FindAllStringSubmatch(body, -1) {
					inks["#"+c[1]] = true
				}
				if a <= 0 || a > 0.3 || len(inks) == 0 || len(inks) > 2 {
					t.Errorf("%s %s %s: opacity %.2f, %d inks", x.ID, mode, k.token, a, len(inks))
				}
				for c := range inks {
					drawn := blend(c, v[k.surface], a)
					for _, f := range k.texts {
						if r := contrast(v[f], drawn); r < 4.5 {
							t.Errorf("%s %s: %s over %s ink %s is %.2f:1", x.ID, mode, f, k.token, c, r)
						}
					}
				}
			}
		}
	}
	if found != 6*2*2 {
		t.Errorf("want 24 patterns (6 themes, 2 modes, page and menu), got %d", found)
	}
}

// blend lays colour c over b at opacity a.
func blend(c, b string, a float64) string {
	ch := func(s string, i int) float64 { v, _ := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8); return float64(v) }
	out := "#"
	for i := 0; i < 3; i++ {
		out += fmt.Sprintf("%02x", int(ch(c, i)*a+ch(b, i)*(1-a)+0.5))
	}
	return out
}
