package i18n

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every text is one that some page or message uses. A text left behind by
// a page that is gone is translated, checked and downloaded for nothing;
// 167 had gathered. A key counts as used when it, or the beginning it is
// put together from ("ui.unit." + u), stands in the sources.
func TestEveryTextIsUsed(t *testing.T) {
	word := regexp.MustCompile(`[A-Za-z0-9_]+(?:\.[A-Za-z0-9_-]+)+\.?|[a-z]+\.`)
	joined := regexp.MustCompile(`^(?:['"\x60]\s*[+),]|\$\{)`)
	used, starts := map[string]bool{}, []string{}
	files := 0
	for _, root := range []string{"../../web", "../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() && d.Name() == "vendor" {
				return errorOr(err, fs.SkipDir)
			}
			if ext := filepath.Ext(p); d.IsDir() || ext != ".js" && ext != ".go" && ext != ".html" || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			files++
			for _, line := range strings.Split(string(b), "\n") {
				for _, at := range word.FindAllStringIndex(line, -1) {
					w := line[at[0]:at[1]]
					used[strings.TrimSuffix(w, ".")] = true
					if strings.HasSuffix(w, "_") || strings.HasSuffix(w, "-") || strings.HasSuffix(w, ".") && joined.MatchString(line[at[1]:]) {
						starts = append(starts, w)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 100 {
		t.Fatalf("only %d source files read", files)
	}
	plural := regexp.MustCompile(`_(zero|one|two|few|many)$`)
	for key := range catalogs["en"] {
		base := plural.ReplaceAllString(key, "")
		// tip(key) shows key_hint when there is one.
		if key == "lang.name" || used[key] || used[base] || used[strings.TrimSuffix(base, "_hint")] ||
			slices.ContainsFunc(starts, func(s string) bool { return strings.HasPrefix(key, s) }) {
			continue
		}
		t.Errorf("%s: no page or message uses this text; delete it from the 16 catalogs", key)
	}
}

func errorOr(err, other error) error {
	if err != nil {
		return err
	}
	return other
}
