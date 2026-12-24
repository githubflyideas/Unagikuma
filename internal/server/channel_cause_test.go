package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A failed test names its cause; one that reached only some recipients
// names the others.
func TestChannelTestNamesTheCause(t *testing.T) {
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		switch {
		case strings.HasPrefix(r.URL.Path, "/wrong"):
			w.WriteHeader(401)
		case strings.Contains(string(b[:n]), "222"):
			w.WriteHeader(400)
			w.Write([]byte(`{"message":"number not found"}`))
		default:
			w.Write([]byte(`{"id":1}`))
		}
	}))
	defer svc.Close()
	e := newEnv(t, "$FILE revision=2026122401\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\n", nil)
	e.setup()
	var out struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		Cause   string `json:"cause"`
		Partial string `json:"partial"`
	}
	if code := e.do("POST", "/api/v1/channels/test", map[string]any{"name": "g", "kind": "webhook:gotify", "opts": map[string]string{"server": svc.URL + "/wrong", "token": "SECRET-9f3a"}}, &out); code != 200 || out.OK || out.Cause != "credentials" || strings.Contains(out.Error, "9f3a") {
		t.Errorf("wrong key: %d %+v", code, out)
	}
	out.Cause = ""
	if code := e.do("POST", "/api/v1/channels/test", map[string]any{"name": "w", "kind": "webhook:waha", "opts": map[string]string{"server": svc.URL, "to": "111,222,333"}}, &out); code != 200 || !out.OK || out.Cause != "" || !strings.HasPrefix(out.Partial, "1 of 3 ") {
		t.Errorf("three recipients: %d %+v", code, out)
	}
}

// A channel of a service that has ended is listed with the reason. It can be
// deleted; it cannot be made or saved again, and it is not on offer.
func TestRetiredChannelInTheConsole(t *testing.T) {
	e := newEnv(t, "$FILE revision=2026122401\nold IN CHANNEL webhook preset=opsgenie api-key=k\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc,old\n", nil)
	e.setup()
	var list struct {
		Items []struct {
			Name, Kind, Retired string
		}
	}
	if code := e.do("GET", "/api/v1/channels", nil, &list); code != 200 || len(list.Items) != 2 {
		t.Fatalf("%d %+v", code, list)
	}
	for _, c := range list.Items {
		if (c.Name == "old") != strings.Contains(c.Retired, "Jira Service Management") {
			t.Errorf("%s: retired %q", c.Name, c.Retired)
		}
	}
	var kinds struct{ Items []struct{ Kind string } }
	e.do("GET", "/api/v1/channel_kinds", nil, &kinds)
	for _, k := range kinds.Items {
		if k.Kind == "webhook:opsgenie" || k.Kind == "webhook:lunasea" {
			t.Errorf("%s is on offer", k.Kind)
		}
	}
	var r refusal
	if code := e.do("POST", "/api/v1/channels", map[string]any{"name": "new", "kind": "webhook:lunasea", "opts": map[string]string{"to": "user/x"}}, &r); code != 400 || !strings.Contains(r.Message, "no longer supported") {
		t.Errorf("a new one: %d %+v", code, r)
	}
	// Another channel can still be saved beside it.
	if code := e.do("POST", "/api/v1/channels", map[string]any{"name": "push", "kind": "webhook:ntfy", "opts": map[string]string{"topic": "a"}}, nil); code != 200 {
		t.Errorf("another channel: %d", code)
	}
	if code := e.do("PUT", "/api/v1/alert_channels", map[string]any{"channels": []string{"push"}, "mode": "fallback"}, nil); code != 200 {
		t.Errorf("taking it out of the alert channels: %d", code)
	}
	if code := e.do("DELETE", "/api/v1/channels/old", nil, nil); code != 204 {
		t.Errorf("deleting it: %d", code)
	}
}
