package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha512"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/license"
)

// registerForTest makes the commands accept a test key and writes a
// licence signed with it into dir.
func registerForTest(t *testing.T, dir string) {
	t.Helper()
	sum := sha512.Sum512([]byte("unagikuma cmd test licence key"))
	raw := make([]byte, 66)
	copy(raw[len(raw)-len(sum):], sum[:])
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P521(), raw)
	if err != nil {
		t.Fatal(err)
	}
	prev := auditKeyring
	auditKeyring = func() license.Keyring { return license.SingleKey(&priv.PublicKey) }
	t.Cleanup(func() { auditKeyring = prev })
	f := license.Sign(priv, license.File{Customer: "Test", Licensee: license.LicenseeOrganization, Product: license.Product, License: license.TypePerpetual})
	b, _ := json.Marshal(f)
	if err := os.WriteFile(filepath.Join(dir, license.FileName), b, 0o600); err != nil {
		t.Fatal(err)
	}
}
