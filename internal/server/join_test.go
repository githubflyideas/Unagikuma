package server

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/license"
)

// tlsEnv serves the handler on a listener that also speaks TLS, like the
// real server, so agents and joining machines can reach it.
func tlsEnv(t *testing.T, bind string) *env {
	t.Helper()
	e := newEnv(t, bind, nil)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(e.srv.Handler())
	ts.Listener = cluster.SniffListener(ln, e.app.PKI().TLSConfig(nil), time.Second)
	ts.Start()
	t.Cleanup(ts.Close)
	e.ts.Close()
	e.ts = ts
	e.setup()
	return e
}

const fastLogin = "$SET api.login-rate=100/s\n"

func TestJoinWithCode(t *testing.T) {
	master := tlsEnv(t, testBind+fastLogin)
	var jc struct {
		Code   string `json:"code"`
		Server string `json:"server"`
	}
	if master.do("POST", "/api/v1/cluster/join_codes", map[string]any{}, &jc) != 200 || !strings.HasPrefix(jc.Code, "nkjoin1.") {
		t.Fatalf("join code: %+v", jc)
	}
	joiner := tlsEnv(t, `@ IN SOA box. admin.localhost. ( 2026102801 1s 500ms 300ms 2 )
$SET engine.first-round-delay=0s
oncall  IN CHANNEL log
pager   IN POLICY chain=oncall
erp     IN HTTP http://10.9.9.5/ title="ERP" policy=pager
web     IN TCP 10.9.9.6:443
sw      IN PING 10.9.9.1
`)
	var res struct {
		Node     string   `json:"node"`
		Imported []string `json:"imported"`
		Skipped  string   `json:"skipped"`
	}
	if c := joiner.do("POST", "/api/v1/cluster/join", map[string]any{"code": jc.Code, "node": "bj", "title": "北京", "region": "north", "import": true}, &res); c != 200 {
		t.Fatalf("join: %d", c)
	}
	// "web" exists on the master already, so it comes in prefixed.
	if res.Node != "bj" || strings.Join(res.Imported, ",") != "erp,bj-web,sw" || res.Skipped != "" {
		t.Fatalf("join result: %+v", res)
	}
	mc := master.app.Config().Config
	if n := mc.FindNode("bj"); n == nil || n.Region != "north" || n.Description != "北京" {
		t.Fatalf("node record: %+v", n)
	}
	erp := mc.FindMonitor("erp")
	if erp == nil || !erp.Disabled || erp.Area != "bj" || erp.Policy != "default" || strings.Join(erp.Nodes, ",") != "bj" {
		t.Fatalf("imported monitor: %+v", erp)
	}
	if !strings.Contains(string(master.app.Config().Text), "imported from bj") {
		t.Fatal("imported records should say where they came from")
	}
	if len(joiner.app.Config().Config.Monitors) != 0 {
		t.Fatal("the joined server must drop its own monitors")
	}

	var st app.AgentState
	waitUntil(t, func() bool {
		joiner.do("GET", "/api/v1/cluster/agent", nil, &st)
		return st.Member != nil && st.Status != nil && st.Status.Connected && st.Status.Node == "bj"
	})
	waitUntil(t, func() bool {
		for _, n := range master.nodeViewsForTest() {
			if n.Name == "bj" && n.Online {
				return true
			}
		}
		return false
	})

	// A code works once; a joined server cannot join again before leaving.
	if c := joiner.do("POST", "/api/v1/cluster/join", map[string]any{"code": jc.Code, "node": "bj2"}, nil); c != 409 {
		t.Fatalf("second join while joined: %d", c)
	}
	if joiner.do("DELETE", "/api/v1/cluster/agent", nil, nil) != 204 {
		t.Fatal("leave")
	}
	master.installLicense(license.File{MaxNodes: 4}) // else the node quota refuses first
	if c := joiner.do("POST", "/api/v1/cluster/join", map[string]any{"code": jc.Code, "node": "bj2"}, nil); c != 400 {
		t.Fatalf("reused code: %d", c)
	}
	// A master cannot join someone else.
	var other struct {
		Code string `json:"code"`
	}
	joiner.do("POST", "/api/v1/cluster/join_codes", map[string]any{}, &other)
	if c := master.do("POST", "/api/v1/cluster/join", map[string]any{"code": other.Code, "node": "m2"}, nil); c != 409 {
		t.Fatalf("master joining another cluster: %d", c)
	}
}

func (e *env) nodeViewsForTest() []nodeView { return e.srv.nodeViews() }

// A node using its own token is not rate-limited: only failed tokens count,
// against cluster.join-rate (30 a minute, 10 at once), not the sign-ins.
func TestAgentRequestsCountOnlyFailedTokens(t *testing.T) {
	master := tlsEnv(t, testBind)
	var added struct {
		Token string `json:"token"`
	}
	if c := master.do("POST", "/api/v1/nodes", map[string]any{"name": "bj"}, &added); c != 200 || added.Token == "" {
		t.Fatalf("node: %d", c)
	}
	cl := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 5 * time.Second}
	get := func(token string) int {
		req, _ := http.NewRequest("GET", strings.Replace(master.ts.URL, "http://", "https://", 1)+cluster.StatePath, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for i := range 10 {
		// bj is no standby, so it is refused, but never for its rate.
		if c := get(added.Token); c == http.StatusTooManyRequests {
			t.Fatalf("request %d with a valid token rate-limited", i+1)
		}
	}
	limited := false
	for range 20 {
		limited = limited || get("uka_wrong") == http.StatusTooManyRequests
	}
	if !limited {
		t.Fatal("guessing tokens must be rate-limited")
	}
}

// Cluster requests without a token have a budget of their own: a burst of
// failed node requests from one address does not lock its people out of
// signing in, and the other way round.
func TestClusterRequestsDoNotUseTheSignInBudget(t *testing.T) {
	master := tlsEnv(t, testBind)
	cl := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 5 * time.Second}
	for range 20 {
		req, _ := http.NewRequest("GET", strings.Replace(master.ts.URL, "http://", "https://", 1)+cluster.StatePath, nil)
		req.Header.Set("Authorization", "Bearer uka_wrong")
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if c := master.do("POST", "/api/v1/session", map[string]string{"username": "admin", "password": "wrong-password"}, nil); c != http.StatusUnauthorized {
		t.Fatalf("sign-in after failed node requests: %d, want 401", c)
	}
}

// On a member the shared monitors are read-only, and the site's own ones
// (its gateways, a router in that office) are changed there like on any
// single machine.
func TestMemberChangesItsOwnMonitors(t *testing.T) {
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
	waitUntil(t, func() bool { return b.do("GET", "/api/v1/monitors/web", nil, nil) == 200 })
	if c := b.do("PUT", "/api/v1/cluster/site_local", map[string]any{"text": "printer IN TCP 10.9.9.20:9100\n"}, nil); c != 200 {
		t.Fatalf("site-local configuration: %d", c)
	}
	var d struct {
		Row struct {
			ETag      string `json:"etag"`
			Target    string `json:"target"`
			SiteLocal bool   `json:"site_local"`
		} `json:"row"`
	}
	waitUntil(t, func() bool { return b.do("GET", "/api/v1/monitors/printer", nil, &d) == 200 })
	if !d.Row.SiteLocal {
		t.Fatal("the site's own monitor is not marked")
	}
	rec := map[string]any{"record": map[string]any{"name": "printer", "type": "TCP", "target": "10.9.9.21:9100"}}
	if c := b.do("PUT", "/api/v1/monitors/printer", rec, nil); c != 200 {
		t.Errorf("changing the site's own monitor: %d", c)
	}
	waitUntil(t, func() bool {
		return b.do("GET", "/api/v1/monitors/printer", nil, &d) == 200 && d.Row.Target == "10.9.9.21:9100"
	})
	if c := b.do("DELETE", "/api/v1/monitors/printer", nil, nil); c >= 300 {
		t.Errorf("deleting the site's own monitor: %d", c)
	}
	// The shared ones stay the master's.
	rec = map[string]any{"record": map[string]any{"name": "web", "type": "TCP", "target": "10.9.9.21:9100"}}
	if c := b.do("PUT", "/api/v1/monitors/web", rec, nil); c != 409 {
		t.Errorf("changing a shared monitor on a member: %d, want 409", c)
	}
	if c := b.do("DELETE", "/api/v1/monitors/web", nil, nil); c != 409 {
		t.Errorf("deleting a shared monitor on a member: %d, want 409", c)
	}
}
