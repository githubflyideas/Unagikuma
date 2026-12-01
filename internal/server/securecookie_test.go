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

// The session cookie is Secure when the browser reached us over HTTPS:
// directly, or through a trusted proxy that says so. A header from anyone
// else, or "http", changes nothing (a Secure cookie over plain HTTP would
// never be stored, and the sign-in would silently fail).
func TestSessionCookieSecureBehindTLSProxy(t *testing.T) {
	trusted := func(ip net.IP) bool { return ip.IsLoopback() }
	req := func(remote, proto string, tlsConn bool) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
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
		{"trusted proxy, https", req("127.0.0.1:5000", "https", false), true},
		{"trusted proxy, https first of a chain", req("127.0.0.1:5000", "https, http", false), true},
		{"trusted proxy, http", req("127.0.0.1:5000", "http", false), false},
		{"trusted proxy, no header", req("127.0.0.1:5000", "", false), false},
		{"untrusted peer claims https", req("203.0.113.9:5000", "https", false), false},
		{"direct TLS", req("203.0.113.9:5000", "", true), true},
	} {
		if got := viaHTTPS(c.r, trusted); got != c.want {
			t.Errorf("%s: viaHTTPS = %v, want %v", c.name, got, c.want)
		}
	}
	if viaHTTPS(req("127.0.0.1:5000", "https", false), nil) {
		t.Error("with no trusted proxy configured a header must not count")
	}
	// The cookie itself, through the real handler: sign in behind a proxy.
	e := newEnv(t, testBind, nil)
	srv := New(e.app, Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), TrustedProxy: trusted})
	defer srv.Close()
	h := srv.Handler()
	post := func(path, body, remote, proto string) *http.Cookie {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.RemoteAddr = remote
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
	const login = `{"username":"root","password":"CookiePass123!"}`
	if c := post("/api/v1/setup", login, "127.0.0.1:5000", ""); c.Secure || !c.HttpOnly {
		t.Fatalf("over plain http: %+v", c)
	}
	if c := post("/api/v1/session", login, "127.0.0.1:5001", "https"); !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("behind a TLS proxy: %+v", c)
	}
	if c := post("/api/v1/session", login, "203.0.113.9:5002", "https"); c.Secure {
		t.Fatalf("a header from an untrusted peer made it Secure: %+v", c)
	}
}
