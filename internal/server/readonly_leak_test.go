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
// in the bytes a check exchanged, and not through a validation diff. A
// caller who cannot change a push monitor does not read its push address
// either: that address is a credential of its own.
func TestReadOnlyCallersSeeNoCredentials(t *testing.T) {
	conf := usersBind +
		"slack IN CHANNEL slack url=https://hooks.slack.com/services/T0/B0/SLACKSEKRET\n" +
		`api IN HTTP https://api.example.com/500?access_token=URLSEKRET method=POST body={"password":"BODYSEKRET"} header.X-Key=HDRSEKRET group=ops` + "\n" +
		"backup IN PUSH period=1h group=ops\n"
	admin := newEnv(t, conf, nil)
	admin.setup()
	admin.register()
	for _, role := range []string{"operator", "viewer"} {
		admin.do("POST", "/api/v1/users", map[string]any{"username": role, "password": "secret123", "role": role, "groups": []string{"ops"}}, nil)
	}
	req := "POST /500?access_token=URLSEKRET HTTP/1.1\r\nHost: api.example.com\r\nX-Key: HDRSEKRET\r\n\r\n{\"password\":\"BODYSEKRET\"}"
	admin.app.Store().Evidence("api", "local", time.Now(), probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonHTTPStatus,
		Detail: "failed for https://api.example.com/500?access_token=URLSEKRET",
		Evidence: &probe.Evidence{Peer: "https://api.example.com/500?access_token=URLSEKRET", Request: []byte(req),
			Response: []byte("HTTP/1.1 500 x\r\nLocation: /next?access_token=RESPSEKRET\r\n\r\n{\"password\":\"RESPSEKRET\"}"),
			Decoded:  []probe.Field{{Name: "url", Value: "https://api.example.com/500?access_token=URLSEKRET"}}}})
	admin.app.Store().Flush()

	secrets := []string{"SLACKSEKRET", "URLSEKRET", "BODYSEKRET", "HDRSEKRET", "RESPSEKRET"}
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
		var raw map[string]any
		c.do("POST", "/api/v1/config/validate", map[string]string{"text": usersBind}, &raw, hdr...)
		s := flatten(raw)
		for _, sec := range secrets {
			if strings.Contains(s, sec) {
				t.Errorf("%s reads %s in POST /api/v1/config/validate", who, sec)
			}
		}
	}
	// The administrator sees everything, as before.
	var d map[string]any
	admin.do("GET", "/api/v1/monitors/api", nil, &d)
	if !strings.Contains(flatten(d), "BODYSEKRET") || !strings.Contains(flatten(d), "POST /500?access_token=URLSEKRET") || !strings.Contains(flatten(d), "RESPSEKRET") {
		t.Fatalf("administrator should see the body: %v", d["opts"])
	}
	operator := admin.loginAs("operator", "secret123")
	viewer := admin.loginAs("viewer", "secret123")
	leaks("operator", operator)
	leaks("viewer", viewer)
	tokens := map[string]string{}
	for _, scope := range []string{"read", "write"} {
		var tok struct{ Token string }
		if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": scope, "scopes": []string{scope}}, &tok); c != 200 {
			t.Fatalf("token %s: %d", scope, c)
		}
		tokens[scope] = tok.Token
		leaks(scope+" token", &env{t: t, ts: admin.ts, c: &http.Client{Timeout: 10 * time.Second}}, "Authorization", "Bearer "+tok.Token)
	}

	// The push address: the administrator and callers who may change the
	// monitor read it; a viewer and a read token do not.
	var push struct{ Token, Path string }
	if c := admin.do("GET", "/api/v1/monitors/backup/push", nil, &push); c != 200 || push.Token == "" {
		t.Fatalf("administrator push address: %d", c)
	}
	for who, c := range map[string]*env{"operator": operator} {
		var got struct{ Token, Path string }
		if code := c.do("GET", "/api/v1/monitors/backup/push", nil, &got); code != 200 || got.Token != push.Token {
			t.Errorf("%s push address: %d", who, code)
		}
	}
	anon := &env{t: t, ts: admin.ts, c: &http.Client{Timeout: 10 * time.Second}}
	var got struct{ Token, Path string }
	if code := anon.do("GET", "/api/v1/monitors/backup/push", nil, &got, "Authorization", "Bearer "+tokens["write"]); code != 200 || got.Token != push.Token {
		t.Errorf("write token push address: %d", code)
	}
	var adm struct{ Token string }
	if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": "adm", "scopes": []string{"admin"}}, &adm); c != 200 {
		t.Fatalf("admin token: %d", c)
	}
	tokens["admin"] = adm.Token
	// An administrator's own token reads it too: admin covers every scope.
	if code := anon.do("GET", "/api/v1/monitors/backup/push", nil, &got, "Authorization", "Bearer "+tokens["admin"]); code != 200 || got.Token != push.Token {
		t.Errorf("admin token push address: %d", code)
	}
	for who, c := range map[string]*env{"viewer": viewer} {
		var raw map[string]any
		if code := c.do("GET", "/api/v1/monitors/backup/push", nil, &raw); code != http.StatusForbidden || strings.Contains(flatten(raw), push.Token) {
			t.Errorf("%s push address: %d %v", who, code, raw)
		}
	}
	var raw map[string]any
	if code := anon.do("GET", "/api/v1/monitors/backup/push", nil, &raw, "Authorization", "Bearer "+tokens["read"]); code != http.StatusForbidden || strings.Contains(flatten(raw), push.Token) {
		t.Errorf("read token push address: %d %v", code, raw)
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
