package server

import (
	"net/http"
	"testing"
)

// bearer is an env that sends one API token.
type bearer struct {
	*env
	tok string
}

func (b bearer) do(method, path string, body, out any) int {
	return b.env.do(method, path, body, out, "Authorization", "Bearer "+b.tok)
}

func (b bearer) names(path, field string) []string {
	b.t.Helper()
	var out struct{ Items []map[string]any }
	if c := b.do("GET", path, nil, &out); c != 200 {
		b.t.Fatalf("GET %s: %d", path, c)
	}
	var ns []string
	for _, it := range out.Items {
		if v, ok := it[field].(string); ok {
			ns = append(ns, v)
		}
	}
	return ns
}

// A token limited to groups sees and changes only what an account in those
// groups would; the rest answers as if it did not exist.
func TestTokenLimitedToGroups(t *testing.T) {
	admin, _, _, _ := isolationEnv(t)
	mk := func(scopes []string, groups []string) bearer {
		t.Helper()
		var tok struct{ Token string }
		if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": "t", "scopes": scopes, "groups": groups}, &tok); c != 200 {
			t.Fatalf("create token %v %v: %d", scopes, groups, c)
		}
		return bearer{&env{t: t, app: admin.app, srv: admin.srv, ts: admin.ts, c: &http.Client{}}, tok.Token}
	}
	if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": "t", "scopes": []string{"admin"}, "groups": []string{"web"}}, nil); c != 400 {
		t.Fatalf("an admin token limited to groups: %d", c)
	}

	read, write, all := mk([]string{"read"}, []string{"web"}), mk([]string{"write"}, []string{"web"}), mk([]string{"read"}, nil)
	if got := read.names("/api/v1/monitors", "name"); !same(got, "shop") {
		t.Fatalf("a web token lists %v", got)
	}
	if got := all.names("/api/v1/monitors", "name"); !same(got, "gw", "shop", "pg", "pushy") {
		t.Fatalf("a token with no groups lists %v", got)
	}
	if c := read.do("GET", "/api/v1/monitors/pg", nil, nil); c != 404 {
		t.Fatalf("a monitor of another group: %d", c)
	}
	// What the group view holds back: global figures, settings, the live stream.
	for _, path := range []string{"/metrics", "/api/v1/tokens", "/api/v1/users", "/api/v1/channels"} {
		if c := read.do("GET", path, nil, nil); c != 403 {
			t.Errorf("GET %s with a group-limited token: %d", path, c)
		}
	}
	// Reading token cannot change; the write token changes only its group.
	if c := read.do("POST", "/api/v1/monitors/shop/pause", nil, nil); c != 403 {
		t.Errorf("a read token paused a monitor: %d", c)
	}
	if c := write.do("POST", "/api/v1/monitors/pg/pause", nil, nil); c != 404 {
		t.Errorf("a web token reached a db monitor: %d", c)
	}
	var list struct{ Items []map[string]any }
	if c := admin.do("GET", "/api/v1/tokens", nil, &list); c != 200 || len(list.Items) == 0 {
		t.Fatalf("tokens: %d %v", c, list)
	}
	found := false
	for _, it := range list.Items {
		if g, _ := it["groups"].([]any); len(g) == 1 && g[0] == "web" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the token list does not show the groups: %v", list.Items)
	}
}
