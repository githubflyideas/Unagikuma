package server

import (
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The session cookie is Secure over HTTPS, also behind a proxy that sends X-Forwarded-Proto.
func TestSessionCookieSecureBehindTLSProxy(t *testing.T) {
	req := func(proto string, tlsConn bool) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		if proto != "" {
			r.Header.Set("X-Forwarded-Proto", proto)
		}
		if tlsConn {
			r.TLS = &tls.ConnectionState{}
		}
		return r
	}
	trusted := &Server{opts: Options{TrustedProxy: func(ip net.IP) bool { return ip.IsLoopback() }}}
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
		if got := trusted.viaHTTPS(c.r); got != c.want {
			t.Errorf("%s: viaHTTPS = %v, want %v", c.name, got, c.want)
		}
	}
	// The cookie itself, through the real handler.
	e := newEnv(t, testBind, nil)
	srv := New(e.app, Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), TrustedProxy: func(ip net.IP) bool { return ip.IsLoopback() }})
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

// A forwarded protocol is believed only from a proxy the installation
// trusts: from anyone else it is a claim, and changes nothing (the same
// rule as for X-Forwarded-For and X-Forwarded-Prefix).
func TestForwardedProtoNeedsATrustedProxy(t *testing.T) {
	e := newEnv(t, testBind, nil)
	try := func(trusted func(net.IP) bool, remote string) (secure bool, hsts string) {
		srv := New(e.app, Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), TrustedProxy: trusted})
		defer srv.Close()
		r := httptest.NewRequest("POST", "/api/v1/session", strings.NewReader(`{"username":"admin","password":"secret123"}`))
		r.RemoteAddr = remote
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			if strings.HasPrefix(c.Name, sessionCookiePrefix) {
				secure = c.Secure
			}
		}
		return secure, w.Header().Get("Strict-Transport-Security")
	}
	loopback := func(ip net.IP) bool { return ip.IsLoopback() }
	e.setup()
	if secure, hsts := try(nil, "203.0.113.9:4000"); secure || hsts != "" {
		t.Errorf("no trusted proxy: secure=%v hsts=%q, the header was believed", secure, hsts)
	}
	if secure, hsts := try(loopback, "203.0.113.9:4000"); secure || hsts != "" {
		t.Errorf("sent by a stranger: secure=%v hsts=%q, the header was believed", secure, hsts)
	}
	if secure, hsts := try(loopback, "127.0.0.1:4000"); !secure || hsts == "" {
		t.Errorf("sent by the trusted proxy: secure=%v hsts=%q", secure, hsts)
	}
}
