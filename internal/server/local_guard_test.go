package server

import "testing"

// A non-administrator may not save a check aimed at this machine itself
// or at a cloud metadata address, nor lift the metadata guard; checks
// aimed at the local network stay theirs to add, as do pauses, deletes
// and timing or title edits of an administrator's own local check.
func TestOperatorCannotSaveLocalChecks(t *testing.T) {
	admin := newEnv(t, usersBind+
		"self IN HTTP http://127.0.0.1:8518/health group=ops\n"+
		"lan IN HTTP http://192.168.1.10/ group=ops\n", nil)
	admin.setup()
	admin.register()
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "ops", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil); c != 200 {
		t.Fatalf("create operator: %d", c)
	}
	ops := admin.loginAs("ops", "secret123")
	rec := func(name, typ, target string, opts map[string]string) map[string]any {
		if opts == nil {
			opts = map[string]string{}
		}
		opts["group"] = "ops"
		return map[string]any{"record": map[string]any{"name": name, "type": typ, "target": target, "opts": opts}}
	}
	for name, r := range map[string]map[string]any{
		"loopback":            rec("a1", "HTTP", "http://127.0.0.1:8518/", nil),
		"unspecified":         rec("a2", "TCP", "0.0.0.0:22", nil),
		"localhost name":      rec("a3", "HTTP", "http://localhost:8518/", nil),
		"localhost subdomain": rec("a4", "PING", "x.localhost", nil),
		"ipv6 loopback":       rec("a5", "TCP", "[::1]:22", nil),
		"metadata":            rec("a6", "HTTP", "http://169.254.169.254/latest/meta-data/", nil),
		"metadata allowed":    rec("a7", "HTTP", "http://169.254.169.254/", map[string]string{"allow-metadata": "yes"}),
		"guard lifted":        rec("a8", "HTTP", "http://192.0.2.1/", map[string]string{"allow-metadata": "yes"}),
		"local proxy":         rec("a9", "HTTP", "http://192.0.2.1/", map[string]string{"proxy": "http://127.0.0.1:3128"}),
		"docker socket":       rec("a10", "DOCKER", "web", nil),
		"local rdap":          rec("a11", "DOMAIN", "example.com", map[string]string{"rdap": "http://127.0.0.1:8080/"}),
		"local whois":         rec("a12", "DOMAIN", "example.com", map[string]string{"whois": "127.0.0.1"}),
	} {
		var er struct {
			Code string `json:"code"`
		}
		if c := ops.do("POST", "/api/v1/monitors", r, &er); c != 403 || er.Code == "" {
			t.Errorf("%s: operator save answered %d code %q, want 403 with a code", name, c, er.Code)
		}
	}
	// The local network is the operator's job.
	if c := ops.do("POST", "/api/v1/monitors", rec("gw", "PING", "192.168.1.1", nil), nil); c != 200 {
		t.Errorf("operator LAN add: %d", c)
	}
	if c := ops.do("POST", "/api/v1/monitors", rec("nas", "HTTP", "http://10.0.0.5/", map[string]string{"allow-metadata": "no"}), nil); c != 200 {
		t.Errorf("operator LAN add with the guard left on: %d", c)
	}
	// Moving an existing check onto this machine is refused too.
	if c := ops.do("PUT", "/api/v1/monitors/lan", rec("lan", "HTTP", "http://127.0.0.1:8518/", nil), nil); c != 403 {
		t.Errorf("operator moved a check onto this machine: %d", c)
	}
	// The administrator's own local check: title and timing edits, pause
	// and delete stay the operator's; changing what it sends does not.
	edit := rec("self", "HTTP", "http://127.0.0.1:8518/health", map[string]string{"title": "Self"})
	edit["record"].(map[string]any)["interval"] = "2m"
	if c := ops.do("PUT", "/api/v1/monitors/self", edit, nil); c != 200 {
		t.Errorf("operator title/timing edit of a local check: %d", c)
	}
	if c := ops.do("PUT", "/api/v1/monitors/self", rec("self", "HTTP", "http://127.0.0.1:8518/admin", nil), nil); c != 403 {
		t.Errorf("operator changed the path of a local check: %d", c)
	}
	if c := ops.do("PUT", "/api/v1/monitors/self", rec("self", "HTTP", "http://127.0.0.1:8518/health", map[string]string{"method": "POST", "body": "x=1"}), nil); c != 403 {
		t.Errorf("operator changed what a local check sends: %d", c)
	}
	if c := ops.do("POST", "/api/v1/monitors/self/pause", map[string]any{"paused": true}, nil); c != 200 {
		t.Errorf("operator pause of a local check: %d", c)
	}
	// A test run is refused the same ways.
	for name, r := range map[string]map[string]any{
		"docker":      rec("p", "DOCKER", "web", nil),
		"local proxy": rec("p", "HTTP", "http://192.0.2.1/", map[string]string{"proxy": "http://127.0.0.1:3128"}),
		"metadata":    rec("p", "HTTP", "http://169.254.169.254/", nil),
	} {
		if c := ops.do("POST", "/api/v1/probe", r, nil); c != 403 {
			t.Errorf("operator test %s: %d", name, c)
		}
	}
	// The administrator keeps every one of these.
	if c := admin.do("POST", "/api/v1/monitors", rec("self2", "HTTP", "http://localhost:8518/", nil), nil); c != 200 {
		t.Errorf("admin localhost add: %d", c)
	}
	if c := admin.do("POST", "/api/v1/monitors", rec("meta", "HTTP", "http://169.254.169.254/", map[string]string{"allow-metadata": "yes"}), nil); c != 200 {
		t.Errorf("admin metadata add: %d", c)
	}
	if c := ops.do("DELETE", "/api/v1/monitors/self", nil, nil); c != 204 {
		t.Errorf("operator delete of a local check: %d", c)
	}
}
