package probe

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// The manual names every option of every monitor type, and those every
// monitor takes, as `option=` or in an example.
func TestManualNamesEveryOption(t *testing.T) {
	b, err := os.ReadFile("../../docs/manual.md")
	if err != nil {
		t.Fatal(err)
	}
	missing := map[string][]string{}
	n := 0
	for _, typ := range config.MonitorTypes() {
		for _, o := range OptionsFor(typ) {
			n++
			if !regexp.MustCompile(`(^|[^A-Za-z0-9.-])` + regexp.QuoteMeta(o) + `(=|\x60)`).Match(b) {
				missing[o] = append(missing[o], typ)
			}
		}
	}
	for _, o := range config.CommonOptions() {
		n++
		if !regexp.MustCompile(`(^|[^A-Za-z0-9.-])` + regexp.QuoteMeta(o) + `(=|\x60)`).Match(b) {
			missing[o] = append(missing[o], "every type")
		}
	}
	if n < 200 {
		t.Fatalf("only %d options looked at", n)
	}
	for o, types := range missing {
		slices.Sort(types)
		t.Errorf("docs/manual.md does not mention %s= (%s)", o, strings.Join(types, ", "))
	}
}
