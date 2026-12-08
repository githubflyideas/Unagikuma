package server

import (
	"strings"
	"testing"
)

// Address forms at the door: impossible and ambiguous forms are
// refused with the plain form suggested where there is one;
// legitimate special forms are accepted as written.
func TestMonitorCreateAddressClasses(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	create := func(name, typ, target string) (int, map[string]any) {
		var out map[string]any
		code := e.do("POST", "/api/v1/monitors", map[string]any{
			"record": map[string]any{"name": name, "type": typ, "target": target}}, &out)
		return code, out
	}
	for _, c := range []struct{ name, typ, target, want string }{
		{"bad1", "PING", "10.0.0.256", "is not a valid IP address or host name"},
		{"bad2", "TCP", "010.0.0.1:22", "write 10.0.0.1"},
		{"bad3", "HTTP", "https://127.1/", "write 127.0.0.1"},
		{"bad4", "PING", "2130706433", "write 127.0.0.1"},
	} {
		code, out := create(c.name, c.typ, c.target)
		if code != 400 || out["code"] != CodeInvalid ||
			!strings.Contains(out["message"].(string), c.want) {
			t.Errorf("create %s %s: %d %v, want 400 naming %q", c.typ, c.target, code, out, c.want)
		}
	}
	for _, c := range []struct{ name, typ, target string }{
		{"nas1", "PING", "nas"},
		{"mdns", "PING", "printer.local"},
		{"dot", "HTTP", "https://example.com./"},
		{"under", "PING", "_dmarc.example.com"},
		{"zone", "TCP", "[fe80::1%eth0]:22"},
	} {
		if code, out := create(c.name, c.typ, c.target); code != 200 && code != 201 {
			t.Errorf("create %s %s: %d %v, want accepted", c.typ, c.target, code, out)
		}
	}
}

// A legacy address already in the file does not block editing the
// monitor; changing the target to another bad form is refused.
func TestMonitorUpdateLegacyAddress(t *testing.T) {
	src := testBind + "legacy IN PING 10.0.0.256 title=\"Old\"\n"
	e := newEnv(t, src, nil)
	e.setup()
	var out map[string]any
	code := e.do("PUT", "/api/v1/monitors/legacy", map[string]any{
		"record": map[string]any{"type": "PING", "target": "10.0.0.256",
			"opts": map[string]any{"title": "Renamed"}}}, &out)
	if code != 200 {
		t.Fatalf("edit keeping legacy target: %d %v", code, out)
	}
	code = e.do("PUT", "/api/v1/monitors/legacy", map[string]any{
		"record": map[string]any{"type": "PING", "target": "127.1"}}, &out)
	if code != 400 || !strings.Contains(out["message"].(string), "write 127.0.0.1") {
		t.Fatalf("edit to ambiguous target: %d %v", code, out)
	}
	code = e.do("PUT", "/api/v1/monitors/legacy", map[string]any{
		"record": map[string]any{"type": "PING", "target": "127.0.0.1"}}, &out)
	if code != 200 {
		t.Fatalf("edit to plain target: %d %v", code, out)
	}
}
