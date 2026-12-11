package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// One spacing scale. app.css defines --sp-* once (4px steps on an 8px
// grid); a padding, margin or gap in a rule, in a style pack or in a
// script's inline style is a scale step, 0, auto, or a multiple of 8px
// beyond the scale. 7px or 10px is a value nobody decided on, so it fails.
var (
	spaceDecl = regexp.MustCompile(`(?:^|[;{\s])((?:padding|margin|gap|row-gap|column-gap)(?:-(?:top|right|bottom|left|inline|block)(?:-(?:start|end))?)?)\s*:\s*([^;}{]*)`)
	spacePx   = regexp.MustCompile(`(-?\d*\.?\d+)px`)
	spaceJS   = regexp.MustCompile(`\b((?:margin|padding|gap|rowGap|columnGap)[A-Za-z]*):\s*'([^']*)'`)
)

func offScale(val string) []string {
	if strings.ContainsAny(val, "%") || regexp.MustCompile(`calc|clamp|min\(|max\(|vh|vw|\dem\b|\drem\b`).MatchString(val) {
		return nil
	}
	var bad []string
	for _, m := range spacePx.FindAllStringSubmatch(val, -1) {
		n := strings.TrimPrefix(m[1], "-")
		switch n {
		case "0", "4", "8", "12", "16", "24", "32", "40", "48":
			continue
		}
		// beyond the scale, a multiple of 8
		var v int
		for _, c := range n {
			if c < '0' || c > '9' {
				v = -1
				break
			}
			v = v*10 + int(c-'0')
		}
		if v > 48 && v%8 == 0 {
			continue
		}
		bad = append(bad, m[0])
	}
	return bad
}

func TestSpacingIsOnTheScale(t *testing.T) {
	css := cssWithoutComments(readUI(t, "app.css"))
	for k, v := range map[string]string{"--sp-1": "4px", "--sp-2": "8px", "--sp-3": "12px", "--sp-4": "16px",
		"--sp-6": "24px", "--sp-8": "32px", "--sp-10": "40px", "--sp-12": "48px"} {
		if !regexp.MustCompile(regexp.QuoteMeta(k) + `:\s*` + regexp.QuoteMeta(v) + `;`).MatchString(css) {
			t.Errorf("app.css must define %s: %s", k, v)
		}
	}
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	files := []string{"app.css"}
	_ = fs.WalkDir(ui, "styles", func(p string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".css") {
			files = append(files, p)
		}
		return nil
	})
	for _, f := range files {
		for _, m := range spaceDecl.FindAllStringSubmatch(cssWithoutComments(readUI(t, f)), -1) {
			if bad := offScale(m[2]); len(bad) > 0 {
				t.Errorf("%s: %s: %s has %v, off the spacing scale", f, m[1], strings.TrimSpace(m[2]), bad)
			}
		}
	}
	_ = fs.WalkDir(ui, "js", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(p, ".js") {
			return nil
		}
		for _, m := range spaceJS.FindAllStringSubmatch(readUI(t, p), -1) {
			if bad := offScale(m[2]); len(bad) > 0 {
				t.Errorf("%s: %s: '%s' has %v, off the spacing scale", p, m[1], m[2], bad)
			}
		}
		return nil
	})
}
