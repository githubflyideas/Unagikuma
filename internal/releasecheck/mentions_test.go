package releasecheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	codeSpan = regexp.MustCompile("`[^`]*`")
	mention  = regexp.MustCompile(`(?:^|[^\w/.@` + "`" + `])@[A-Za-z0-9][\w-]*`)
)

// bareMentions lists the @names in markdown that GitHub would turn into a
// link to a user (or ping everyone): those outside code spans and fences.
func bareMentions(md string) []string {
	var out []string
	fence := false
	for i, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if fence {
			continue
		}
		for _, m := range mention.FindAllString(codeSpan.ReplaceAllString(l, ""), -1) {
			out = append(out, strings.TrimSpace(m)+" (line "+strconv.Itoa(i+1)+")")
		}
	}
	return out
}

func TestBareMentionsAreFound(t *testing.T) {
	got := bareMentions("a @everyone b\n`@here` ok\n```\n@name\n```\nmail me@example.com and https://x/@y\n- @name end")
	if len(got) != 2 {
		t.Fatalf("want the two bare ones, got %v", got)
	}
}

// A release note or manual that writes @name outside code makes GitHub
// link a stranger's account (or ping everyone) when it is published.
func TestNoBareMentionsInDocs(t *testing.T) {
	root := repoRoot(t)
	files := []string{filepath.Join(root, "CHANGELOG.md"), filepath.Join(root, "CLAUDE.md")}
	// docs/spec is published on github.com like the manual.
	for _, g := range []string{"README*.md", filepath.Join("docs", "*.md"), filepath.Join("docs", "spec", "*.md")} {
		m, _ := filepath.Glob(filepath.Join(root, g))
		files = append(files, m...)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range bareMentions(string(b)) {
			t.Errorf("%s: %s: put it in `code`", filepath.Base(f), m)
		}
	}
}
