package server

import (
	"crypto/tls"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The session cookie is Secure when the browser reached us over HTTPS:
// directly, or through a proxy that ended TLS and says so. "http" or no
// header changes nothing (a Secure cookie over plain HTTP would never be
// stored, and the sign-in would silently fail).
func TestSessionCookieSecureBehindTLSProxy(t *testing.T) {
	req := func(proto string, tlsConn bool) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		if proto != "" {
			r.Header.Set("X-Forwarded-Proto", proto)
		}
		if tlsConn {
			r.TLS = &tls.ConnectionState{}
		}
		return r
	}
	for _, c := range []struct {
		name string
		r    *http.Request
		want bool
	}{
		{"proxy says https", req("https", false), true},
		{"https first of a chain", req("https, http", false), true},
		{"proxy says http", req("http", false), false},
		{"no header", req("", false), false},
		{"direct TLS", req("", true), true},
	} {
		if got := viaHTTPS(c.r); got != c.want {
			t.Errorf("%s: viaHTTPS = %v, want %v", c.name, got, c.want)
		}
	}
	// The cookie itself, through the real handler.
	e := newEnv(t, testBind, nil)
	srv := New(e.app, Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	defer srv.Close()
	h := srv.Handler()
	post := func(path, proto string) *http.Cookie {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"username":"root","password":"CookiePass123!"}`))
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("Content-Type", "application/json")
		if proto != "" {
			r.Header.Set("X-Forwarded-Proto", proto)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if cs := w.Result().Cookies(); len(cs) == 1 {
			return cs[0]
		}
		t.Fatalf("%s: status %d, cookies %v", path, w.Code, w.Result().Cookies())
		return nil
	}
	if c := post("/api/v1/setup", ""); c.Secure || !c.HttpOnly {
		t.Fatalf("over plain http: %+v", c)
	}
	if c := post("/api/v1/session", "https"); !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("behind a TLS proxy: %+v", c)
	}
	if c := post("/api/v1/session", "http"); c.Secure {
		t.Fatalf("proxy says http: %+v", c)
	}
}
