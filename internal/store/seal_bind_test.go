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

// sealLegacy is how values were sealed before they were bound to the row
// that holds them: no additional data.
func sealLegacy(t *testing.T, key, plain []byte) string {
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

// What an earlier version sealed is still read, is sealed again bound to
// its row when the store is opened with the key, and after that nothing
// without the binding is taken.
func TestLegacySealedValuesAreUpgraded(t *testing.T) {
	s, _, _ := open(t)
	kek := twofaKEK()
	dek := []byte("fedcba9876543210fedcba9876543210")
	if _, err := s.core.Exec(`INSERT INTO secrets(name,key_id,dek,value,scopes,updated_at) VALUES('old',?,?,?,'null',1)`,
		keyID(kek), sealLegacy(t, kek, dek), sealLegacy(t, dek, []byte("kept"))); err != nil {
		t.Fatal(err)
	}
	x := s.Secrets(kek)
	if v, err := x.Get("old"); err != nil || v != "kept" {
		t.Fatalf("legacy secret: %q %v", v, err)
	}
	var val, wrapped string
	s.core.QueryRow(`SELECT value, dek FROM secrets WHERE name='old'`).Scan(&val, &wrapped)
	if !strings.HasPrefix(val, "v2:") || !strings.HasPrefix(wrapped, "v2:") {
		t.Fatalf("not sealed again: %.6s %.6s", val, wrapped)
	}
	if v, err := x.Get("old"); err != nil || v != "kept" {
		t.Fatalf("after the upgrade: %q %v", v, err)
	}
	// A value without the binding is no longer taken.
	if _, err := s.core.Exec(`INSERT INTO secrets(name,key_id,dek,value,scopes,updated_at) VALUES('planted',?,?,?,'null',1)`,
		keyID(kek), sealLegacy(t, kek, dek), sealLegacy(t, dek, []byte("planted"))); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Secrets(kek).Get("planted"); err == nil {
		t.Fatalf("an unbound value was taken: %q", v)
	}
}
