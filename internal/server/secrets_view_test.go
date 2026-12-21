package server

import "testing"

// TestMonitorSecretsAreForAdministrators: a viewer or an operator reads a
// monitor with its passwords hidden, and saving it that way keeps them.
func TestMonitorSecretsAreForAdministrators(t *testing.T) {
	admin := newEnv(t, usersBind+"vault IN HTTP http://u:URLPW@h.example/ basic=u:SECRETPW group=ops\n", nil)
	admin.setup()
	admin.register()
	for _, role := range []string{"operator", "viewer"} {
		admin.do("POST", "/api/v1/users", map[string]any{"username": role, "password": "secret123", "role": role, "groups": []string{"ops"}}, nil)
	}
	opts := func(c *env) map[string]any {
		var d struct {
			Opts   map[string]any `json:"opts"`
			Record struct{ Text string }
		}
		c.do("GET", "/api/v1/monitors/vault", nil, &d)
		return map[string]any{"basic": d.Opts["basic"], "text": d.Record.Text}
	}
	if got := opts(admin)["basic"]; got != "u:SECRETPW" {
		t.Fatalf("admin sees %v", got)
	}
	ops := admin.loginAs("operator", "secret123")
	for _, c := range []*env{ops, admin.loginAs("viewer", "secret123")} {
		got := opts(c)
		if got["basic"] != "***" || containsAny(got["text"].(string), "SECRETPW", "URLPW") {
			t.Fatalf("hidden from a non-administrator: %v", got)
		}
	}
	// The operator saves the record as it saw it: the stored password stays.
	if c := ops.do("PUT", "/api/v1/monitors/vault", map[string]any{"record": map[string]any{"type": "HTTP", "target": "http://***@h.example/",
		"opts": map[string]string{"basic": "***", "group": "ops", "title": "Vault"}}}, nil); c != 200 {
		t.Fatalf("operator save: %d", c)
	}
	if got := opts(admin)["basic"]; got != "u:SECRETPW" {
		t.Fatalf("after the operator's save: %v", got)
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
	}
	return false
}
