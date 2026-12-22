package uicert

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The plain-HTTP redirect keeps the address the visitor typed: a LAN
// address or name that the certificate does not list still reaches this
// console (a self-signed certificate lists only localhost and the host
// name). A Host header that is not a host name or address at all is
// refused, and no redirect is cached, so a forged one cannot stick.
func TestRedirectKeepsTheVisitorsHostAndRefusesForgedOnes(t *testing.T) {
	m, err := NewInstall(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(ApplyRequest{Mode: ModeSelf, Redirect: true}); err != nil {
		t.Fatal(err)
	}
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	call := func(method, host, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://placeholder"+path, nil)
		req.Host = host
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	for host, want := range map[string]string{
		"192.168.1.10:8077":  "https://192.168.1.10:8077/x?a=1",
		"nas.lan:8077":       "https://nas.lan:8077/x?a=1",
		"nas":                "https://nas/x?a=1",
		"[fe80::1%25]:8077":  "",
		"[2001:db8::1]:8077": "https://[2001:db8::1]:8077/x?a=1",
		"Box_1.local":        "https://Box_1.local/x?a=1",
	} {
		rr := call("GET", host, "/x?a=1")
		if want == "" {
			continue
		}
		if rr.Code != http.StatusPermanentRedirect || rr.Header().Get("Location") != want {
			t.Errorf("Host %q: %d -> %q, want 308 -> %q", host, rr.Code, rr.Header().Get("Location"), want)
		}
		if cc := rr.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Host %q: Cache-Control %q, want no-store", host, cc)
		}
	}
	for _, host := range []string{
		"evil.example/@x", "a@b", `a\b`, "a b", "host:notaport", "host:99999", "", ":8077", "a..b", "-a.example",
	} {
		for _, path := range []string{"/", "/api/v1/session"} {
			rr := call("GET", host, path)
			if rr.Code != http.StatusBadRequest || rr.Header().Get("Location") != "" {
				t.Errorf("Host %q %s: %d Location=%q, want 400 without Location", host, path, rr.Code, rr.Header().Get("Location"))
			}
		}
	}
	// The API's 426 names the same address and is not cached either.
	rr := call("POST", "10.0.0.5:8077", "/api/v1/monitors")
	if rr.Code != http.StatusUpgradeRequired || rr.Header().Get("Location") != "https://10.0.0.5:8077/api/v1/monitors" || rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("api 426: %d %q %q", rr.Code, rr.Header().Get("Location"), rr.Header().Get("Cache-Control"))
	}
}

// A bearer token lets an API client use plain HTTP when it chooses to, but
// signing in and the first-run setup take a password, never a token: a
// bearer header there does not lift the HTTPS requirement.
func TestBearerDoesNotExemptSignInOrSetup(t *testing.T) {
	m, _ := New(t.TempDir())
	certPEM, keyPEM := makeTestCert(t)
	if _, err := m.Apply(ApplyRequest{Mode: ModeUpload, Redirect: true, CertPEM: certPEM, KeyPEM: keyPEM}); err != nil {
		t.Fatal(err)
	}
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	call := func(method, path string) int {
		req := httptest.NewRequest(method, "http://test.example.com"+path, nil)
		req.Header.Set("Authorization", "Bearer x")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr.Code
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/session"}, {"POST", "/api/v1/session/2fa"}, {"DELETE", "/api/v1/session"},
		{"POST", "/api/v1/setup"}, {"GET", "/api/v1/setup"},
	} {
		if got := call(c.method, c.path); got != http.StatusUpgradeRequired {
			t.Errorf("%s %s with bearer over plain HTTP: %d, want 426", c.method, c.path, got)
		}
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/session"}, {"GET", "/api/v1/monitors"}, {"POST", "/api/v1/users"}, {"PUT", "/api/v1/secrets/x"},
	} {
		if got := call(c.method, c.path); got != 200 {
			t.Errorf("%s %s with bearer over plain HTTP: %d, want pass-through 200", c.method, c.path, got)
		}
	}
}
