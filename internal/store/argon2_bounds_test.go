package store

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

// phc builds an argon2id PHC string with the given parameters and
// zero salt/output of the given lengths.
func phc(m, tm, p, saltLen, keyLen int) string {
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", m, tm, p,
		base64.RawStdEncoding.EncodeToString(make([]byte, saltLen)),
		base64.RawStdEncoding.EncodeToString(make([]byte, keyLen)))
}

func TestValidHashArgon2Bounds(t *testing.T) {
	// The product's own parameters, and the accepted edges.
	for _, h := range []string{
		phc(64*1024, 2, 2, 16, 32),    // what HashPassword writes
		phc(8*1024, 1, 1, 8, 16),      // lower edges
		phc(256*1024, 10, 16, 64, 64), // upper edges
		phc(19*1024, 2, 1, 16, 32),    // a common imported setting
	} {
		if !ValidHash(h) {
			t.Errorf("ValidHash(%q) = false, want true", h)
		}
	}
	for _, h := range []string{
		phc(64*1024, 0, 2, 16, 32),    // t below range
		phc(64*1024, 11, 2, 16, 32),   // t above range
		phc(64*1024, 2, 0, 16, 32),    // p below range
		phc(64*1024, 2, 17, 16, 32),   // p above range
		phc(0, 2, 2, 16, 32),          // m zero
		phc(8*1024-1, 2, 2, 16, 32),   // m below range
		phc(256*1024+1, 2, 2, 16, 32), // m above range
		phc(1<<22, 2, 2, 16, 32),      // m far above range
		phc(64*1024, 2, 2, 0, 32),     // empty salt
		phc(64*1024, 2, 2, 7, 32),     // salt too short
		phc(64*1024, 2, 2, 65, 32),    // salt too long
		phc(64*1024, 2, 2, 16, 0),     // empty output
		phc(64*1024, 2, 2, 16, 15),    // output too short
		phc(64*1024, 2, 2, 16, 65),    // output too long
		"$argon2id$v=16$m=65536,t=2,p=2$" + strings.Split(phc(64*1024, 2, 2, 16, 32), "$")[4] + "$" + strings.Split(phc(64*1024, 2, 2, 16, 32), "$")[5],
		"$argon2id$m=65536,t=2,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,t=2,p=2junk$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=-65536,t=2,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=99999999999,t=2,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$t=2,m=65536,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,t=2,p=2$not!base64$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		phc(64*1024, 2, 2, 16, 32) + "$extra",
		"",
		"garbage",
	} {
		if ValidHash(h) {
			t.Errorf("ValidHash(%q) = true, want false", h)
		}
	}
}

// A stored hash outside the bounds must fail the check cleanly.
func TestCheckPasswordArgon2Bounds(t *testing.T) {
	for _, h := range []string{
		phc(64*1024, 0, 2, 16, 32),
		phc(64*1024, 2, 0, 16, 32),
		phc(0, 2, 2, 16, 32),
		phc(256*1024+1, 2, 2, 16, 32),
		phc(64*1024, 11, 2, 16, 32),
		phc(64*1024, 2, 17, 16, 32),
		phc(64*1024, 2, 2, 0, 32),
		phc(64*1024, 2, 2, 16, 0),
		phc(64*1024, 2, 2, 16, 65),
		"garbage",
		"",
	} {
		ok, err := CheckPasswordErr(h, "pw", TierGeneral)
		if ok || !errors.Is(err, ErrInvalidHash) {
			t.Errorf("CheckPasswordErr(%q) = %v, %v; want false, ErrInvalidHash", h, ok, err)
		}
		if CheckPassword(h, "pw") {
			t.Errorf("CheckPassword(%q) = true, want false", h)
		}
	}
}

// Hashes the product writes, and a hash at the lower edges, verify.
func TestCheckPasswordArgon2Valid(t *testing.T) {
	h := HashPassword("correct horse")
	if !ValidHash(h) || !CheckPassword(h, "correct horse") || CheckPassword(h, "wrong") {
		t.Fatal("a product-generated hash does not verify")
	}
	salt := []byte("12345678")
	key := argon2.IDKey([]byte("pw"), salt, 1, 8*1024, 1, 16)
	edge := fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", 8*1024, 1, 1,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
	if !ValidHash(edge) || !CheckPassword(edge, "pw") || CheckPassword(edge, "no") {
		t.Fatal("a lower-edge hash does not verify")
	}
}

// Import refuses an out-of-bounds hash and names the account; a login
// against such a hash already stored fails cleanly.
func TestCreateUserHashArgon2Bounds(t *testing.T) {
	s, _, _ := open(t)
	_, err := s.CreateUserHash("mallory", phc(64*1024, 0, 2, 16, 32), RoleViewer, nil)
	if err == nil || !strings.Contains(err.Error(), "mallory") {
		t.Fatalf("CreateUserHash error = %v, want it to name the user", err)
	}
	if _, err := s.CreateUserHash("alice", HashPassword("alice-pass"), RoleViewer, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.Exec(`UPDATE users SET password=? WHERE username='alice'`, phc(64*1024, 2, 0, 16, 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate("alice", "alice-pass"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Authenticate with a stored out-of-bounds hash = %v, want ErrNotFound", err)
	}
}
