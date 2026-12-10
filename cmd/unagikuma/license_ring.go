package main

import "github.com/githubflyideas/unagikuma/internal/license"

// licenseRing replaces the release licence keys. It is nil in release
// builds; only the e2e build tag sets it (license_ring_e2e.go), so the
// end-to-end tests can install a test licence. A three-node cluster is
// past the free limit, and the failover tests need one.
var licenseRing *license.Keyring
