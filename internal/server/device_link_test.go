package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// While a flood of wrong passwords keeps the account locked, a browser
// that has never signed in is refused; a link made on the server with
// `unagikuma device-link` marks it as a known device, and it signs in.
// The link signs nobody in by itself, and a bad or expired one does nothing.
func TestDeviceLinkLetsNewBrowserSignInDuringLock(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	e.srv.login.SetRate(1e6, 1e6)
	for i := range loginMaxFails {
		loginAs(e, "198.51.100."+string(rune('1'+i)), "admin", "wrong")
	}
	if c := loginAs(e, "203.0.113.9", "admin", "secret123").Code; c != http.StatusTooManyRequests {
		t.Fatalf("new browser while the account is locked: %d, want 429", c)
	}
	get := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", target, nil)
		req.RemoteAddr = "203.0.113.9:4000"
		rec := httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(rec, req)
		return rec
	}
	for _, bad := range []string{"", "garbage", "eyJ4Ijox.abc"} {
		if rec := get("/device?t=" + url.QueryEscape(bad)); rec.Code != http.StatusBadRequest || len(rec.Result().Cookies()) != 0 {
			t.Fatalf("bad link %q: %d %v", bad, rec.Code, rec.Result().Cookies())
		}
	}
	old, _ := e.app.Store().DeviceToken("admin", time.Now().Add(-time.Minute))
	if rec := get("/device?t=" + url.QueryEscape(old)); rec.Code != http.StatusBadRequest {
		t.Fatalf("expired link: %d", rec.Code)
	}
	tok, err := e.app.Store().DeviceToken("admin", time.Now().Add(15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	rec := get("/device?t=" + url.QueryEscape(tok))
	if rec.Code != http.StatusFound {
		t.Fatalf("link: %d %s", rec.Code, rec.Body)
	}
	var dev *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if strings.HasPrefix(c.Name, deviceCookiePrefix) {
			dev = c
		}
		if strings.HasPrefix(c.Name, sessionCookiePrefix) {
			t.Fatalf("the link signed someone in: %v", c)
		}
	}
	if dev == nil || !dev.HttpOnly {
		t.Fatalf("no device cookie: %v", rec.Result().Cookies())
	}
	b, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	req := httptest.NewRequest("POST", "/api/v1/session", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.9:4000"
	req.AddCookie(dev)
	out := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(out, req)
	if out.Code != http.StatusOK {
		t.Fatalf("sign-in from the linked browser: %d %s", out.Code, out.Body)
	}
	// The link is for that account only.
	b, _ = json.Marshal(map[string]string{"username": "someone-else", "password": "x"})
	req = httptest.NewRequest("POST", "/api/v1/session", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.9:4000"
	req.AddCookie(dev)
	out = httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(out, req)
	if out.Code == http.StatusOK {
		t.Fatal("the device mark worked for another account")
	}
}

// Attempts that arrive together are counted before the password check,
// so no more than loginMaxFails of them reach it before the lock.
func TestConcurrentWrongPasswordsStopAtTheLimit(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	e.srv.login.SetRate(1e6, 1e6)
	var mu sync.Mutex
	checked := 0
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if loginAs(e, "198.51.100."+string(rune('0'+i%10))+string(rune('0'+i/10)), "admin", "wrong").Code == http.StatusUnauthorized {
				mu.Lock()
				checked++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if checked > loginMaxFails {
		t.Fatalf("%d wrong passwords were checked at the same time, want at most %d", checked, loginMaxFails)
	}
}
