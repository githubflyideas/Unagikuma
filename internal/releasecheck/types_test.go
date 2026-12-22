package releasecheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The README's count of monitor types is the spec's list. 3.7.0 added
// MINECRAFT, SFTP, STEAM and TAILSCALE to the spec and left every README
// at 31.
func TestReadmeCountsTheMonitorTypes(t *testing.T) {
	root := repoRoot(t)
	spec, err := os.ReadFile(filepath.Join(root, "docs", "spec", "monitors-conf.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, l := range strings.Split(string(spec), "\n") {
		if strings.HasPrefix(l, "| `HTTP`") {
			want = len(regexp.MustCompile("`[A-Z0-9]+`").FindAllString(strings.Split(l, "|")[1], -1))
		}
	}
	if want == 0 {
		t.Fatal("no monitor type row in docs/spec/monitors-conf.md")
	}
	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`\*\*(\d+) monitor types\.\*\*`).FindSubmatch(readme)
	if m == nil {
		t.Fatal("README.md does not say how many monitor types there are")
	}
	if got, _ := strconv.Atoi(string(m[1])); got != want {
		t.Errorf("README.md says %d monitor types, the spec lists %d (update every README)", got, want)
	}
}
