package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/totp"
)

// sealUnbound seals a value with no binding to its row, as a value written
// into the database file from outside would be.
func sealUnbound(t *testing.T, key, plain []byte) string {
	t.Helper()
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, nil))
}

// A sealed value opens only in its own row: one whose database file was
// written to cannot make a secret answer as another.
func TestSecretIsBoundToItsName(t *testing.T) {
	s, _, _ := open(t)
	x := s.Secrets(twofaKEK())
	if err := x.Put("a", "value-of-a", nil); err != nil {
		t.Fatal(err)
	}
	if err := x.Put("b", "value-of-b", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.Exec(`UPDATE secrets SET dek=(SELECT dek FROM secrets WHERE name='b'), value=(SELECT value FROM secrets WHERE name='b') WHERE name='a'`); err != nil {
		t.Fatal(err)
	}
	if v, err := x.Get("a"); err == nil {
		t.Fatalf("a now answers with %q: a sealed value was moved to another name", v)
	}
	if v, err := x.Get("b"); err != nil || v != "value-of-b" {
		t.Fatalf("b: %q %v", v, err)
	}
}

// The second factor of one account does not open as another's.
func TestTwoFASecretIsBoundToItsAccount(t *testing.T) {
	s, c, uid, annSecret, _ := enrolled(t)
	other, err := s.CreateUser("bob", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TwoFAStart(other, twofaKEK()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.Exec(`UPDATE user_2fa SET secret=(SELECT secret FROM user_2fa WHERE user_id=?) WHERE user_id=?`, uid, other); err != nil {
		t.Fatal(err)
	}
	code, _ := totp.Code(annSecret, c.now().Unix()/totp.Period)
	if _, err := s.TwoFAEnable(other, twofaKEK(), code); err == nil {
		t.Fatal("bob's second factor opened with the sealed secret of ann")
	}
}

// A value sealed without the binding to its row is refused, whether it comes
// as a secret or as a second factor.
func TestUnboundSealedValuesAreRefused(t *testing.T) {
	s, _, _ := open(t)
	kek := twofaKEK()
	dek := []byte("fedcba9876543210fedcba9876543210")
	if _, err := s.core.Exec(`INSERT INTO secrets(name,key_id,dek,value,scopes,updated_at) VALUES('planted',?,?,?,'null',1)`,
		keyID(kek), sealUnbound(t, kek, dek), sealUnbound(t, dek, []byte("planted"))); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Secrets(kek).Get("planted"); err == nil {
		t.Fatalf("an unbound value was taken: %q", v)
	}
	if _, err := s.unseal(kek, sealUnbound(t, kek, []byte("x")), "2fa/1"); err == nil {
		t.Fatal("an unbound second factor was taken")
	}
	// What is sealed here carries its binding.
	x := s.Secrets(kek)
	if err := x.Put("fresh", "kept", nil); err != nil {
		t.Fatal(err)
	}
	var val, wrapped string
	s.core.QueryRow(`SELECT value, dek FROM secrets WHERE name='fresh'`).Scan(&val, &wrapped)
	if !strings.HasPrefix(val, "v2:") || !strings.HasPrefix(wrapped, "v2:") {
		t.Fatalf("sealed without the binding: %.6s %.6s", val, wrapped)
	}
	if v, err := x.Get("fresh"); err != nil || v != "kept" {
		t.Fatalf("read back: %q %v", v, err)
	}
}
