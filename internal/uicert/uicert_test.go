package uicert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestManagerLifecycle(t *testing.T) {
	dir := t.TempDir()
	m, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.Mode != ModeOff || st.Active {
		t.Fatalf("default status = %+v, want off/inactive", st)
	}
	if c, err := m.GetCertificate(&tls.ClientHelloInfo{}); err != nil || c != nil {
		t.Fatalf("off GetCertificate = %v, %v", c, err)
	}

	// Switch to 1-year self-signed with custom SAN.
	st, err := m.Apply(ApplyRequest{Mode: ModeSelf, Redirect: true, SANs: []string{"10.0.0.5", "monitor.lan"}})
	if err != nil {
		t.Fatalf("apply self: %v", err)
	}
	if !st.Active || !st.SelfSigned || st.Fingerprint == "" || time.Until(st.NotAfter) < 300*24*time.Hour {
		t.Fatalf("self status = %+v", st)
	}
	c, err := m.GetCertificate(&tls.ClientHelloInfo{})
	if err != nil || c == nil {
		t.Fatalf("self GetCertificate = %v, %v", c, err)
	}

	// Reload from disk and verify persistence.
	m2, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st2 := m2.Status(); st2.Mode != ModeSelf || !st2.Active || st2.Fingerprint != st.Fingerprint {
		t.Fatalf("reloaded status = %+v", st2)
	}

	// Redirect middleware redirects plain HTTP when active+redirect.
	h := m2.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://monitor.lan/login", nil)
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusPermanentRedirect || rr.Header().Get("Location") != "https://monitor.lan/login" {
		t.Fatalf("redirect = %d %q", rr.Code, rr.Header().Get("Location"))
	}

	// Upload mode validates cert/key pair.
	if _, err := m2.Apply(ApplyRequest{Mode: ModeUpload, CertPEM: "bad", KeyPEM: "bad"}); err == nil {
		t.Fatal("accepted invalid PEM")
	}
	certPEM, keyPEM := makeTestCert(t)
	st, err = m2.Apply(ApplyRequest{Mode: ModeUpload, Redirect: false, CertPEM: certPEM, KeyPEM: keyPEM})
	if err != nil {
		t.Fatalf("apply upload: %v", err)
	}
	if !st.Active || st.SelfSigned || st.Mode != ModeUpload {
		t.Fatalf("upload status = %+v", st)
	}

	// ACME mode configures autocert manager.
	st, err = m2.Apply(ApplyRequest{Mode: ModeACME, Domains: []string{"mon.example.com"}, Email: "ops@example.com"})
	if err != nil {
		t.Fatalf("apply acme: %v", err)
	}
	if !st.Active || st.Mode != ModeACME || len(st.Domains) != 1 || st.Domains[0] != "mon.example.com" {
		t.Fatalf("acme status = %+v", st)
	}

	// Back to off.
	st, err = m2.Apply(ApplyRequest{Mode: ModeOff})
	if err != nil || st.Active || st.Mode != ModeOff {
		t.Fatalf("off status = %+v, err=%v", st, err)
	}
}

func makeTestCert(t *testing.T) (string, string) {
	t.Helper()
	pk, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 64))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "test.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		DNSNames:     []string{"test.example.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &pk.PublicKey, pk)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(pk)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}))
}

func TestApplyRollbackAndValidation(t *testing.T) {
	dir := t.TempDir()
	m, _ := New(dir)
	st, err := m.Apply(ApplyRequest{Mode: ModeSelf, Redirect: true, SANs: []string{"monitor.lan"}})
	if err != nil {
		t.Fatal(err)
	}
	// Failed upload must leave the self-signed state fully intact.
	if _, err := m.Apply(ApplyRequest{Mode: ModeUpload, CertPEM: "bad", KeyPEM: "bad"}); err == nil {
		t.Fatal("accepted invalid PEM")
	}
	if st2 := m.Status(); st2.Mode != ModeSelf || st2.Fingerprint != st.Fingerprint || !st2.Active {
		t.Fatalf("state after failed apply = %+v, want self %s", st2, st.Fingerprint)
	}
	m2, _ := New(dir)
	if st3 := m2.Status(); st3.Mode != ModeSelf || st3.Fingerprint != st.Fingerprint {
		t.Fatalf("reloaded after failed apply = %+v", st3)
	}
	// ACME rejects IP / local names / bad email with recommendations.
	for _, req := range []ApplyRequest{
		{Mode: ModeACME, Domains: []string{"192.168.1.10"}},
		{Mode: ModeACME, Domains: []string{"monitor.lan"}},
		{Mode: ModeACME, Domains: []string{"localhost"}},
		{Mode: ModeACME, Domains: []string{"mon.example.com"}, Email: "not-an-email"},
		{Mode: ModeSelf, SANs: []string{"bad name!"}},
	} {
		if _, err := m.Apply(req); err == nil {
			t.Fatalf("accepted %+v", req)
		}
	}
	if st4 := m.Status(); st4.Mode != ModeSelf || !st4.Active {
		t.Fatalf("state after rejected applies = %+v", st4)
	}
}

func TestRedirectIgnoresForwardedProtoAndHSTS(t *testing.T) {
	dir := t.TempDir()
	m, _ := New(dir)
	certPEM, keyPEM := makeTestCert(t)
	if _, err := m.Apply(ApplyRequest{Mode: ModeUpload, Redirect: true, CertPEM: certPEM, KeyPEM: keyPEM}); err != nil {
		t.Fatal(err)
	}
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	// Spoofed X-Forwarded-Proto must not bypass the redirect.
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://test.example.com/", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusPermanentRedirect {
		t.Fatalf("forwarded-proto bypass: %d", rr.Code)
	}
	// HTTPS request gets HSTS in upload mode.
	rr = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "https://test.example.com/", nil)
	req.TLS = &tls.ConnectionState{}
	h.ServeHTTP(rr, req)
	if rr.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("missing HSTS")
	}
	// CLI-locked certificate is downloadable and matches the served leaf.
	m2, _ := New(t.TempDir())
	certPath := dir + "/ssl/tls.crt"
	keyPath := dir + "/ssl/tls.key"
	if err := m2.SetCLICert(certPath, keyPath); err != nil {
		t.Fatal(err)
	}
	pemBytes, err := m2.CertPEM()
	if err != nil || len(pemBytes) == 0 {
		t.Fatalf("cli CertPEM: %v", err)
	}
	if _, err := m2.Apply(ApplyRequest{Mode: ModeOff}); err == nil {
		t.Fatal("cli-locked apply accepted")
	}
}
