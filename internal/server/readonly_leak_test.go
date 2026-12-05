package server

import (
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/probe"
)

// TestReadOnlyCallersSeeNoCredentials: a viewer, an operator and read and
// write tokens read a monitor, the configuration and its diff without any
// password or token: not in a request body, not in a channel's address, not
// in the bytes a check sent.
func TestReadOnlyCallersSeeNoCredentials(t *testing.T) {
	conf := usersBind +
		"slack IN CHANNEL slack url=https://hooks.slack.com/services/T0/B0/SLACKSEKRET\n" +
		`api IN HTTP https://api.example.com/500?access_token=URLSEKRET method=POST body={"password":"BODYSEKRET"} header.X-Key=HDRSEKRET group=ops` + "\n"
	admin := newEnv(t, conf, nil)
	admin.setup()
	for _, role := range []string{"operator", "viewer"} {
		admin.do("POST", "/api/v1/users", map[string]any{"username": role, "password": "secret123", "role": role, "groups": []string{"ops"}}, nil)
	}
	req := "POST /500?access_token=URLSEKRET HTTP/1.1\r\nHost: api.example.com\r\nX-Key: HDRSEKRET\r\n\r\n{\"password\":\"BODYSEKRET\"}"
	admin.app.Store().Evidence("api", "local", time.Now(), probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonHTTPStatus,
		Evidence: &probe.Evidence{Peer: "203.0.113.1:443", Request: []byte(req), Response: []byte("HTTP/1.1 500 x\r\n\r\n"),
			Decoded: []probe.Field{{Name: "url", Value: "https://api.example.com/500?access_token=URLSEKRET"}}}})
	admin.app.Store().Flush()

	secrets := []string{"SLACKSEKRET", "URLSEKRET", "BODYSEKRET", "HDRSEKRET"}
	leaks := func(who string, c *env, hdr ...string) {
		t.Helper()
		for _, path := range []string{"/api/v1/monitors/api", "/api/v1/config", "/api/v1/config/diff?from=current&to=current"} {
			var raw map[string]any
			c.do("GET", path, nil, &raw, hdr...)
			s := flatten(raw)
			for _, sec := range secrets {
				if strings.Contains(s, sec) {
					t.Errorf("%s reads %s in %s", who, sec, path)
				}
			}
		}
	}
	// The administrator sees everything, as before.
	var d map[string]any
	admin.do("GET", "/api/v1/monitors/api", nil, &d)
	if !strings.Contains(flatten(d), "BODYSEKRET") || !strings.Contains(flatten(d), "POST /500?access_token=URLSEKRET") {
		t.Fatalf("administrator should see the body: %v", d["opts"])
	}
	leaks("operator", admin.loginAs("operator", "secret123"))
	leaks("viewer", admin.loginAs("viewer", "secret123"))
	for _, scope := range []string{"read", "write"} {
		var tok struct{ Token string }
		if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": scope, "scopes": []string{scope}}, &tok); c != 200 {
			t.Fatalf("token %s: %d", scope, c)
		}
		leaks(scope+" token", &env{t: t, ts: admin.ts, c: &http.Client{Timeout: 10 * time.Second}}, "Authorization", "Bearer "+tok.Token)
	}
}

// flatten renders a decoded reply as text, with hex-encoded bytes decoded too.
func flatten(v any) string {
	var b strings.Builder
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				b.WriteString(k + " ")
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case string:
			b.WriteString(x + " ")
			if h, err := hex.DecodeString(x); err == nil {
				b.Write(h)
				b.WriteString(" ")
			}
		}
	}
	walk(v)
	return b.String()
}
