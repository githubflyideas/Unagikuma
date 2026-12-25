package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/app"
)

type pushAnswer struct {
	OK  bool   `json:"ok"`
	Msg string `json:"msg"`
}

// A job has the address of some machine of a cluster. Its push counts
// whichever machine that is: the address is the same on all of them, and the
// one that does not judge the monitor hands the push on.
func TestPushReachesItsMonitorThroughAnyMachine(t *testing.T) {
	master := tlsEnv(t, testBind+fastLogin)
	var jc struct {
		Code string `json:"code"`
	}
	if master.do("POST", "/api/v1/cluster/join_codes", map[string]any{}, &jc) != 200 {
		t.Fatal("join code")
	}
	b := tlsEnv(t, "$FILE revision=2026102801 interval=1s\n"+fastLogin)
	if c := b.do("POST", "/api/v1/cluster/join", map[string]any{"code": jc.Code, "node": "bj"}, nil); c != 200 {
		t.Fatalf("join: %d", c)
	}
	var on, at struct{ Path string }
	if c := master.do("GET", "/api/v1/monitors/backup/push", nil, &on); c != 200 {
		t.Fatalf("address on the master: %d", c)
	}
	waitUntil(t, func() bool { return b.do("GET", "/api/v1/monitors/backup/push", nil, &at) == 200 })
	if at.Path != on.Path {
		t.Fatalf("the member shows another address: %s, %s", at.Path, on.Path)
	}

	job := &env{t: t, ts: b.ts, c: b.c}
	detail := func() string {
		var d struct {
			Row struct {
				Status string `json:"status"`
				Detail string `json:"detail"`
			} `json:"row"`
		}
		master.do("GET", "/api/v1/monitors/backup", nil, &d)
		return d.Row.Status + " " + d.Row.Detail
	}
	var a pushAnswer
	waitUntil(t, func() bool { return job.do("GET", on.Path+"?status=up&msg=through+b", nil, &a) == 200 })
	waitUntil(t, func() bool { return detail() == "ok through b" })
	if c := job.do("GET", on.Path+"?status=down&msg=broken", nil, &a); c != 200 {
		t.Fatalf("a failure through the member: %d", c)
	}
	waitUntil(t, func() bool { return strings.HasSuffix(detail(), " broken") })
	// What the receiving machine refuses is refused through the other too.
	if c := job.do("GET", on.Path+"?ping=fast", nil, &a); c != 400 || a.OK {
		t.Errorf("a wrong ping through the member: %d %+v", c, a)
	}
	if c := job.do("GET", "/api/push/pnosuchtoken0000000000", nil, &a); c != 404 {
		t.Errorf("an unknown token: %d", c)
	}
	// A push that was handed on once is not handed on again.
	if c := job.do("GET", on.Path+"?status=up", nil, &a, app.PushRelayHeader, "x"); c != 404 {
		t.Errorf("handed on a second time: %d", c)
	}

	// The address is changed on the master only, and the old one ends on
	// every machine.
	if c := b.do("POST", "/api/v1/monitors/backup/push/rotate", nil, nil); c != 409 {
		t.Errorf("changed on a member: %d, want 409", c)
	}
	var np struct{ Path string }
	if c := master.do("POST", "/api/v1/monitors/backup/push/rotate", nil, &np); c != 200 || np.Path == on.Path {
		t.Fatalf("rotate: %d", c)
	}
	waitUntil(t, func() bool { return job.do("GET", np.Path+"?status=up&msg=new", nil, &a) == 200 })
	if c := job.do("GET", on.Path+"?status=up", nil, &a); c != 404 {
		t.Errorf("the old address still works on the member: %d", c)
	}
}

// When the machine that judges the monitor is away, the job is told that
// its push did not count, so it can try again.
func TestPushThatCannotBeHandedOnIsRefused(t *testing.T) {
	master := tlsEnv(t, testBind+fastLogin)
	var jc struct {
		Code string `json:"code"`
	}
	master.do("POST", "/api/v1/cluster/join_codes", map[string]any{}, &jc)
	b := tlsEnv(t, "$FILE revision=2026102801 interval=1s\n"+fastLogin)
	if c := b.do("POST", "/api/v1/cluster/join", map[string]any{"code": jc.Code, "node": "bj"}, nil); c != 200 {
		t.Fatalf("join: %d", c)
	}
	var at struct{ Path string }
	waitUntil(t, func() bool { return b.do("GET", "/api/v1/monitors/backup/push", nil, &at) == 200 })
	master.ts.CloseClientConnections()
	master.ts.Listener.Close()
	job := &env{t: t, ts: b.ts, c: b.c}
	var a pushAnswer
	start := time.Now()
	c := job.do("GET", at.Path+"?status=up", nil, &a)
	if c != http.StatusBadGateway || a.OK || strings.Contains(a.Msg, strings.TrimPrefix(at.Path, "/api/push/")) {
		t.Errorf("%d %+v", c, a)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("the job waited %s", d)
	}
}

// A push monitor of a site's own configuration has an address and is judged
// on that site.
func TestPushMonitorOfTheSiteItself(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	if c := e.do("PUT", "/api/v1/cluster/site_local", map[string]any{"text": "cellar IN PUSH period=1h\n"}, nil); c != 200 {
		t.Fatalf("site-local configuration: %d", c)
	}
	var at struct{ Path string }
	waitUntil(t, func() bool { return e.do("GET", "/api/v1/monitors/cellar/push", nil, &at) == 200 })
	var a pushAnswer
	waitUntil(t, func() bool { return e.do("GET", at.Path+"?status=up&msg=dry", nil, &a) == 200 && a.OK })
	var d struct {
		Row struct {
			Status string `json:"status"`
		} `json:"row"`
	}
	waitUntil(t, func() bool { e.do("GET", "/api/v1/monitors/cellar", nil, &d); return d.Row.Status == "ok" })
}
