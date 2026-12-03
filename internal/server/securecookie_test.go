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

// The session cookie is Secure over HTTPS, also behind a proxy that sends X-Forwarded-Proto.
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
	post := func(path, proto string) []*http.Cookie {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"username":"root","password":"CookiePass123!"}`))
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("Content-Type", "application/json")
		if proto != "" {
			r.Header.Set("X-Forwarded-Proto", proto)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		cs := w.Result().Cookies()
		if len(cs) == 0 {
			t.Fatalf("%s: status %d, no cookies", path, w.Code)
		}
		return cs
	}
	check := func(where string, cs []*http.Cookie, wantSecure bool) {
		t.Helper()
		var session, device *http.Cookie
		for _, c := range cs {
			switch {
			case strings.HasPrefix(c.Name, sessionCookiePrefix):
				session = c
			case strings.HasPrefix(c.Name, deviceCookiePrefix):
				device = c
			}
			if c.Secure != wantSecure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Fatalf("%s: %+v", where, c)
			}
		}
		if session == nil || device == nil {
			t.Fatalf("%s: missing session or device cookie: %v", where, cs)
		}
	}
	check("over plain http", post("/api/v1/setup", ""), false)
	check("behind a TLS proxy", post("/api/v1/session", "https"), true)
	check("proxy says http", post("/api/v1/session", "http"), false)
}
