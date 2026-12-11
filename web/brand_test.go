package web

import (
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// In the classic layout the logo has a line of its own above the name and
// is noticeably larger than the name, all centred; the collapsed sidebar
// shrinks it.
func TestClassicLogoStandsAboveTheName(t *testing.T) {
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(ui, "app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	if d := block(t, css, `[data-style="classic"] .side .brand {`); !strings.Contains(d, "flex-direction: column") || !strings.Contains(d, "align-items: center") || !strings.Contains(d, "text-align: center") {
		t.Errorf("classic brand is not stacked and centred: %s", d)
	}
	if d := block(t, css, `[data-style="classic"] .side .brand .edition {`); !strings.Contains(d, "justify-content: center") {
		t.Errorf("the edition line is not centred under the name: %s", d)
	}
	d := block(t, css, `[data-style="classic"] .side .brand img {`)
	m := regexp.MustCompile(`height: (\d+)px`).FindStringSubmatch(d)
	if m == nil {
		t.Fatalf("classic logo has no height: %s", d)
	}
	if h, _ := strconv.Atoi(m[1]); h < 56 || !strings.Contains(d, "max-width: 100%") {
		t.Errorf("classic logo is %spx and may overflow (%s); want ≥56px within the sidebar", m[1], d)
	}
	if !strings.Contains(css, `[data-style="classic"] .shell.mini .side .brand img { height: 36px; }`) {
		t.Error("the collapsed sidebar does not shrink the logo")
	}
}
