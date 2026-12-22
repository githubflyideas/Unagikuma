package releasecheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var mdLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// A relative link in a published page must name a file of the repository.
// github.com resolves it against the page's own address, so
// "../../releases" from docs/manual.md led to /blob/releases, a 404 (3.7.0).
func TestRelativeLinksResolve(t *testing.T) {
	root := repoRoot(t)
	var files []string
	for _, g := range []string{"*.md", filepath.Join("docs", "*.md"), filepath.Join("docs", "spec", "*.md")} {
		m, _ := filepath.Glob(filepath.Join(root, g))
		files = append(files, m...)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range mdLink.FindAllStringSubmatch(string(b), -1) {
			u, _, _ := strings.Cut(m[1], "#")
			if u == "" || strings.Contains(u, ":") {
				continue // an anchor on the page, or an absolute URL
			}
			p := filepath.Clean(filepath.Join(filepath.Dir(f), u))
			if rel, err := filepath.Rel(root, p); err != nil || strings.HasPrefix(rel, "..") {
				t.Errorf("%s: %s leaves the repository: write the full https:// address", filepath.Base(f), m[1])
				continue
			}
			if _, err := os.Stat(p); err != nil {
				t.Errorf("%s: %s names no file", filepath.Base(f), m[1])
			}
		}
	}
}
