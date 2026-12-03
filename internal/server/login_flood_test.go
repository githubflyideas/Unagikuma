package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// loginFrom is postAs with a correct host:port RemoteAddr (IPv6 included).
func loginFrom(e *env, ip, user, password string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"username": user, "password": password})
	req := httptest.NewRequest("POST", "/api/v1/session", strings.NewReader(string(b)))
	req.RemoteAddr = net.JoinHostPort(ip, "4000")
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// TestLoginFloodDoesNotLockOutAdmin is the regression for the global
// all-logins limiter: 20 source addresses spam a wrong password while
// the administrator signs in ten times from another address with a
// previously successful device cookie. All ten must succeed; a global
// 2/s bucket made all ten 429.
func TestLoginFloodDoesNotLockOutAdmin(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()

	const adminIP = "192.0.2.80"
	first := loginFrom(e, adminIP, "admin", "secret123")
	if first.Code != http.StatusOK {
		t.Fatalf("warm-up sign-in: %d %s", first.Code, first.Body)
	}
	device := cookieNamed(first, e.srv.deviceCookie())
	if device == nil {
		t.Fatal("warm-up sign-in did not set a device cookie")
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	var floodN atomic.Int64
	for i := 0; i < 20; i++ {
		wg.Add(1)
		ip := fmt.Sprintf("198.51.100.%d", i+1)
		go func(ip string) {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					loginFrom(e, ip, "admin", "wrong-password")
					floodN.Add(1)
				}
			}
		}(ip)
	}

	// Give the flood a moment to occupy the hash slots and the old
	// global bucket (if it is still there).
	time.Sleep(300 * time.Millisecond)

	var ok, limited int
	var codes []int
	for i := 0; i < 10; i++ {
		rec := loginFrom(e, adminIP, "admin", "secret123", device)
		codes = append(codes, rec.Code)
		switch rec.Code {
		case http.StatusOK:
			ok++
		case http.StatusTooManyRequests:
			limited++
		}
	}
	close(stop)
	wg.Wait()

	if ok != 10 {
		t.Fatalf("admin sign-ins during a 20-address flood: %d/10 succeeded (429=%d, codes=%v, flood=%d)", ok, limited, codes, floodN.Load())
	}
}

// TestClientNetAggregatesIPv6 shows two addresses in the same /64 share
// a source bucket, while IPv4 stays /32.
func TestClientNetAggregates(t *testing.T) {
	if g, w := clientNet("192.0.2.10"), "192.0.2.10"; g != w {
		t.Fatalf("IPv4: %q, want %q", g, w)
	}
	a := clientNet("2001:db8:1:2:aaaa::1")
	b := clientNet("2001:db8:1:2:bbbb::2")
	c := clientNet("2001:db8:1:3::1")
	if a != b {
		t.Fatalf("same /64: %q vs %q", a, b)
	}
	if a == c {
		t.Fatalf("different /64 collapsed: %q", a)
	}
	if a != "2001:db8:1:2::/64" {
		t.Fatalf("masked form: %q", a)
	}
}

// TestTrustedDeviceBypassesAccountLock: failures against the account
// from other addresses lock new callers out, but a device that already
// signed in still gets through with the correct password.
func TestTrustedDeviceBypassesAccountLock(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	e.srv.login.SetRate(1e6, 1e6)

	warm := loginFrom(e, "192.0.2.80", "admin", "secret123")
	if warm.Code != http.StatusOK {
		t.Fatalf("warm-up: %d %s", warm.Code, warm.Body)
	}
	device := cookieNamed(warm, e.srv.deviceCookie())
	if device == nil {
		t.Fatal("no device cookie")
	}

	for i := 0; i < loginMaxFails; i++ {
		ip := fmt.Sprintf("198.51.100.%d", i+1)
		if c := loginFrom(e, ip, "admin", "wrong-password").Code; c != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d, want 401", i+1, c)
		}
	}
	// A new address is locked out by the account limit, even with the
	// correct password (no device cookie).
	if rec := loginFrom(e, "203.0.113.9", "admin", "secret123"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("new address during account lock: %d, want 429", rec.Code)
	}
	if rec := loginFrom(e, "192.0.2.80", "admin", "secret123", device); rec.Code != http.StatusOK {
		t.Fatalf("trusted device during account lock: %d %s, want 200", rec.Code, rec.Body)
	}
}

// TestIPv6Same64ShareLimit: two addresses in one /64 share the
// per-source rate bucket; a different /64 does not.
func TestIPv6Same64ShareLimit(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	e.srv.login.SetRate(0.0001, 1) // burst 1, no refill during the test

	a, b, c := "2001:db8:1:2::10", "2001:db8:1:2::99", "2001:db8:1:3::10"
	if rec := loginFrom(e, a, "admin", "secret123"); rec.Code != http.StatusOK {
		t.Fatalf("first /64 address: %d %s", rec.Code, rec.Body)
	}
	if rec := loginFrom(e, b, "admin", "secret123"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("same /64: %d, want 429", rec.Code)
	}
	if rec := loginFrom(e, c, "admin", "secret123"); rec.Code != http.StatusOK {
		t.Fatalf("different /64: %d %s, want 200", rec.Code, rec.Body)
	}
}
