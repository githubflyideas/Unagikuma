package server

import (
	"testing"
	"time"
)

func TestTokenLifetimeThroughTheAPI(t *testing.T) {
	admin := newEnv(t, usersBind, nil)
	admin.setup()
	var made struct{ Token string }
	if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": "ci", "scopes": []string{"read"}, "expires_in_days": 30}, &made); c != 200 || made.Token == "" {
		t.Fatalf("create: %d", c)
	}
	var list []struct {
		Name      string
		ExpiresAt *time.Time `json:"expires_at"`
	}
	var env struct {
		Items []struct {
			Name      string
			ExpiresAt *time.Time `json:"expires_at"`
		}
	}
	admin.do("GET", "/api/v1/tokens", nil, &env)
	_ = list
	found := false
	for _, it := range env.Items {
		if it.Name == "ci" {
			found = true
			if it.ExpiresAt == nil || time.Until(*it.ExpiresAt) < 29*24*time.Hour || time.Until(*it.ExpiresAt) > 31*24*time.Hour {
				t.Errorf("expires_at = %v", it.ExpiresAt)
			}
		}
	}
	if !found {
		t.Error("token not listed")
	}
	for _, bad := range []int{-1, 731, 100000} {
		if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": "x", "scopes": []string{"read"}, "expires_in_days": bad}, nil); c != 400 {
			t.Errorf("expires_in_days %d: %d", bad, c)
		}
	}
	if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": "forever", "scopes": []string{"read"}}, nil); c != 200 {
		t.Errorf("a token without a lifetime: %d", c)
	}
}

func TestSessionIdleSetting(t *testing.T) {
	admin := newEnv(t, usersBind, nil)
	admin.setup()
	if d := admin.srv.sessionIdle(); d != 12*time.Hour {
		t.Errorf("default idle = %v", d)
	}
	e := newEnv(t, usersBind+"$SET api.session-idle=30m\n", nil)
	e.setup()
	if d := e.srv.sessionIdle(); d != 30*time.Minute {
		t.Errorf("api.session-idle=30m gave %v", d)
	}
}
