//go:build e2e

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha512"

	"github.com/githubflyideas/unagikuma/internal/license"
)

// The e2e binary trusts the test licence key, derived the same way in
// e2e/cluster_retest_test.go. Release builds never carry this file.
func init() {
	sum := sha512.Sum512([]byte("unagikuma e2e test licence key"))
	raw := make([]byte, 66)
	copy(raw[len(raw)-len(sum):], sum[:])
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P521(), raw)
	if err != nil {
		panic(err)
	}
	ring := license.SingleKey(&priv.PublicKey)
	licenseRing = &ring
}
