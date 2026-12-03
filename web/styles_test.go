package web

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/i18n"
)

// Every theme pack (a folder styles/<id>/) has a valid theme.json and its
// style.css, scopes every rule to itself, and is named in every language
// the console has (or at least in English).
func TestStyles(t *testing.T) {
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := fs.ReadDir(ui, "styles")
	if err != nil {
		t.Fatal(err)
	}
	packs := 0
	for _, d := range dirs {
		// styles/fonts holds the console's shared fonts, not a theme.
		if !d.IsDir() || d.Name() == "fonts" {
			continue
		}
		id := d.Name()
		packs++
		b, err := fs.ReadFile(ui, "styles/"+id+"/theme.json")
		if err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		var m struct {
			ID         string            `json:"id"`
			Registered bool              `json:"registered"`
			Chrome     string            `json:"chrome"`
			Names      map[string]string `json:"names"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Errorf("%s: theme.json: %v", id, err)
			continue
		}
		if m.ID != id {
			t.Errorf("%s: theme.json names the id %q", id, m.ID)
		}
		if c := m.Chrome; c != "" && c != "side" && c != "top" {
			t.Errorf("%s: chrome %q is not side or top", id, c)
		}
		if m.Names["en"] == "" {
			t.Errorf("%s: no English name", id)
		}
		// Every language the console has names the style in its own words:
		// a style picker that falls back to English reads as unfinished.
		for _, lang := range i18n.Langs() {
			if n := m.Names[lang.Code]; n == "" {
				t.Errorf("%s: no %s name", id, lang.Code)
			} else if lang.Code != "en" && n == m.Names["en"] {
				t.Errorf("%s: the %s name is the English one, %q", id, lang.Code, n)
			}
		}
		for code := range m.Names {
			known := false
			for _, lang := range i18n.Langs() {
				known = known || lang.Code == code
			}
			if !known {
				t.Errorf("%s: a name for the unknown language %q", id, code)
			}
		}
		css, err := fs.ReadFile(ui, "styles/"+id+"/style.css")
		if err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		scope := `[data-style="` + id + `"]`
		for _, line := range strings.Split(string(css), "\n") {
			l := strings.TrimSpace(line)
			// A rule starts a line with a selector; it must name the style.
			if strings.HasSuffix(l, "{") && !strings.HasPrefix(l, "@") && !strings.Contains(l, scope) {
				t.Errorf("%s: rule not scoped to the style: %s", id, l)
			}
		}
	}
	if packs == 0 {
		t.Error("no theme packs")
	}
}
