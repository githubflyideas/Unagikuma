package server

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/i18n"
)

// "monitor not found" is one sentence to whoever reads it: the thing that
// was not found is named in the same language as the rest.
func TestNotFoundNamesAreTranslated(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	nouns := map[string]bool{}
	use := regexp.MustCompile(`\bnotFound\("([^"]+)"\)`)
	for _, f := range files {
		if regexp.MustCompile(`_test\.go$`).MatchString(f) {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range use.FindAllStringSubmatch(string(b), -1) {
			nouns[m[1]] = true
		}
	}
	if len(nouns) < 20 {
		t.Fatalf("only %d names found", len(nouns))
	}
	for _, l := range i18n.Langs() {
		if l.Code == "en" {
			continue
		}
		for n := range nouns {
			if _, ok := i18n.APIMessage(l.Code, n); !ok {
				t.Errorf("%s: %q is not translated", l.Code, n)
			}
		}
	}
	got := notFound("monitor").(*APIError).localized("zh").Message
	if got != "找不到监控项" {
		t.Errorf("zh: %q", got)
	}
}
