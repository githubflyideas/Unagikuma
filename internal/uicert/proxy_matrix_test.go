package uicert

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Login must work in every topology: direct HTTP, direct HTTPS (also
// L4 passthrough, where TLS reaches us), and behind an L7 proxy that
// terminates TLS and relays plain HTTP. Only a trusted proxy's
// X-Forwarded-Proto stops the HTTPS redirect; a spoofed one does not.
func TestProxyMatrixRedirect(t *testing.T) {
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(ApplyRequest{Mode: ModeSelf, Redirect: true}); err != nil {
		t.Fatal(err)
	}
	m.SetTrustedProxy(func(ip net.IP) bool { return ip.String() == "10.0.0.1" })
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	cases := []struct {
		name, remote, xfp string
		want              int
	}{
		{"direct http redirects", "192.168.1.5:1234", "", http.StatusPermanentRedirect},
		{"spoofed xfp ignored", "192.168.1.5:1234", "https", http.StatusPermanentRedirect},
		{"trusted L7 https passes", "10.0.0.1:1234", "https", 200},
		{"trusted L7 http redirects", "10.0.0.1:1234", "http", http.StatusPermanentRedirect},
		{"trusted no xfp redirects", "10.0.0.1:1234", "", http.StatusPermanentRedirect},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "http://localhost:8077/", nil)
		req.RemoteAddr = c.remote
		if c.xfp != "" {
			req.Header.Set("X-Forwarded-Proto", c.xfp)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != c.want {
			t.Fatalf("%s: %d, want %d", c.name, rr.Code, c.want)
		}
	}
}
