package server

import "testing"

// In repair mode /healthz stays 200 (the UI must stay up to fix the file)
// but does not say ok: nothing is monitored.
func TestHealthzSaysRepair(t *testing.T) {
	e := newEnv(t, "@ IN SOA unagikuma. admin.localhost. ( 2026102301 1s 500ms 300ms 2 )\nweb IN BOGUS http://192.168.1.10/\n", nil)
	var out map[string]any
	if code := e.do("GET", "/healthz", nil, &out); code != 200 || out["status"] != "repair" {
		t.Fatalf("healthz in repair mode: %d %v", code, out)
	}
}
