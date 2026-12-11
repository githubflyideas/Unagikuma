package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// One type hierarchy. app.css defines the scale once, as custom properties
// at the top, keyed to layout roles; everywhere else a size is
// var(--fs-<role>) (or the wall screen's own ratio of its base). A raw size
// in a rule, in a style pack or in a script is a new size nobody decided
// on, so it fails here.
var rawSize = regexp.MustCompile(`(^|[^-\w])\d*\.?\d+(px|rem|em|pt|vh|vw)\b`)

// cssWithoutComments drops comments (the table that documents the scale
// lives in one).
func cssWithoutComments(s string) string {
	return regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(s, "")
}

func TestTypeScaleIsDefinedOnce(t *testing.T) {
	css := cssWithoutComments(readUI(t, "app.css"))
	want := map[string]string{"--fs-micro": "11px", "--fs-caption": "12px", "--fs-meta": "13px", "--fs-body": "14px",
		"--fs-title": "18px", "--fs-kpi": "24px", "--fs-display": "36px"}
	for k, v := range want {
		if !regexp.MustCompile(regexp.QuoteMeta(k) + `:\s*` + regexp.QuoteMeta(v) + `;`).MatchString(css) {
			t.Errorf("app.css must define %s: %s", k, v)
		}
	}
	for _, k := range []string{"--fs-section", "--fs-menu", "--fs-group", "--fs-tab", "--fs-th", "--fs-code",
		"--fw-title", "--fw-section", "--fw-menu", "--fw-tab", "--fw-th", "--fw-body", "--fw-meta", "--fw-caption", "--fw-kpi",
		"--lh-title", "--lh-menu", "--lh-body", "--lh-meta", "--lh-caption", "--lh-code", "--w-base", "--w-cap", "--w-xl"} {
		if !strings.Contains(css, k+":") {
			t.Errorf("app.css lost the role variable %s", k)
		}
	}
	for _, l := range []string{":lang(zh)", ":lang(ar)", ":lang(hi)"} {
		if !strings.Contains(css, l) {
			t.Errorf("no taller line height for %s", l)
		}
	}
}

func TestNoRawFontSizes(t *testing.T) {
	decl := regexp.MustCompile(`(?:^|[;{\s])(font-size|font)\s*:\s*([^;}]*)`)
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
		for _, m := range decl.FindAllStringSubmatch(cssWithoutComments(readUI(t, f)), -1) {
			v := strings.TrimSpace(m[2])
			if v == "inherit" || strings.HasPrefix(v, "inherit ") || v == "100%" || strings.Contains(v, "var(--w-") && !strings.Contains(v, "px") {
				continue
			}
			if rawSize.MatchString(v) || !strings.Contains(v, "var(--fs-") && !strings.Contains(v, "var(--hex-fs") {
				t.Errorf("%s: %s: %s is not a role size (use var(--fs-<role>))", f, m[1], v)
			}
		}
	}
	for _, f := range []string{"index.html", "status.html", "summary.html", "wall.html"} {
		if regexp.MustCompile(`(?i)font(-size)?\s*:`).MatchString(readUI(t, f)) {
			t.Errorf("%s sets a font inline", f)
		}
	}
	_ = fs.WalkDir(ui, "js", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return nil
		}
		src := readUI(t, p)
		if strings.Contains(src, "fontSize") || regexp.MustCompile(`font(-size)?\s*:\s*[\d.]+(px|em|rem)`).MatchString(src) ||
			regexp.MustCompile(`style="[^"]*font`).MatchString(src) {
			t.Errorf("%s sets a font size inline: use a class that names a role", p)
		}
		return nil
	})
}
