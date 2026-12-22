package web

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/i18n"
)

type theme struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Free  bool              `json:"free"`
	Light map[string]string `json:"light"`
	Dark  map[string]string `json:"dark"`
}

func loadThemes(t *testing.T) []theme {
	t.Helper()
	m := regexp.MustCompile(`(?s)export const THEMES = (\[.*\]);`).FindStringSubmatch(readUI(t, "js/themes.js"))
	if m == nil {
		t.Fatal("themes.js has no THEMES table")
	}
	var th []theme
	if err := json.Unmarshal([]byte(m[1]), &th); err != nil {
		t.Fatal(err)
	}
	return th
}

// Nineteen colour themes (three free, sixteen registered), each with a
// light and a dark variant that carry
// every token, and every text and status colour meets WCAG AA (4.5:1) on
// the surfaces it sits on. Status colours are the base palette's (a theme
// may only deepen OK and paused in its light variant), so they mean the
// same in every theme.
func TestNineteenThemesHoldAA(t *testing.T) {
	th := loadThemes(t)
	if len(th) != 19 {
		t.Fatalf("%d themes, want 19", len(th))
	}
	free := 0
	for _, x := range th {
		if x.Free {
			free++
		}
	}
	if free != 3 {
		t.Fatalf("%d free themes, want 3", free)
	}
	css := readUI(t, "app.css")
	base := map[string]string{}
	for mode, sel := range map[string]string{"light": `:root, :root[data-theme="paper"]`, "dark": `:root[data-theme="ink"]`} {
		d := block(t, css, sel)
		for _, n := range []string{"--ok", "--degraded", "--critical", "--unknown", "--pending", "--maint"} {
			base[mode+n] = token(t, d, n)
		}
	}
	tokens := []string{"--bg", "--side", "--panel", "--panel-2", "--border", "--border-strong", "--text", "--muted", "--faint",
		"--accent", "--accent2", "--accent-soft", "--accent-text", "--link", "--side-text", "--side-muted", "--side-hover",
		"--side-on", "--side-on-text", "--side-mark", "--empty"}
	seen := map[string]bool{}
	for _, x := range th {
		if !regexp.MustCompile(`^[a-z]+$`).MatchString(x.ID) || seen[x.ID] || x.Name == "" {
			t.Errorf("theme %q: bad, repeated or unnamed id", x.ID)
		}
		seen[x.ID] = true
		for mode, v := range map[string]map[string]string{"light": x.Light, "dark": x.Dark} {
			for _, k := range tokens {
				if !regexp.MustCompile(`^#[0-9a-f]{6}$`).MatchString(v[k]) {
					t.Errorf("%s %s: %s = %q is not #rrggbb", x.ID, mode, k, v[k])
				}
			}
			on := func(fg string, bgs ...string) {
				for _, bg := range bgs {
					if r := contrast(v[fg], v[bg]); r < 4.5 {
						t.Errorf("%s %s: %s on %s is %.2f:1, want 4.5:1", x.ID, mode, fg, bg, r)
					}
				}
			}
			surfaces := []string{"--bg", "--panel", "--panel-2", "--side"}
			for _, f := range []string{"--text", "--muted", "--faint", "--link"} {
				on(f, surfaces...)
			}
			on("--side-text", "--side", "--side-on")
			on("--side-muted", "--side", "--side-on")
			on("--side-on-text", "--side-on", "--side")
			on("--accent-text", "--accent")
			on("--accent", "--panel")
			for _, n := range []string{"--ok", "--degraded", "--critical", "--unknown", "--pending", "--maint"} {
				c := base[mode+n]
				if o, ok := v[n]; ok {
					c = o
				}
				for _, s := range surfaces {
					if r := contrast(c, v[s]); r < 4.5 {
						t.Errorf("%s %s: status %s (%s) on %s is %.2f:1, want 4.5:1", x.ID, mode, n, c, s, r)
					}
				}
			}
		}
	}
}

// The theme choice is kept with the account's other preferences: the stored
// word ("ocean", "ocean.dark") is a short name the preferences accept, and
// the code reads it back.
func TestThemeWordIsAValidPreference(t *testing.T) {
	word := regexp.MustCompile(`^[A-Za-z0-9_+./-]{0,64}$`) // server prefKey
	for _, x := range loadThemes(t) {
		for _, w := range []string{x.ID, x.ID + ".light", x.ID + ".dark"} {
			if !word.MatchString(w) {
				t.Errorf("%q is not a valid preference value", w)
			}
		}
	}
	st := readUI(t, "js/styles.js")
	if !strings.Contains(st, "export function parseTheme") || !strings.Contains(st, "(?:\\.(light|dark))?") {
		t.Error("styles.js no longer reads a stored theme word")
	}
}

// Style and branding is the last Advanced tab, named "Buy me a coffee" in
// every language until registered (then "Style and branding"), and its
// old address still opens it.
func TestBrandingTabIsLastInAdvancedAndNamedLiterally(t *testing.T) {
	s := readUI(t, "js/views/settings.js")
	adv := regexp.MustCompile(`ADVANCED_TABS = \[([^\]]*)\]`).FindStringSubmatch(s)
	if adv == nil || !strings.HasSuffix(strings.TrimSpace(adv[1]), "'branding'") {
		t.Errorf("branding is not the last advanced tab: %v", adv)
	}
	if m := regexp.MustCompile(`const TABS = \[([^\]]*)\]`).FindStringSubmatch(s); m == nil || strings.Contains(m[1], "branding") {
		t.Errorf("branding is still a Settings tab: %v", m)
	}
	if !strings.Contains(readUI(t, "js/app.js"), "ADVANCED_TABS.includes(p[1]) ? html`<${Settings} advanced tab=${p[1]}") {
		t.Error("an old #/settings/<advanced tab> address no longer opens the advanced tab")
	}
	for _, l := range i18n.Langs() {
		b, ok := i18n.Catalog(l.Code)
		if !ok {
			t.Fatal(l.Code)
		}
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m["ui.set.tab.branding"] != "Buy me a coffee" {
			t.Errorf("%s: ui.set.tab.branding = %q", l.Code, m["ui.set.tab.branding"])
		}
		for _, k := range []string{"ui.theme.hint", "ui.theme.mine_hint", "ui.theme.cycle", "ui.set.tab.branding_registered"} {
			if m[k] == "" {
				t.Errorf("%s: %s missing", l.Code, k)
			}
		}
	}
}

// There is no light/dark toggle: the palette button beside the name
// cycles the free brand.light, country and brand.dark; a colour theme
// toggles light/dark, and a previewed colour cycles in its tab only.
// The logo itself no longer cycles anything.
func TestNoLightDarkTogglePaletteCyclesModes(t *testing.T) {
	b := readUI(t, "js/views/branding.js")
	for _, gone := range []string{"ui.theme.mode", "theme-mode"} {
		if strings.Contains(b, gone) || strings.Contains(readUI(t, "app.css"), gone) {
			t.Errorf("%s is still in the theme picker", gone)
		}
	}
	st := readUI(t, "js/styles.js")
	for _, want := range []string{"const DEFAULT_CYCLE = ['brand.light', 'country', 'brand.dark']", "BASE_PALETTES", "export function cycleThemeMode", "parseTheme(previewTheme())"} {
		if !strings.Contains(st, want) {
			t.Errorf("styles.js lacks %s", want)
		}
	}
	app := readUI(t, "js/app.js")
	if !strings.Contains(app, "palette-btn") || !strings.Contains(app, "cycleThemeMode()") {
		t.Error("the palette button does not cycle the free three")
	}
	if strings.Contains(app, "logo-cycle") {
		t.Error("the logo still cycles colours")
	}
}

// The sidebar's bottom block (host, run mode, language, zoom, account)
// is simply shown: no fold toggle row above it.
func TestSidebarFootAlwaysShown(t *testing.T) {
	app := readUI(t, "js/app.js")
	for _, want := range []string{`id="side-more"`, `id="side-lang"`} {
		if !strings.Contains(app, want) {
			t.Errorf("app.js lacks %s", want)
		}
	}
	for _, gone := range []string{"foot-toggle", "unagikuma.sidefoot", "ui.side.more"} {
		if strings.Contains(app, gone) || strings.Contains(readUI(t, "app.css"), gone) {
			t.Errorf("%s is still in the sidebar", gone)
		}
	}
}

// Colour themes are free: a click keeps a theme at once as the
// installation's (PUT /branding) and the status pages wear it. The three
// layout styles stay registered: preview only until registered, with the
// tag and the note that say so.
func TestThemesAreFreeAndStylesStayRegistered(t *testing.T) {
	b := readUI(t, "js/views/branding.js")
	for _, want := range []string{"put('/branding', { theme: word })", "setInstallTheme(word)", "setPreviewStyle", "ui.style.preview_tag", "ui.style.preview_note"} {
		if !strings.Contains(b, want) {
			t.Errorf("branding.js lacks %s", want)
		}
	}
	if !strings.Contains(readUI(t, "js/status.js"), "applyPublicTheme()") {
		t.Error("the public status page does not wear the installation's theme")
	}
	for _, id := range []string{"atelier", "noc", "retail"} {
		if !strings.Contains(readUI(t, "styles/"+id+"/theme.json"), `"registered": true`) {
			t.Errorf("style %s is no longer registered-only", id)
		}
	}
	for _, l := range i18n.Langs() {
		raw, _ := i18n.Catalog(l.Code)
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"ui.style.preview_tag", "ui.style.preview_note"} {
			if m[k] == "" {
				t.Errorf("%s lacks %s", l.Code, k)
			}
		}
	}
}

// One Theme section: the administrator's pick is the installation's default,
// each account may override it (or use the default), and the old numbered
// colour schemes are gone. A stored number is just "the default"; the logo
// click steps through the sixteen themes.
func TestAccountThemeOverride(t *testing.T) {
	st := readUI(t, "js/styles.js")
	for _, gone := range []string{"SKINS", "skins.js", "nextSkin"} {
		for _, f := range []string{"js/styles.js", "js/app.js", "js/views/branding.js"} {
			if strings.Contains(readUI(t, f), gone) {
				t.Errorf("%s still has %s from the old colour schemes", f, gone)
			}
		}
	}
	if _, err := fs.ReadFile(mustFS(t), "js/skins.js"); err == nil {
		t.Error("js/skins.js (the numbered colour schemes) is still shipped")
	}
	for _, want := range []string{"export function nextTheme", "export async function setMySkin", "parseTheme(previewTheme()) || parseTheme(skin) || parseTheme(installTheme)"} {
		if !strings.Contains(st, want) {
			t.Errorf("styles.js lacks %s", want)
		}
	}
	if !strings.Contains(readUI(t, "js/app.js"), "cycleThemeMode()") {
		t.Error("the palette button does not cycle the free three")
	}
	if !strings.Contains(readUI(t, "js/views/settings.js"), "<${MyTheme} />") || !strings.Contains(readUI(t, "js/views/branding.js"), "export function MyTheme") {
		t.Error("an account cannot pick its own theme")
	}
}

func mustFS(t *testing.T) fs.FS {
	t.Helper()
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	return ui
}

// The monitor-row chips (sites in the theme accent, check type in the
// second accent, both mixed into the panel) keep their text at WCAG AA in
// every theme, light and dark.
func TestMonitorChipColoursHoldAAInEveryTheme(t *testing.T) {
	mix := func(a, b string, p float64) string {
		var x, y [3]int
		fmt.Sscanf(a, "#%02x%02x%02x", &x[0], &x[1], &x[2])
		fmt.Sscanf(b, "#%02x%02x%02x", &y[0], &y[1], &y[2])
		return fmt.Sprintf("#%02x%02x%02x",
			int(float64(x[0])*p+float64(y[0])*(1-p)+0.5),
			int(float64(x[1])*p+float64(y[1])*(1-p)+0.5),
			int(float64(x[2])*p+float64(y[2])*(1-p)+0.5))
	}
	for _, x := range loadThemes(t) {
		for mode, v := range map[string]map[string]string{"light": x.Light, "dark": x.Dark} {
			for kind, acc := range map[string]string{"site": v["--link"], "type": v["--accent2"]} {
				fg := mix(acc, v["--text"], 0.70)
				bg := mix(acc, v["--panel-2"], 0.14)
				if r := contrast(fg, bg); r < 4.5 {
					t.Errorf("%s %s: %s chip %s on %s is %.2f:1, want 4.5:1", x.ID, mode, kind, fg, bg, r)
				}
			}
		}
	}
}
