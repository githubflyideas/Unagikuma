package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/githubflyideas/unagikuma/internal/app"
)

// The status page's first screen is in the HTML itself.
func TestStatusPageServerRendered(t *testing.T) {
	ui := fstest.MapFS{"status.html": {Data: []byte(`<!doctype html>
<html lang="en">
<head><title>Status</title></head>
<body class="public">
<div id="app"><div class="boot"></div></div>
</body>
</html>`)}}
	e := newEnv(t, testBind, ui)
	e.setup()
	get := func(path, lang string) (int, string) {
		req, _ := http.NewRequest("GET", e.ts.URL+path, nil)
		req.Header.Set("Accept-Language", lang)
		resp, err := e.ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	code, page := get("/status/main", "zh-CN,zh;q=0.9")
	for _, want := range []string{`<html lang="zh">`, "<title>Service status</title>", `<h1>Service status</h1>`, "Web site", `class="overall`,
		`<script type="application/json" id="page-data">`} {
		if code != 200 || !strings.Contains(page, want) {
			t.Fatalf("%d: page lacks %q:\n%s", code, want, page)
		}
	}
	// Only what the page publishes: db is not selected by group:public.
	if strings.Contains(page, "192.168.1.20") || strings.Contains(page, `"db"`) {
		t.Fatalf("unpublished monitor in the page:\n%s", page)
	}
	if code, _ := get("/status/nope", "en"); code != 404 {
		t.Fatalf("unknown page: %d", code)
	}
}

func TestStatusPageCreateRemoved(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	if code := e.do("POST", "/api/v1/status_pages", map[string]any{"name": "public", "title": "Our services", "select": "type:HTTP"}, nil); code != 405 {
		t.Fatalf("create should be gone: %d", code)
	}
	var a map[string]any
	if code := e.do("POST", "/api/v1/announcements", map[string]any{"title": "Board", "body": "Hello **all**", "severity": "info"}, &a); code != 200 || a["title"] != "Board" {
		t.Fatalf("board: %d %+v", code, a)
	}
	var list []map[string]any
	if code := e.do("GET", "/api/v1/announcements", nil, &list); code != 200 || len(list) != 1 {
		t.Fatalf("list: %d %+v", code, list)
	}
}

// With no STATUSPAGE record the console still has a public page at /status:
// the board only. A monitor tagged public is not on it, and the page does
// not claim an overall state.
func TestDefaultStatusPage(t *testing.T) {
	ui := fstest.MapFS{"status.html": {Data: []byte(`<!doctype html>
<html lang="en">
<head><title>Status</title></head>
<body class="public">
<div id="app"><div class="boot"></div></div>
</body>
</html>`)}}
	e := newEnv(t, `$FILE revision=2026110901 interval=1h
$SET engine.first-round-delay=0s suspend.recheck-spread=0s
secret-svc IN TCP 10.0.0.1:22 tags=public
`, ui)
	e.setup()
	e.do("POST", "/api/v1/announcements", map[string]any{"title": "Planned work", "body": "tonight", "severity": "info"}, nil)
	var list []struct {
		Name, Title, URL string
		Monitors         int
	}
	if c := e.do("GET", "/api/v1/status_pages", nil, &list); c != 200 || len(list) != 1 || list[0].Name != "status" || list[0].Monitors != 0 || !strings.HasSuffix(list[0].URL, "/status") {
		t.Fatalf("pages: %d %+v", c, list)
	}
	// The instance name is the host name unless set: neither the list of
	// pages nor the public board shows it (3.7.0 titled the board with it).
	if list[0].Title != app.ProductName {
		t.Errorf("the default board is titled %q, want the product name, not the instance (host) name", list[0].Title)
	}
	var pub struct {
		Title string `json:"title"`
		Logo  string `json:"logo"`
	}
	if c := e.do("GET", "/api/v1/status/-", nil, &pub); c != 200 || pub.Title != app.ProductName || pub.Logo != "logo.png" {
		t.Errorf("public board: %d %q %q, want %q with the brand logo", c, pub.Title, pub.Logo, app.ProductName)
	}
	var withLogo []struct{ Logo string }
	if e.do("GET", "/api/v1/status_pages", nil, &withLogo); len(withLogo) != 1 || withLogo[0].Logo != "logo.png" {
		t.Errorf("the pages list does not give the board's logo: %+v", withLogo)
	}
	for _, path := range []string{"/status", "/status/", "/status/status", "/api/v1/status/-", "/api/v1/status/status"} {
		resp, err := e.ts.Client().Get(e.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
		if strings.Contains(string(b), "secret-svc") {
			t.Fatalf("%s publishes a monitor tagged public:\n%s", path, b)
		}
		if strings.HasPrefix(path, "/status") && (strings.Contains(string(b), `class="overall`) || !strings.Contains(string(b), "Planned work")) {
			t.Fatalf("%s should show the notice and no overall state:\n%s", path, b)
		}
	}
}

// Once a STATUSPAGE record exists the default page is gone, and /status
// sends its visitors to the first record's page, relative to the request
// so a proxy's path prefix is kept.
func TestStatusRedirectsToTheFirstPage(t *testing.T) {
	ui := fstest.MapFS{"status.html": {Data: []byte(`<!doctype html><html><body class="public"></body></html>`)}}
	e := newEnv(t, `$FILE revision=2026110901 interval=1h
web IN TCP 10.0.0.1:443 tags=public
public IN STATUSPAGE "Public" select="tag:public"
second IN STATUSPAGE "Second" select="tag:public"
`, ui)
	e.setup()
	c := e.ts.Client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for path, want := range map[string]string{"/status": "status/public", "/status/": "public"} {
		resp, err := c.Get(e.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != want {
			t.Fatalf("%s: %d %q, want 302 %q", path, resp.StatusCode, resp.Header.Get("Location"), want)
		}
	}
	resp, err := c.Get(e.ts.URL + "/status/second")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("/status/second: %d", resp.StatusCode)
	}
}
