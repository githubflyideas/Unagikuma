package server

import (
	"strings"
	"testing"
)

// Branding is free: the status page footer line can be changed
// unregistered, and stays changeable registered.
func TestStatusSupportFooter(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	if c := e.do("PUT", "/api/v1/status_support", map[string]string{"text": "Support: ops@example.com"}, nil); c != 200 {
		t.Fatalf("unregistered: footer not changed: %d", c)
	}
	var sup struct {
		Text    string
		Allowed bool
	}
	if c := e.do("GET", "/api/v1/status_support", nil, &sup); c != 200 || !sup.Allowed || sup.Text != "Support: ops@example.com" {
		t.Fatalf("unregistered support surface: %d %+v", c, sup)
	}
	e.register()
	if c := e.do("PUT", "/api/v1/status_support", map[string]string{"text": strings.Repeat("x", 121)}, nil); c != 400 {
		t.Fatalf("too long: %d", c)
	}
	if c := e.do("PUT", "/api/v1/status_support", map[string]string{"text": "Support: ops@example.com"}, nil); c != 200 {
		t.Fatalf("save: %d", c)
	}
	var pub struct{ Support string }
	if c := e.do("GET", "/api/v1/status/main", nil, &pub); c != 200 || pub.Support != "Support: ops@example.com" {
		t.Fatalf("public: %d %+v", c, pub)
	}
}
