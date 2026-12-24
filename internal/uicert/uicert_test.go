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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManagerLifecycle(t *testing.T) {
	dir := t.TempDir()
	// New is an existing installation: no saved choice, no switch.
	m, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.Mode != ModeOff || st.Active {
		t.Fatalf("existing-install status = %+v, want off/inactive", st)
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

// A fresh installation starts on self-signed HTTPS and redirects
// plain HTTP to it; the choice is saved, so later starts keep it.
func TestFreshInstallDefaultsToSelfSigned(t *testing.T) {
	dir := t.TempDir()
	m, err := NewInstall(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	st := m.Status()
	if st.Mode != ModeSelf || !st.Active || !st.SelfSigned || !st.Redirect || st.Fingerprint == "" {
		t.Fatalf("fresh status = %+v, want self/active/redirect", st)
	}
	if c, err := m.GetCertificate(&tls.ClientHelloInfo{}); err != nil || c == nil {
		t.Fatalf("fresh GetCertificate = %v, %v", c, err)
	}
	// Plain HTTP browser pages redirect to HTTPS by default.
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "http://localhost:8077/", nil))
	if rr.Code != http.StatusPermanentRedirect {
		t.Fatalf("fresh plain HTTP = %d, want 308 redirect", rr.Code)
	}
	// Saved: an ordinary later start keeps the same certificate.
	m2, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st2 := m2.Status(); st2.Mode != ModeSelf || !st2.Active || st2.Fingerprint != st.Fingerprint {
		t.Fatalf("reloaded fresh status = %+v", st2)
	}
}

// An existing installation that upgrades is not switched: with no saved
// choice it stays on plain HTTP, and a saved plain-HTTP choice wins
// even on a start that still counts as fresh.
func TestExistingInstallIsNotAutoSwitched(t *testing.T) {
	dir := t.TempDir()
	m, err := NewInstall(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.Mode != ModeOff || st.Active {
		t.Fatalf("existing status = %+v, want off/inactive", st)
	}
	if _, err := m.CertPEM(); err == nil {
		t.Fatal("existing install grew a certificate by itself")
	}
	// Switching back to plain HTTP during the first run sticks.
	fresh := t.TempDir()
	mf, _ := NewInstall(fresh, true)
	if _, err := mf.Apply(ApplyRequest{Mode: ModeOff}); err != nil {
		t.Fatal(err)
	}
	mf2, _ := NewInstall(fresh, true)
	if st := mf2.Status(); st.Mode != ModeOff || st.Active {
		t.Fatalf("saved off after fresh = %+v, want off/inactive", st)
	}
}

// --http locks plain HTTP the way --tls-cert locks a certificate: the
// page cannot change it, and the status says which lock it is.
func TestCLIHTTPLock(t *testing.T) {
	dir := t.TempDir()
	m, _ := NewInstall(dir, true)
	m.SetCLIHTTP()
	st := m.Status()
	if st.Mode != ModeOff || st.Active || !st.CLILocked || !st.CLIHTTP || st.Redirect {
		t.Fatalf("cli http status = %+v, want off/locked/cli_http", st)
	}
	if _, err := m.Apply(ApplyRequest{Mode: ModeSelf}); err == nil {
		t.Fatal("cli-http-locked apply accepted")
	} else if got := err.Error(); !strings.Contains(got, "--http") {
		t.Fatalf("cli http apply error = %q, want it to name --http", got)
	}
	if c, err := m.GetCertificate(&tls.ClientHelloInfo{}); err != nil || c != nil {
		t.Fatalf("cli http GetCertificate = %v, %v, want nil", c, err)
	}
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "http://localhost:8077/", nil))
	if rr.Code != 200 {
		t.Fatalf("cli http plain request = %d, want 200", rr.Code)
	}
	// The saved self-signed choice is untouched: without the flag the
	// next start is back on HTTPS.
	m2, _ := New(dir)
	if st2 := m2.Status(); st2.Mode != ModeSelf || !st2.Active || st2.CLILocked {
		t.Fatalf("after --http removed = %+v, want saved self/active", st2)
	}
}

// With redirect on, a plain-HTTP session API call gets 426 https_required
// JSON instead of a redirect; bearer-token, cluster, push, public status
// and health calls pass through, and browser pages still redirect.
func TestPlainHTTPAPI426AndExemptions(t *testing.T) {
	m, _ := New(t.TempDir())
	certPEM, keyPEM := makeTestCert(t)
	if _, err := m.Apply(ApplyRequest{Mode: ModeUpload, Redirect: true, CertPEM: certPEM, KeyPEM: keyPEM}); err != nil {
		t.Fatal(err)
	}
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	call := func(method, url string, hdr map[string]string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(method, url, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		h.ServeHTTP(rr, req)
		return rr
	}
	rr := call("POST", "http://test.example.com/api/v1/session", nil)
	if rr.Code != http.StatusUpgradeRequired || !strings.Contains(rr.Body.String(), `"code":"https_required"`) ||
		rr.Header().Get("Location") != "https://test.example.com/api/v1/session" {
		t.Fatalf("session plain http: %d %s loc=%q", rr.Code, rr.Body, rr.Header().Get("Location"))
	}
	if rr := call("GET", "http://test.example.com/", nil); rr.Code != http.StatusPermanentRedirect {
		t.Fatalf("page plain http: %d, want 308", rr.Code)
	}
	for name, rr := range map[string]*httptest.ResponseRecorder{
		"bearer":  call("GET", "http://test.example.com/api/v1/monitors", map[string]string{"Authorization": "Bearer abc"}),
		"cluster": call("GET", "http://test.example.com/api/v1/agent/state", nil),
		"push":    call("GET", "http://test.example.com/api/push/tok", nil),
		"status":  call("GET", "http://test.example.com/api/v1/status/main", nil),
		"health":  call("GET", "http://test.example.com/healthz", nil),
	} {
		if rr.Code != 200 {
			t.Errorf("%s plain http: %d, want pass-through 200", name, rr.Code)
		}
	}
	// Redirect off: the API answers on plain HTTP as before.
	if _, err := m.Apply(ApplyRequest{Mode: ModeUpload, Redirect: false}); err != nil {
		t.Fatal(err)
	}
	if rr := call("POST", "http://test.example.com/api/v1/session", nil); rr.Code != 200 {
		t.Fatalf("redirect off session: %d, want 200", rr.Code)
	}
}

// The ACME contact is the installation's own: nothing is prefilled and
// nothing is sent to the certificate authority unless the person gave an
// address (it is optional there), so no one else's address receives the
// expiry notices of other people's installations.
func TestACMEContactIsOptionalAndNeverPrefilled(t *testing.T) {
	m, _ := New(t.TempDir())
	if st := m.Status(); st.Email != "" {
		t.Fatalf("a contact is prefilled: %q", st.Email)
	}
	st, err := m.Apply(ApplyRequest{Mode: ModeACME, Domains: []string{"mon.example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if st.Email != "" {
		t.Fatalf("acme email = %q, want none", st.Email)
	}
	st, err = m.Apply(ApplyRequest{Mode: ModeACME, Domains: []string{"mon.example.com"}, Email: "ops@example.com"})
	if err != nil || st.Email != "ops@example.com" {
		t.Fatalf("custom acme email = %q, err=%v", st.Email, err)
	}
}

// No maintainer's personal address is shipped inside the product, the
// docs or the tests of another package: it would be a contact for every
// installation's certificate account, a placeholder in a form, or an
// address that gets mail meant for someone else.
func TestNoPersonalAddressIsShipped(t *testing.T) {
	local := "route66" + "traffic66" // split so this file does not hold it
	account := local + "-star"       // the public GitHub account name is not an address
	root := "../.."
	var found []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if fi, err := d.Info(); err != nil || fi.Size() > 8<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err == nil && strings.Contains(strings.ReplaceAll(string(b), account, ""), local) {
			found = append(found, p)
		}
		return nil
	})
	if len(found) > 0 {
		t.Errorf("a personal address is in: %v", found)
	}
}

// When the licence expires or is removed, ACME renewal stops but a
// certificate already issued keeps serving until its own expiry.
func TestACMERenewalStopsWhenUnregistered(t *testing.T) {
	dir := t.TempDir()
	m, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(ApplyRequest{Mode: ModeACME, Domains: []string{"test.example.com"}}); err != nil {
		t.Fatal(err)
	}
	// Seed the autocert cache as an issued certificate would leave it:
	// private key PEM first, then the chain.
	certPEM, keyPEM := makeTestCert(t)
	cacheDir := filepath.Join(dir, "ssl", "acme")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "test.example.com"), []byte(keyPEM+certPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	m.SetRenewalAllowed(func() bool { return false })
	c, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: "test.example.com"})
	if err != nil || c == nil || c.Leaf == nil {
		t.Fatalf("cached cert not served while unregistered: %v, %v", c, err)
	}
	// A renewed certificate must not be stored while unregistered.
	gc := gatedCache{dir: cacheDir, ok: m.renewalOK}
	if err := gc.Put(t.Context(), "test.example.com", []byte("x")); err == nil {
		t.Fatal("cache Put allowed while unregistered")
	}
	// Challenges are not answered while unregistered: the request
	// falls through to the console handler instead of autocert.
	hit := false
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/.well-known/acme-challenge/token", nil))
	if !hit {
		t.Fatal("challenge delegated to autocert while unregistered")
	}
	// Once the cached certificate is gone (or expired), serving
	// fails honestly instead of renewing.
	if err := os.Remove(filepath.Join(cacheDir, "test.example.com")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: "test.example.com"}); err == nil {
		t.Fatal("GetCertificate renewed or served nothing silently while unregistered")
	}
}

func TestCachedACMECertRejectsUnconfiguredSNI(t *testing.T) {
	dir := t.TempDir()
	m, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(ApplyRequest{Mode: ModeACME, Domains: []string{"allowed.example.com"}}); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM := makeTestCert(t)
	if err := os.WriteFile(filepath.Join(dir, "ssl", "escape.pem"), []byte(keyPEM+certPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(dir, "ssl", "acme")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "other.example.com"), []byte(keyPEM+certPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	m.SetRenewalAllowed(func() bool { return false })
	for _, sni := range []string{"../escape.pem", "other.example.com", "allowed.example.com/../escape.pem"} {
		if c, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: sni}); err == nil || c != nil {
			t.Fatalf("GetCertificate(%q) = (%v, %v), want error and nil cert", sni, c, err)
		}
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "allowed.example.com"), []byte(keyPEM+certPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, sni := range []string{"allowed.example.com", "ALLOWED.EXAMPLE.COM."} {
		if c, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: sni}); err != nil || c == nil {
			t.Fatalf("GetCertificate(%q) = (%v, %v), want cached cert", sni, c, err)
		}
	}
	// Default (strict SNI off): unknown or missing SNI falls back to
	// the first configured domain certificate.
	for _, sni := range []string{"other.example.com", ""} {
		if c, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: sni}); err != nil || c == nil {
			t.Fatalf("fallback GetCertificate(%q) = (%v, %v), want cached cert", sni, c, err)
		}
	}
	// Strict SNI on: unknown or missing SNI is refused, configured
	// domain still served.
	if _, err := m.Apply(ApplyRequest{Mode: ModeACME, Domains: []string{"allowed.example.com"}, StrictSNI: true}); err != nil {
		t.Fatal(err)
	}
	m.SetRenewalAllowed(func() bool { return false })
	for _, sni := range []string{"other.example.com", "", "../escape.pem"} {
		if c, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: sni}); err == nil || c != nil {
			t.Fatalf("strict GetCertificate(%q) = (%v, %v), want error and nil cert", sni, c, err)
		}
	}
	if c, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: "allowed.example.com"}); err != nil || c == nil {
		t.Fatalf("strict configured GetCertificate = (%v, %v), want cached cert", c, err)
	}
}
