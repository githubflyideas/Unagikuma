package server

import (
	"strings"
	"testing"
)

type monDetail struct {
	Row  struct{ ETag string } `json:"row"`
	Opts map[string]string     `json:"opts"`
}

// What an administrator types as a monitor's password is stored encrypted
// and referred to: monitors.conf, its history and a backup of it never
// hold it. Checks use the stored value.
func TestMonitorCredentialsAreStoredEncrypted(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	conf := func() string {
		var c struct{ Text string }
		e.do("GET", "/api/v1/config", nil, &c)
		return c.Text
	}
	mon := func(name, typ, target string, opts map[string]string) map[string]any {
		return map[string]any{"record": map[string]any{"name": name, "type": typ, "target": target, "opts": opts}, "encrypt_credentials": true}
	}
	for _, c := range []struct {
		typ, target, key string
		opts             map[string]string
	}{
		{"RADIUS", "10.0.0.5", "secret", map[string]string{"secret": "PLAIN-1 with \"quotes\""}},
		{"SFTP", "10.0.0.6", "password", map[string]string{"user": "u", "password": "PLAIN-2"}},
		{"SFTP", "10.0.0.7", "key", map[string]string{"user": "u", "key": "PLAIN-3\nline two\nline three"}},
		{"HTTP", "http://10.0.0.8/", "bearer", map[string]string{"bearer": "PLAIN-4"}},
		{"HTTP", "http://10.0.0.9/", "basic", map[string]string{"basic": "u:PLAIN-5"}},
		{"HTTP", "http://10.0.0.10/", "header.x-api-key", map[string]string{"header.x-api-key": "PLAIN-6", "header.accept": "text/html"}},
		{"HTTP", "http://10.0.0.11/", "proxy", map[string]string{"proxy": "http://u:PLAIN-7@10.0.0.1:3128"}},
		{"SNMP", "10.0.0.12", "community", map[string]string{"community": "PLAIN-8"}},
	} {
		name := "m-" + c.key
		if code := e.do("POST", "/api/v1/monitors", mon(name, c.typ, c.target, c.opts), nil); code != 200 {
			t.Errorf("%s %s: answered %d", c.typ, c.key, code)
			continue
		}
		var d monDetail
		e.do("GET", "/api/v1/monitors/"+name, nil, &d)
		ref := secretRef.FindStringSubmatch(d.Opts[c.key])
		if ref == nil {
			t.Errorf("%s: saved as %q, want a reference", c.key, d.Opts[c.key])
			continue
		}
		if v, err := e.app.SecretStore().Get(ref[1]); err != nil || v != c.opts[c.key] {
			t.Errorf("%s: stored %q (%v), want %q", c.key, v, err, c.opts[c.key])
		}
	}
	if text := conf(); strings.Contains(text, "PLAIN") || !strings.Contains(text, "header.accept=text/html") {
		t.Errorf("monitors.conf holds a credential, or lost a plain header:\n%s", text)
	}
	// A proxy without a sign-in is an address, not a credential.
	e.do("POST", "/api/v1/monitors", mon("m-plainproxy", "HTTP", "http://10.0.0.13/", map[string]string{"proxy": "http://10.0.0.1:3128"}), nil)
	if !strings.Contains(conf(), "proxy=http://10.0.0.1:3128") {
		t.Error("a proxy address was stored as a secret")
	}
}

func TestMonitorCredentialEdits(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	get := func() (d monDetail) { e.do("GET", "/api/v1/monitors/rad", nil, &d); return d }
	stored := func(d monDetail) string {
		ref := secretRef.FindStringSubmatch(d.Opts["secret"])
		if ref == nil {
			t.Fatalf("no reference: %v", d.Opts)
		}
		v, _ := e.app.SecretStore().Get(ref[1])
		return v
	}
	put := func(secret, etag string, more map[string]string) int {
		o := map[string]string{"secret": secret}
		for k, v := range more {
			o[k] = v
		}
		return e.do("PUT", "/api/v1/monitors/rad", map[string]any{"record": map[string]any{"name": "rad", "type": "RADIUS", "target": "10.0.0.5", "opts": o}, "encrypt_credentials": true}, nil, "If-Match", etag)
	}
	if c := e.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": "rad", "type": "RADIUS", "target": "10.0.0.5", "opts": map[string]string{"secret": "first"}}, "encrypt_credentials": true}, nil); c != 200 {
		t.Fatalf("add: %d", c)
	}
	d := get()
	// Saved as it was read: the credential stays.
	if c := put(d.Opts["secret"], d.Row.ETag, map[string]string{"title": "R"}); c != 200 || stored(get()) != "first" {
		t.Fatalf("unchanged save: %d, stored %q", c, stored(get()))
	}
	// A new one replaces it.
	stale := d.Row.ETag
	d = get()
	if c := put("second", d.Row.ETag, nil); c != 200 || stored(get()) != "second" {
		t.Fatalf("new credential: %d, stored %q", c, stored(get()))
	}
	// A form read before that change cannot overwrite it.
	if c := put("third", stale, nil); c != 412 || stored(get()) != "second" {
		t.Fatalf("stale save: %d, stored %q", c, stored(get()))
	}
	// Neither can a save that is refused.
	d = get()
	if c := put("fourth", d.Row.ETag, map[string]string{"attempts": "0"}); c != 400 || stored(get()) != "second" {
		t.Fatalf("refused save: %d, stored %q", c, stored(get()))
	}
	// A refused new monitor leaves no secret behind.
	n := func() int { l, _ := e.app.SecretStore().List(); return len(l) }
	before := n()
	if c := e.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": "rad2", "type": "RADIUS", "target": "10.0.0.5", "opts": map[string]string{"secret": "x1234", "attempts": "0"}}, "encrypt_credentials": true}, nil); c != 400 || n() != before {
		t.Fatalf("refused add: %d, %d secrets, had %d", c, n(), before)
	}
	// A name of the longest kind still makes a secret that can be used.
	long := strings.Repeat("n", 63)
	if c := e.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": long, "type": "RADIUS", "target": "10.0.0.5", "opts": map[string]string{"secret": "x1234"}}, "encrypt_credentials": true}, nil); c != 200 {
		t.Fatalf("long name: %d", c)
	}
}

// Someone else's secret of the same name is never written over.
func TestMonitorCredentialNeverTakesAnotherSecret(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	if c := e.do("PUT", "/api/v1/secrets/mon_rad_secret", map[string]string{"value": "the administrator's own"}, nil); c != 204 {
		t.Fatalf("secret: %d", c)
	}
	if c := e.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": "rad", "type": "RADIUS", "target": "10.0.0.5", "opts": map[string]string{"secret": "typed"}}, "encrypt_credentials": true}, nil); c != 200 {
		t.Fatalf("add: %d", c)
	}
	if v, _ := e.app.SecretStore().Get("mon_rad_secret"); v != "the administrator's own" {
		t.Errorf("the existing secret now holds %q", v)
	}
}

// An operator has no right to the secret store: what they type stays in
// their own record, as before, and is hidden from everyone but
// administrators.
func TestOperatorCredentialsStayInTheRecord(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	e.register()
	e.do("POST", "/api/v1/users", map[string]any{"username": "op", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil)
	op := e.loginAs("op", "secret123")
	rec := map[string]any{"record": map[string]any{"name": "rad", "type": "RADIUS", "target": "10.0.0.5", "opts": map[string]string{"secret": "typed", "group": "ops"}}, "encrypt_credentials": true}
	if c := op.do("POST", "/api/v1/monitors", rec, nil); c != 200 {
		t.Fatalf("operator add: %d", c)
	}
	if l, _ := e.app.SecretStore().List(); len(l) != 0 {
		t.Errorf("an operator stored secrets: %v", l)
	}
	var d monDetail
	op.do("GET", "/api/v1/monitors/rad", nil, &d)
	if d.Opts["secret"] != "***" {
		t.Errorf("the operator reads %q", d.Opts["secret"])
	}
}

// Without the console's request the record is kept as it was sent, as
// clients of the API rely on.
func TestCredentialsStayInlineUnlessAsked(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	if c := e.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": "rad", "type": "RADIUS", "target": "10.0.0.5", "opts": map[string]string{"secret": "typed"}}}, nil); c != 200 {
		t.Fatalf("add: %d", c)
	}
	var d monDetail
	e.do("GET", "/api/v1/monitors/rad", nil, &d)
	if l, _ := e.app.SecretStore().List(); len(l) != 0 || d.Opts["secret"] != "typed" {
		t.Errorf("%d secrets, the record says %q", len(l), d.Opts["secret"])
	}
}

// Every machine of a cluster gets the master's secrets. A monitor of a
// machine's own configuration stores its password under a name that no
// monitor of the same name elsewhere gives.
func TestSiteLocalCredentialHasANameOfItsOwn(t *testing.T) {
	names := map[string]bool{}
	for _, pass := range []string{"master-pass", "member-pass"} {
		e := newEnv(t, testBind, nil)
		e.setup()
		if c := e.do("PUT", "/api/v1/cluster/site_local", map[string]any{"text": "ledger IN MYSQL 192.0.2.20 user=mon\n"}, nil); c != 200 {
			t.Fatalf("site-local: %d", c)
		}
		waitUntil(t, func() bool { return e.do("GET", "/api/v1/monitors/ledger", nil, nil) == 200 })
		save := func(pw string) string {
			if c := e.do("PUT", "/api/v1/monitors/ledger", map[string]any{"encrypt_credentials": true, "record": map[string]any{"name": "ledger", "type": "MYSQL", "target": "192.0.2.20", "opts": map[string]string{"user": "mon", "password": pw}}}, nil); c != 200 {
				t.Fatalf("save: %d", c)
			}
			_, after, ok := strings.Cut(e.app.SiteLocal(), "${secret:")
			if !ok {
				t.Fatalf("not stored: %s", e.app.SiteLocal())
			}
			name, _, _ := strings.Cut(after, "}")
			if v, err := e.app.SecretStore().Get(name); err != nil || v != pw || !strings.HasPrefix(name, "mon_ledger_password_") {
				t.Fatalf("%s holds %q (%v)", name, v, err)
			}
			return name
		}
		name := save(pass)
		if again := save(pass + "2"); again != name {
			t.Errorf("a new password made a second secret: %s, %s", name, again)
		}
		names[name] = true
	}
	if len(names) != 2 || names["mon_ledger_password"] {
		t.Errorf("two machines use the same name: %v", names)
	}
}
