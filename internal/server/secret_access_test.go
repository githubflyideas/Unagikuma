package server

import (
	"strings"
	"testing"
)

// An operator cannot point a check at a server of their own with a
// secret in it, nor move an administrator's check that uses one; they
// can still pause and delete it.
func TestOperatorCannotUseSecrets(t *testing.T) {
	admin := newEnv(t, testBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("PUT", "/api/v1/secrets/token", map[string]string{"value": "s3cr3t-value"}, nil); c != 204 {
		t.Fatalf("secret: %d", c)
	}
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "op", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil); c != 200 {
		t.Fatalf("user: %d", c)
	}
	mon := func(name, url string) map[string]any {
		return map[string]any{"record": map[string]any{"name": name, "type": "HTTP", "target": url,
			"opts": map[string]string{"header": "Authorization: Bearer ${secret:token}", "group": "ops"}}}
	}
	if c := admin.do("POST", "/api/v1/monitors", mon("api", "http://192.168.1.50/health"), nil); c != 200 {
		t.Fatalf("admin add: %d", c)
	}
	op := admin.loginAs("op", "secret123")
	if c := op.do("POST", "/api/v1/monitors", mon("steal", "http://203.0.113.9/"), nil); c != 403 {
		t.Fatalf("operator added a check that sends a secret: %d", c)
	}
	if c := op.do("PUT", "/api/v1/monitors/api", mon("api", "http://203.0.113.9/"), nil); c != 403 {
		t.Fatalf("operator moved a check that sends a secret: %d", c)
	}
	if c := op.do("POST", "/api/v1/monitors/api/pause", map[string]any{"paused": true}, nil); c != 200 {
		t.Fatalf("operator pause: %d", c)
	}
	// Other checks stay theirs to add.
	var er struct {
		Error, Code, Message string
		Message2             string `json:"error"`
	}
	c := op.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": "plain", "type": "HTTP", "target": "http://192.168.1.51/"}}, &er)
	if c != 200 {
		t.Fatalf("operator plain add: %d %+v", c, er)
	}
	if c := op.do("DELETE", "/api/v1/monitors/api", nil, nil); c != 204 {
		t.Fatalf("operator delete: %d", c)
	}
}

// A check that runs an SQL query acts with the administrator's database
// account: operators cannot add one.
func TestOperatorCannotAddQueries(t *testing.T) {
	admin := newEnv(t, testBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "op", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil); c != 200 {
		t.Fatalf("user: %d", c)
	}
	op := admin.loginAs("op", "secret123")
	rec := map[string]any{"record": map[string]any{"name": "dbq", "type": "POSTGRES", "target": "192.168.1.30:5432",
		"opts": map[string]string{"user": "mon", "password": "plainpassword", "query": "SELECT count(*) FROM jobs"}}}
	if c := op.do("POST", "/api/v1/monitors", rec, nil); c != 403 {
		t.Fatalf("operator added a query check: %d", c)
	}
	if c := admin.do("POST", "/api/v1/monitors", rec, nil); c != 200 {
		t.Fatalf("administrator: %d", c)
	}
}

// A $DEFAULT gives the monitors under it its options: an operator cannot
// get a secret sent by writing it there instead of on the record, nor
// redirect an administrator's check through a $DEFAULT above it.
func TestOperatorCannotUseSecretsThroughDefault(t *testing.T) {
	admin := newEnv(t, testBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("PUT", "/api/v1/secrets/token", map[string]string{"value": "s3cr3t-value"}, nil); c != 204 {
		t.Fatalf("secret: %d", c)
	}
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "op", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil); c != 200 {
		t.Fatalf("user: %d", c)
	}
	op := admin.loginAs("op", "secret123")
	var cfg struct{ Text string }
	admin.do("GET", "/api/v1/config", nil, &cfg)
	steal := cfg.Text + "$DEFAULT header=\"Authorization: Bearer ${secret:token}\"\nsteal IN HTTP http://203.0.113.9/ group=ops\n$DEFAULT\n"
	if c := op.do("PUT", "/api/v1/config", map[string]any{"text": steal}, nil); c != 403 {
		t.Fatalf("operator sent a secret through $DEFAULT: %d", c)
	}
	// The administrator's check under such a $DEFAULT …
	withDef := cfg.Text + "$DEFAULT header=\"Authorization: Bearer ${secret:token}\"\napi IN HTTP http://192.168.1.50/health group=ops\n$DEFAULT\n"
	if c := admin.do("PUT", "/api/v1/config", map[string]any{"text": withDef}, nil); c != 200 {
		t.Fatalf("admin: %d", c)
	}
	admin.do("GET", "/api/v1/config", nil, &cfg)
	// … cannot be sent elsewhere by a $DEFAULT the operator adds above it.
	moved := strings.Replace(cfg.Text, "$DEFAULT header=", "$DEFAULT proxy=http://203.0.113.9:3128 header=", 1)
	if moved == cfg.Text {
		t.Fatal("test text not changed")
	}
	if c := op.do("PUT", "/api/v1/config", map[string]any{"text": moved}, nil); c != 403 {
		t.Fatalf("operator redirected a check through $DEFAULT: %d", c)
	}
	// Other work on a monitor in their group stays the operator's
	// (the raw configuration stays with administrators).
	if c := op.do("POST", "/api/v1/monitors/api/pause", map[string]any{"paused": true}, nil); c != 200 {
		t.Fatalf("operator pause: %d", c)
	}
}

// What acts in a service with an account the administrator saved, or writes
// into it, is an administrator's to set: as a type of its own and as proto=
// of a TCP check. The same check without it is anyone's.
func TestAdminOnlyOptions(t *testing.T) {
	admin := newEnv(t, testBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "op", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil); c != 200 {
		t.Fatalf("user: %d", c)
	}
	op := admin.loginAs("op", "secret123")
	add := func(name, typ, target string, opts map[string]string) int {
		return op.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": name, "type": typ, "target": target, "opts": opts}}, nil)
	}
	account := func(kv ...string) map[string]string {
		o := map[string]string{"user": "mon", "password": "plainpassword", "group": "ops"}
		for i := 0; i < len(kv); i += 2 {
			o[kv[i]] = kv[i+1]
		}
		return o
	}
	for typ, asks := range map[string][]map[string]string{
		"POSTGRES": {account("query", "SELECT 1")}, "MYSQL": {account("query", "SELECT 1")}, "MSSQL": {account("query", "SELECT 1")},
		"ORACLE":  {account("query", "SELECT 1 FROM DUAL")},
		"MONGODB": {account("collection", "c", "database", "d"), account("command", `{"dbStats":1}`)},
		"AMQP":    {account("roundtrip", "yes")},
		"KAFKA":   {account("topic", "t", "roundtrip", "yes"), account("topic", "t", "roundtrip", "yes", "message", "x")},
		"MQTT":    {account("topic", "t", "roundtrip", "yes")},
	} {
		for i, o := range asks {
			if c := add("a", typ, "10.0.0.9", o); c != 403 {
				t.Errorf("%s %d: an operator got %d, want 403", typ, i, c)
			}
			o["proto"] = strings.ToLower(typ)
			if c := add("a", "TCP", "10.0.0.9:9999", o); c != 403 {
				t.Errorf("TCP proto=%s %d: an operator got %d, want 403", o["proto"], i, c)
			}
		}
		name := "b-" + strings.ToLower(typ)
		if c := add(name, typ, "10.0.0.9", account()); c != 200 {
			t.Errorf("%s: an operator got %d for a plain login", typ, c)
		}
	}
}

// What an operator may not save, the operator may not run once with "test
// now" either: an SQL query, a read of a collection, a message written
// into a broker.
func TestOperatorCannotTestAdminOnlyOptions(t *testing.T) {
	admin := newEnv(t, testBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "op", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil); c != 200 {
		t.Fatalf("user: %d", c)
	}
	op := admin.loginAs("op", "secret123")
	probe := func(typ string, opts map[string]string) int {
		o := map[string]string{"user": "mon", "password": "plainpassword", "group": "ops", "timeout": "1s"}
		for k, v := range opts {
			o[k] = v
		}
		return op.do("POST", "/api/v1/probe", map[string]any{"record": map[string]any{"name": "t", "type": typ, "target": "192.0.2.1", "opts": o}}, nil)
	}
	for typ, o := range map[string]map[string]string{
		"POSTGRES": {"query": "SELECT 1"},
		"MSSQL":    {"query": "SELECT 1"},
		"MONGODB":  {"command": `{"dbStats":1}`},
		"KAFKA":    {"topic": "t", "roundtrip": "yes"},
		"MQTT":     {"topic": "t", "roundtrip": "yes"},
		"AMQP":     {"roundtrip": "yes"},
	} {
		if c := probe(typ, o); c != 403 {
			t.Errorf("%s %v: an operator's test got %d, want 403", typ, o, c)
		}
	}
	if c := probe("POSTGRES", nil); c == 403 {
		t.Errorf("a plain login test was refused")
	}
}

// A monitor of the site's own configuration is edited through the same
// form, without the shared file: a caller who is not an administrator (an
// API token with write, which no group limits) may not make it run a
// query, aim at this machine, use a secret or write into a broker there.
func TestNonAdminEditOfSiteLocalMonitor(t *testing.T) {
	admin := newEnv(t, testBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("PUT", "/api/v1/cluster/site_local", map[string]any{"text": "printer IN TCP 192.0.2.20:9100\n"}, nil); c != 200 {
		t.Fatalf("site-local configuration: %d", c)
	}
	if c := admin.do("PUT", "/api/v1/secrets/db", map[string]string{"value": "top-secret-val"}, nil); c != 204 {
		t.Fatalf("secret: %d", c)
	}
	var tok struct{ Token string }
	if c := admin.do("POST", "/api/v1/tokens", map[string]any{"name": "w", "scopes": []string{"read", "write"}}, &tok); c != 200 {
		t.Fatalf("token: %d", c)
	}
	op := bearer{admin, tok.Token}
	waitUntil(t, func() bool { return op.do("GET", "/api/v1/monitors/printer", nil, nil) == 200 })
	edit := func(typ, target string, opts map[string]string) int {
		return op.do("PUT", "/api/v1/monitors/printer", map[string]any{"record": map[string]any{"name": "printer", "type": typ, "target": target, "opts": opts}}, nil)
	}
	for _, tc := range []struct {
		typ, target string
		opts        map[string]string
	}{
		{"POSTGRES", "192.0.2.20", map[string]string{"user": "mon", "password": "plainpassword", "query": "SELECT 1"}},
		{"KAFKA", "192.0.2.20", map[string]string{"topic": "t", "roundtrip": "yes"}},
		{"POSTGRES", "192.0.2.20", map[string]string{"user": "mon", "password": "${secret:db}"}},
		{"TCP", "127.0.0.1:9100", nil},
		{"TCP", "192.0.2.20:9100", map[string]string{"allow-metadata": "yes"}},
	} {
		if c := edit(tc.typ, tc.target, tc.opts); c != 403 {
			t.Errorf("%s %s %v: a write token got %d, want 403", tc.typ, tc.target, tc.opts, c)
		}
	}
	if !strings.Contains(admin.app.SiteLocal(), "192.0.2.20:9100") || strings.Contains(admin.app.SiteLocal(), "query") {
		t.Fatalf("the site's configuration changed: %q", admin.app.SiteLocal())
	}
	if c := edit("TCP", "192.0.2.21:9100", nil); c != 200 {
		t.Errorf("a plain edit: %d", c)
	}
}
