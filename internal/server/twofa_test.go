package server

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/store"
	"github.com/githubflyideas/unagikuma/internal/totp"
)

const twofaBind = `@ IN SOA unagikuma. admin.localhost. ( 2026102801 1m 15s 5s 2 )
$SET api.login-rate=100/s
`

// enrol turns two-factor sign-in on for the admin of e; it returns the secret
// and the recovery codes.
func enrol(t *testing.T, e *env) (string, []string) {
	t.Helper()
	var st struct {
		Secret, URI string
	}
	if c := e.do("POST", "/api/v1/session/2fa/setup", map[string]string{"password": "wrong-one"}, nil); c != 403 {
		t.Fatalf("setup with a wrong password: %d", c)
	}
	if c := e.do("POST", "/api/v1/session/2fa/setup", map[string]string{"password": "secret123"}, &st); c != 200 || len(st.Secret) != 32 || !strings.HasPrefix(st.URI, "otpauth://totp/") {
		t.Fatalf("setup: %d %+v", c, st)
	}
	if c := e.do("POST", "/api/v1/session/2fa/enable", map[string]string{"code": "000000"}, nil); c != 400 {
		t.Fatalf("enable with a wrong code: %d", c)
	}
	code, _ := totp.Code(st.Secret, time.Now().Unix()/totp.Period)
	var en struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if c := e.do("POST", "/api/v1/session/2fa/enable", map[string]string{"code": code}, &en); c != 200 || len(en.RecoveryCodes) != 10 {
		t.Fatalf("enable: %d %+v", c, en)
	}
	return st.Secret, en.RecoveryCodes
}

// fresh is a browser with no cookies.
func fresh(e *env) *env {
	jar, _ := cookiejar.New(nil)
	return &env{t: e.t, app: e.app, srv: e.srv, ts: e.ts, c: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

type step1 struct {
	Needs  bool   `json:"needs_2fa"`
	Ticket string `json:"ticket"`
	CSRF   string `json:"csrf"`
}

func password(b *env) step1 {
	var r step1
	if c := b.do("POST", "/api/v1/session", map[string]string{"username": "admin", "password": "secret123"}, &r); c != 200 {
		b.t.Fatalf("password step: %d", c)
	}
	return r
}

func TestTwoFASignIn(t *testing.T) {
	e := newEnv(t, twofaBind, nil)
	e.setup()
	var st struct {
		Enabled bool
		Left    int `json:"recovery_left"`
	}
	e.do("GET", "/api/v1/session/2fa", nil, &st)
	if st.Enabled {
		t.Fatal("on by default")
	}
	secret, rec := enrol(t, e)
	e.do("GET", "/api/v1/session/2fa", nil, &st)
	if !st.Enabled || st.Left != 10 {
		t.Fatalf("status %+v", st)
	}

	// The password alone gives a ticket and no session.
	b := fresh(e)
	r := password(b)
	if !r.Needs || r.Ticket == "" || r.CSRF != "" {
		t.Fatalf("password step = %+v", r)
	}
	if c := b.do("GET", "/api/v1/session", nil, nil); c != 401 {
		t.Fatalf("a session after the password alone: %d", c)
	}
	// A wrong code, a forged ticket.
	if c := b.do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": "000000"}, nil); c != 401 {
		t.Fatalf("wrong code: %d", c)
	}
	if c := b.do("POST", "/api/v1/session/2fa", map[string]string{"ticket": "nope", "code": "000000"}, nil); c != 401 {
		t.Fatalf("forged ticket: %d", c)
	}
	// A form post, or a request from another site, cannot carry the second step.
	h := e.srv.Handler()
	for _, c := range []struct{ ctype, site string }{{"application/x-www-form-urlencoded", ""}, {"text/plain", ""}, {"application/json", "cross-site"}} {
		req := httptest.NewRequest("POST", "/api/v1/session/2fa", strings.NewReader(`{"ticket":"`+r.Ticket+`","code":"000000"}`))
		req.Header.Set("Content-Type", c.ctype)
		if c.site != "" {
			req.Header.Set("Sec-Fetch-Site", c.site)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType && rec.Code != http.StatusForbidden {
			t.Fatalf("%q from %q: %d", c.ctype, c.site, rec.Code)
		}
	}
	code, _ := totp.Code(secret, time.Now().Unix()/totp.Period+1) // the enabling code is spent
	var done step1
	if c := b.do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": code}, &done); c != 200 || done.CSRF == "" {
		t.Fatalf("right code: %d %+v", c, done)
	}
	b.csrf = done.CSRF
	if c := b.do("GET", "/api/v1/session", nil, nil); c != 200 {
		t.Fatalf("session after both steps: %d", c)
	}
	// The ticket is spent.
	if c := fresh(e).do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": code}, nil); c != 401 {
		t.Fatalf("a spent ticket: %d", c)
	}

	// A recovery code signs in once.
	c2 := fresh(e)
	r = password(c2)
	if c := c2.do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": rec[0]}, &done); c != 200 {
		t.Fatalf("recovery code: %d", c)
	}
	c3 := fresh(e)
	r = password(c3)
	if c := c3.do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": rec[0]}, nil); c != 401 {
		t.Fatalf("recovery code twice: %d", c)
	}
}

func TestTwoFALockout(t *testing.T) {
	e := newEnv(t, twofaBind, nil)
	e.setup()
	secret, _ := enrol(t, e)
	// Wrong codes from anywhere count against the account, not only the source.
	uid, _ := e.app.Store().UserID("admin")
	for i := 0; i < store.TwoFAMaxFailures; i++ {
		_ = e.app.SecretStore().TwoFACheck(uid, "000000")
	}
	// A new password step and a right code are still refused while locked.
	r := password(fresh(e))
	code, _ := totp.Code(secret, time.Now().Unix()/totp.Period+1)
	if c := fresh(e).do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": code}, nil); c != 429 {
		t.Fatalf("right code while locked: %d", c)
	}
}

// Over HTTP, repeated wrong codes end in a refusal that a right code does not lift.
func TestTwoFAWrongCodesOverHTTP(t *testing.T) {
	e := newEnv(t, twofaBind, nil)
	e.setup()
	secret, _ := enrol(t, e)
	// The per-source sign-in rate is tested on its own; lifted here, the
	// refusal below is the account's own count of wrong codes, not the
	// source limit, which otherwise answers 429 first depending on timing.
	e.srv.login.SetRate(1e6, 1e6)
	b := fresh(e)
	r := password(b)
	last, n := 0, 0
	for n < 2*store.TwoFAMaxFailures && last != 429 {
		last = b.do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": "000000"}, nil)
		n++
	}
	if last != 429 {
		t.Fatalf("no refusal after %d wrong codes", 2*store.TwoFAMaxFailures)
	}
	if n < store.TwoFAMaxFailures {
		t.Fatalf("refused after %d wrong codes, before the account's limit of %d", n, store.TwoFAMaxFailures)
	}
	t.Logf("refused after %d wrong codes", n)
	code, _ := totp.Code(secret, time.Now().Unix()/totp.Period+1)
	if c := b.do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": code}, nil); c != 429 {
		t.Fatalf("a right code after the refusal: %d", c)
	}
}

func TestTwoFADisableAndReset(t *testing.T) {
	e := newEnv(t, twofaBind, nil)
	e.setup()
	e.register()
	secret, _ := enrol(t, e)
	code, _ := totp.Code(secret, time.Now().Unix()/totp.Period)
	// The code was used to enable; a disable needs a fresh one, and the password.
	if c := e.do("POST", "/api/v1/session/2fa/disable", map[string]string{"password": "secret123", "code": code}, nil); c != 403 {
		t.Fatalf("disable with a used code: %d", c)
	}
	if c := e.do("POST", "/api/v1/session/2fa/disable", map[string]string{"password": "wrong-one", "code": code}, nil); c != 403 {
		t.Fatalf("disable with a wrong password: %d", c)
	}
	// An administrator resets another account; the person signs in by password again.
	if c := e.do("POST", "/api/v1/users", map[string]any{"username": "bob", "password": "secret123", "role": "viewer"}, nil); c != 200 {
		t.Fatalf("create: %d", c)
	}
	uid, _ := e.app.Store().UserID("bob")
	if _, err := e.app.SecretStore().TwoFAStart(uid); err != nil {
		t.Fatal(err)
	}
	bobSecret, _ := e.app.SecretStore().TwoFAStart(uid)
	bc, _ := totp.Code(bobSecret, time.Now().Unix()/totp.Period)
	if _, err := e.app.SecretStore().TwoFAEnable(uid, bc); err != nil {
		t.Fatal(err)
	}
	if c := e.do("DELETE", "/api/v1/users/"+itoa(uid)+"/2fa", nil, nil); c != 204 {
		t.Fatalf("reset: %d", c)
	}
	if e.app.Store().TwoFAEnabled(uid) {
		t.Fatal("still on after the reset")
	}
	// Not for a viewer.
	v := e.loginAs("bob", "secret123")
	if c := v.do("DELETE", "/api/v1/users/"+itoa(uid)+"/2fa", nil, nil); c != 403 {
		t.Fatalf("reset by a viewer: %d", c)
	}
}

func TestTwoFATicketsBounded(t *testing.T) {
	var b ticketBox
	now := time.Now()
	first := b.issue(now, 1, "a")
	for i := 0; i < twoFATicketMax+50; i++ {
		b.issue(now.Add(time.Second), 1, "a")
	}
	if len(b.m) > twoFATicketMax {
		t.Fatalf("%d tickets held, cap %d", len(b.m), twoFATicketMax)
	}
	if _, ok := b.peek(now.Add(time.Second), first); ok {
		t.Error("the oldest ticket survived the cap")
	}
	id := b.issue(now, 2, "b")
	if _, ok := b.peek(now.Add(twoFATicketTTL+time.Second), id); ok {
		t.Error("an expired ticket was accepted")
	}
}

// An administrator turning 2FA off between the two steps ends the sign-in
// cleanly; it is not a server error.
func TestTwoFAResetBetweenSteps(t *testing.T) {
	e := newEnv(t, twofaBind, nil)
	e.setup()
	enrol(t, e)
	b := fresh(e)
	r := password(b)
	uid, _ := e.app.Store().UserID("admin")
	if err := e.app.Store().TwoFADisable(uid); err != nil {
		t.Fatal(err)
	}
	if c := b.do("POST", "/api/v1/session/2fa", map[string]string{"ticket": r.Ticket, "code": "000000"}, nil); c != 401 {
		t.Fatalf("after a reset between the steps: %d, want 401", c)
	}
}
