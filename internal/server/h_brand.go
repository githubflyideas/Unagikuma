package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/app"
)

// Styles are built-in layouts of the console: how pages are laid out
// (cards, tables, spacing, type), independent of the colour theme. They
// are theme packs of the web files: every style but "classic" is a folder
// styles/<id>/ holding theme.json (see docs/styles.md) and style.css. The
// shipped packs are noc, retail and atelier, and they are registered: they
// can be looked at on any installation (the console previews one for the
// session, which needs its sheet) but are kept, as the default, for an
// account and on the status pages, only where the installation is
// registered. A stored choice of one on an installation that is not, or
// naming a style that is not there (an older style), falls back to
// "classic" everywhere it is applied. The default Matcha palette ("brand", with
// its light and dark modes) is free; three of the nineteen colour themes are free and
// the other sixteen are a registration feature, kept only where the installation is registered.

const (
	styleClassic    = "classic"
	styleDefaultKey = "ui.style"
	// themeDefaultKey holds the installation's colour theme, as the word the
	// console stores ("ocean", "ocean.dark"); empty is the stock palette.
	themeDefaultKey = "ui.theme"
)

// themeWord is what a stored colour theme may be: a theme's short name,
// optionally fixed to light or dark. The console ignores a name it does
// not have.
var themeWord = regexp.MustCompile(`^([a-z]{1,16}(\.(light|dark))?)?$`)

// brandTheme is the default Matcha palette, the palette the console opens with;
// its word may carry a light or dark mode. The base palettes (the
// default palette and Country, Perfume and Passion) and three of the
// nineteen themes are free; the other sixteen are locked to registered
// installations.
const brandTheme = "brand"

var basePalettes = map[string]bool{brandTheme: true, "country": true, "perfume": true, "passion": true}

// freeThemes are the three free themes of the nineteen (Classic Indigo,
// Engineering Blue, Forest Green); the other sixteen are registered.
var freeThemes = map[string]bool{"classic": true, "engineering": true, "forest": true}

// themeLocked reports whether a colour theme word names a registered
// theme (anything but a base palette, a free theme and an empty choice).
func themeLocked(v string) bool {
	id, _, _ := strings.Cut(v, ".")
	return id != "" && !basePalettes[id] && !freeThemes[id]
}

// styleInfo is a theme pack's theme.json.
type styleInfo struct {
	ID         string `json:"id"`
	Registered bool   `json:"registered,omitempty"`
	// Order places the style in the lists (lower first; then by id).
	Order int `json:"order,omitempty"`
	// Chrome is where the menu goes: side (the default), top or bottom.
	Chrome string `json:"chrome,omitempty"`
	// Names is the style's name by language code; the console shows the
	// English one where the language has none.
	Names map[string]string `json:"names,omitempty"`
}

func (s *Server) styles() []styleInfo {
	list := []styleInfo{{ID: styleClassic}}
	if s.opts.Web == nil {
		return list
	}
	dirs, err := fs.ReadDir(s.opts.Web, "styles")
	if err != nil {
		return list
	}
	for _, d := range dirs { // sorted by name: a stable list
		if !d.IsDir() || !validStyleID(d.Name()) || d.Name() == styleClassic {
			continue
		}
		b, err := fs.ReadFile(s.opts.Web, "styles/"+d.Name()+"/theme.json")
		if err != nil {
			continue
		}
		var st styleInfo
		if json.Unmarshal(b, &st) != nil || st.ID != d.Name() {
			continue
		}
		list = append(list, st)
	}
	sort.SliceStable(list[1:], func(i, j int) bool { return list[1+i].Order < list[1+j].Order })
	return list
}

func validStyleID(id string) bool {
	if id == "" || len(id) > 32 {
		return false
	}
	for _, c := range id {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// styleAllowed reports whether the style can be kept and worn here: it
// must exist, and a registered style needs a registered installation.
func (s *Server) styleAllowed(id string) bool {
	for _, st := range s.styles() {
		if st.ID == id {
			return !st.Registered || s.app.License().State().Registered
		}
	}
	return false
}

// defaultTheme is the colour theme every account without a theme of its
// own wears, and the public status pages.
func (s *Server) defaultTheme() string {
	v, _ := s.app.Store().Setting(themeDefaultKey)
	if !themeWord.MatchString(v) || !s.themeAllowed(v) {
		return ""
	}
	return v
}

// themeAllowed: the base palettes, the stock palette and the three free
// themes are free; a registered theme is worn only while the
// installation is registered. A word
// kept while registered stays stored and is worn again on registering.
func (s *Server) themeAllowed(v string) bool {
	return !themeLocked(v) || s.app.License().State().Registered
}

// defaultStyle is the style for everyone who has not chosen one, and for
// the public status pages.
func (s *Server) defaultStyle() string {
	v, _ := s.app.Store().Setting(styleDefaultKey)
	if v == "" || !s.styleAllowed(v) {
		return styleClassic
	}
	return v
}

// brandPublic is what the sign-in page and the screens without an
// account need: the name to show and the default style.
func (s *Server) brandPublic(w http.ResponseWriter, r *http.Request) {
	list := []map[string]any{}
	for _, st := range s.styles() {
		e := map[string]any{"id": st.ID, "allowed": s.styleAllowed(st.ID)}
		if st.Chrome != "" {
			e["chrome"] = st.Chrome
		}
		if len(st.Names) > 0 {
			e["names"] = st.Names
		}
		list = append(list, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": s.app.BrandName(), "style": s.defaultStyle(), "theme": s.defaultTheme(),
		"themes_allowed": s.app.License().State().Registered, "styles": list, "rev": s.brandRev()})
}

// brandRev changes whenever what the public brand shows changes: the
// name, the images, the default style and colour theme. The pages put it
// on the address of the logo, so a new picture is fetched and not shown
// from the browser's copy of the old one.
func (s *Server) brandRev() string {
	h := sha256.New()
	st := s.app.Store()
	for _, k := range []string{"brand.name", "brand.logo", "brand.icon", styleDefaultKey, themeDefaultKey} {
		v, _ := st.Setting(k)
		h.Write([]byte(k + "=" + v + "\x00"))
	}
	if s.app.License().State().Registered {
		h.Write([]byte("registered"))
	}
	return hex.EncodeToString(h.Sum(nil)[:6])
}

func (s *Server) brandGet(w http.ResponseWriter, r *http.Request) (any, error) {
	b := s.app.BrandSettings()
	return map[string]any{"name": b.Name, "logo": b.Logo, "icon": b.Icon, "allowed": b.Allowed, "themes_allowed": s.app.License().State().Registered,
		"style": s.defaultStyle(), "theme": s.defaultTheme(), "product": app.ProductName}, nil
}

func (s *Server) brandPut(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Name  *string `json:"name"`
		Style *string `json:"style"`
		Theme *string `json:"theme"`
	}
	if err := decodeJSON(r, 4<<10, &req); err != nil {
		return nil, err
	}
	// Branding (the name and images), a registered style and a
	// registered colour theme all need a registered installation.
	// Clearing a stored name stays possible unregistered.
	if req.Style != nil {
		v := *req.Style
		if v != styleClassic && !s.styleKnown(v) {
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "no style %q", v)
		}
		if !s.styleAllowed(v) {
			return nil, registrationError(s)
		}
		if err := s.app.Store().SetSetting(styleDefaultKey, v); err != nil {
			return nil, err
		}
		auditOf(r).note("style", v)
		defer s.app.EmitBrand()
	}
	if req.Theme != nil {
		v := *req.Theme
		if !themeWord.MatchString(v) {
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "no colour theme %q", v)
		}
		if themeLocked(v) && !s.app.License().State().Registered {
			return nil, registrationError(s)
		}
		if err := s.app.Store().SetSetting(themeDefaultKey, v); err != nil {
			return nil, err
		}
		auditOf(r).note("theme", v)
		defer s.app.EmitBrand()
	}
	if req.Name != nil {
		if strings.TrimSpace(*req.Name) != "" && !s.app.License().State().Registered {
			return nil, registrationError(s)
		}
		if err := s.app.SetBrandName(*req.Name); err != nil {
			return nil, brandError(err)
		}
		auditOf(r).note("name", strings.TrimSpace(*req.Name))
	}
	auditOf(r).target = "branding"
	return s.brandGet(w, r)
}

// serveStyledShell serves one of the shells whose script does not load
// a style itself (the wall screen, the managers' summary) with the
// installation's default style added: the data-style attribute and the
// style sheet, as serveStatusHTML does for the public status pages. A
// classic default leaves the shell unchanged, and so does a style this
// installation may not use (defaultStyle already falls back then).
// Like serveShell it also injects the <base> for the request's honoured
// path prefix, so the shells work behind a prefix proxy too.
// False means the file is not there and the caller should fall back to
// plain file serving.
func (s *Server) serveStyledShell(w http.ResponseWriter, r *http.Request, name string) bool {
	page, err := fs.ReadFile(s.opts.Web, name)
	if err != nil {
		return false
	}
	if st := s.defaultStyle(); st != styleClassic {
		// The shells do not all spell the app.css link the same way:
		// the wall and the summary use the absolute form.
		for _, link := range []string{`<link rel="stylesheet" href="app.css">`, `<link rel="stylesheet" href="/app.css">`} {
			if bytes.Contains(page, []byte(link)) {
				sheet := strings.Replace(link, "app.css", "styles/"+st+"/style.css", 1)
				page = bytes.Replace(page, []byte(link), []byte(link+"\n"+sheet), 1)
				break
			}
		}
		if i := bytes.Index(page, []byte("<html")); i >= 0 {
			if j := bytes.IndexByte(page[i:], '>'); j >= 0 {
				attr := []byte(` data-style="` + st + `"`)
				out := make([]byte, 0, len(page)+len(attr))
				out = append(out, page[:i+j]...)
				out = append(out, attr...)
				out = append(out, page[i+j:]...)
				page = out
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(injectBase(s.injectInstall(page), s.urlPrefix(r)))
	return true
}

// styleRegistered reports whether the style is one of the registered
// ones.
func (s *Server) styleRegistered(id string) bool {
	for _, st := range s.styles() {
		if st.ID == id {
			return st.Registered
		}
	}
	return false
}

func (s *Server) styleKnown(id string) bool {
	for _, st := range s.styles() {
		if st.ID == id {
			return true
		}
	}
	return false
}

func brandError(err error) error {
	if errors.Is(err, app.ErrBrand) {
		msg := err.Error()
		if i := strings.LastIndex(msg, "\n"); i >= 0 {
			msg = msg[i+1:]
		}
		return Errorf(http.StatusBadRequest, CodeInvalid, "%s", msg)
	}
	return err
}

func brandImageOf(r *http.Request) (app.BrandImage, error) {
	switch r.PathValue("image") {
	case "logo":
		return app.BrandLogo, nil
	case "icon":
		return app.BrandIcon, nil
	}
	return "", notFound("image")
}

// brandImagePut stores an uploaded image; the body is the file itself.
func (s *Server) brandImagePut(w http.ResponseWriter, r *http.Request) (any, error) {
	k, err := brandImageOf(r)
	if err != nil {
		return nil, err
	}
	if !s.app.License().State().Registered {
		return nil, registrationError(s)
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		return nil, Errorf(http.StatusRequestEntityTooLarge, CodeTooLarge, "the image is too large")
	}
	if err := s.app.SetBrandImage(k, b); err != nil {
		return nil, brandError(err)
	}
	auditOf(r).note("image", string(k)).target = "branding"
	return s.brandGet(w, r)
}

func (s *Server) brandImageDelete(w http.ResponseWriter, r *http.Request) (any, error) {
	k, err := brandImageOf(r)
	if err != nil {
		return nil, err
	}
	if err := s.app.SetBrandImage(k, nil); err != nil {
		return nil, err
	}
	auditOf(r).note("image", string(k)+" removed").target = "branding"
	return s.brandGet(w, r)
}

// brandImagePreview shows a stored image on the settings page, also
// before the installation is registered.
func (s *Server) brandImagePreview(w http.ResponseWriter, r *http.Request) {
	ai, err := s.authenticate(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if !ai.scopes["admin"] {
		writeError(w, Errorf(http.StatusForbidden, CodeForbidden, "only administrators may preview the stored images"))
		return
	}
	k, err := brandImageOf(r)
	if err != nil {
		writeError(w, err)
		return
	}
	b, ok := s.app.StoredBrandImage(k)
	if !ok {
		writeError(w, notFound("image"))
		return
	}
	writeImage(w, b)
}

func writeImage(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

// serveBranded answers the paths a brand replaces; it reports whether it
// did.
func (s *Server) serveBranded(w http.ResponseWriter, r *http.Request, p string) bool {
	switch p {
	case "logo.png":
		if b, ok := s.app.BrandImageData(app.BrandLogo); ok {
			writeImage(w, b)
			return true
		}
	case "favicon.png":
		if b, ok := s.app.BrandImageData(app.BrandIcon); ok {
			writeImage(w, b)
			return true
		}
	}
	return false
}
