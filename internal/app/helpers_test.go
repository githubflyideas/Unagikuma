// Test helpers.

package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/license"
)

func newNodeApp(t *testing.T, text string) *App {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "monitors.conf"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	ring := license.SingleKey(&testLicenseKey.PublicKey)
	a, err := New(Options{DataDir: dir, Probe: (&fakeProbes{fail: map[string]bool{}}).run, Instance: "test", LicenseRing: &ring})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Store().Close() })
	return a
}

// installNodeLicense installs a signed licence (made out for any
// installation) and applies it.
func installNodeLicense(t *testing.T, a *App, f license.File) {
	t.Helper()
	f.Customer, f.Licensee, f.Product = "Test", license.LicenseeOrganization, license.Product
	if f.License == "" {
		f.License = license.TypePerpetual
	}
	b, _ := json.Marshal(license.Sign(testLicenseKey, f))
	if _, err := a.License().Install(b, time.Now()); err != nil {
		t.Fatal(err)
	}
	a.LicenseChanged()
}

// nodeConfig is testConfig with n nodes besides the master.
func nodeConfig(n int) string {
	var b strings.Builder
	b.WriteString(testConfig)
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "n%d IN NODE \"site %d\"\n", i, i)
	}
	return b.String()
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func trustedReachServer(t *testing.T, a *App, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.TLS = a.pki.TLSConfig(nil)
	srv.StartTLS()
	return srv
}

// serveReachView is a peer that answers anyone: the tests of the guards
// look at what is done with an answer, not at who may ask.
func serveReachView(w http.ResponseWriter, v cluster.ReachView) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
