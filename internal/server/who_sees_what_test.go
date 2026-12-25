package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/cluster"
)

const sectionsBind = `@ IN SOA unagikuma. admin.localhost. ( 2026102801 1m 15s 5s 2 )
$SET api.login-rate=100/s
bj  IN NODE region=north
web IN TCP 10.0.0.2:443 group=ops
$SCOPE region:north
north-gw IN TCP 10.0.0.1:22 group=ops
$SCOPE *
`

// A check-now is a probe sent to a target: an account limited to sections
// may start one only for a monitor of its own sections, like pausing or
// changing it.
func TestCheckNowStaysInSections(t *testing.T) {
	admin := newEnv(t, sectionsBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "bjops", "password": "secret123", "role": "operator", "areas": []string{"region:north"}, "groups": []string{"ops"}}, nil); c != 200 {
		t.Fatalf("create: %d", c)
	}
	op := admin.loginAs("bjops", "secret123")
	if c := op.do("POST", "/api/v1/monitors/web/check", nil, nil); c != 403 {
		t.Errorf("check of a monitor outside the sections: %d, want 403", c)
	}
	// A monitor of its own section runs on another site (404 here), but
	// is not refused for its section.
	if c := op.do("POST", "/api/v1/monitors/north-gw/check", nil, nil); c == 403 {
		t.Errorf("check of a monitor of its own section refused: %d", c)
	}
}

const quickLeakBind = `$FILE revision=2026110401 interval=1s retry=500ms timeout=300ms attempts=1
$SET engine.first-round-delay=0s suspend.recheck-spread=0s api.login-rate=100/s
log     IN CHANNEL log
default IN POLICY chain=log
mine    IN TCP 10.0.0.2:443 group=web
db1-5432 IN TCP db1:5432 group=db
`

// What a line parses to must not tell an account limited to groups that a
// monitor of another group exists: the name suggested for "db1:5432" is
// the plain one, as if the other group's monitors were not there.
func TestQuickaddDoesNotRevealOtherGroups(t *testing.T) {
	admin := newEnv(t, quickLeakBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "alice", "password": "secret123", "role": "operator", "groups": []string{"web"}}, nil); c != 200 {
		t.Fatalf("create: %d", c)
	}
	alice := admin.loginAs("alice", "secret123")
	name := func(e *env) string {
		var qa struct {
			Records []struct{ Name string }
			Errors  []struct{ Msg string }
		}
		if c := e.do("POST", "/api/v1/quickadd/parse", map[string]string{"text": "tcp db1:5432"}, &qa); c != 200 || len(qa.Records) != 1 {
			t.Fatalf("parse: %d %+v", c, qa)
		}
		return qa.Records[0].Name
	}
	if got := name(alice); got != "db1-5432" {
		t.Errorf("alice sees the name %q: a monitor of another group shows through", got)
	}
	if got := name(admin); got != "db1-5432-2" {
		t.Errorf("admin sees the name %q, want the next free one db1-5432-2", got)
	}
}

// A stored image is read in the console by administrators; nobody else
// has any use for one that is not yet shown to everyone.
func TestBrandPreviewIsAdminOnly(t *testing.T) {
	e := newEnv(t, usersBind, nil)
	e.setup()
	e.register()
	logo := pngOf(t, 64, 64)
	if c, b := e.raw("PUT", "/api/v1/branding/logo", logo, "image/png"); c != 200 {
		t.Fatalf("logo: %d %s", c, b)
	}
	if c := e.do("POST", "/api/v1/users", map[string]any{"username": "watch", "password": "secret123", "role": "viewer"}, nil); c != 200 {
		t.Fatalf("create: %d", c)
	}
	v := e.loginAs("watch", "secret123")
	if c, _ := v.raw("GET", "/api/v1/branding/logo/preview", nil, ""); c != 403 {
		t.Errorf("preview as a viewer: %d, want 403", c)
	}
	if c, _ := e.raw("GET", "/api/v1/branding/logo/preview", nil, ""); c != 200 {
		t.Errorf("preview as admin: %d", c)
	}
}

// The cluster's view of itself (node names, who is master, the term, who
// reaches whom) is for its members: a stranger gets no answer on it.
func TestAgentReachIsForMembersOnly(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	c, b := e.raw("GET", "/api/v1/agent/reach", nil, "")
	if c != 401 || strings.Contains(string(b), "node") || strings.Contains(string(b), "master") {
		t.Fatalf("a stranger: %d %s", c, b)
	}
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/v1/agent/reach", nil)
	req.Header.Set(cluster.ReachHeader, cluster.SignReach(e.app.ReachKey(), "member", time.Now()))
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var rv cluster.ReachView
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&rv) != nil || rv.Role != "master" {
		t.Fatalf("a member: %d %+v", resp.StatusCode, rv)
	}
}

// A change of the brand (name, images, default look) reaches the pages
// that are open: they are told over the live stream, and the public
// brand carries a revision, which is what a logo's address follows so
// the browser does not keep showing the old picture.
func TestBrandChangeReachesOpenPages(t *testing.T) {
	e := newEnv(t, usersBind, nil)
	e.setup()
	e.register()
	var before, after struct{ Rev string }
	if c := e.do("GET", "/api/v1/brand", nil, &before); c != 200 || before.Rev == "" {
		t.Fatalf("brand: %d %+v", c, before)
	}
	live := httptest.NewServer(e.srv.Handler())
	defer live.Close()
	req, _ := http.NewRequest("GET", live.URL+"/api/v1/stream", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	resp, err := (&http.Client{Jar: e.c.Jar}).Do(req.WithContext(ctx))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("stream: %v %v", resp, err)
	}
	defer resp.Body.Close()
	seen := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if l := sc.Text(); strings.HasPrefix(l, "event: ") {
				seen <- strings.TrimPrefix(l, "event: ")
			}
		}
	}()
	told := func(what string) {
		t.Helper()
		for {
			select {
			case ev := <-seen:
				if ev == "brand" {
					return
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("%s: no brand event on the stream", what)
			}
		}
	}
	rev := func() string {
		var b struct{ Rev string }
		e.do("GET", "/api/v1/brand", nil, &b)
		return b.Rev
	}
	if c := e.do("PUT", "/api/v1/branding", map[string]string{"name": "Harbour Ops"}, nil); c != 200 {
		t.Fatalf("name: %d", c)
	}
	told("name")
	after.Rev = rev()
	if after.Rev == before.Rev {
		t.Error("the revision did not change with the name")
	}
	if c, b := e.raw("PUT", "/api/v1/branding/logo", pngOf(t, 64, 64), "image/png"); c != 200 {
		t.Fatalf("logo: %d %s", c, b)
	}
	told("logo")
	if rev() == after.Rev {
		t.Error("the revision did not change with the logo")
	}
	if c := e.do("PUT", "/api/v1/branding", map[string]string{"theme": "ocean"}, nil); c == 200 {
		told("theme")
	}
}
