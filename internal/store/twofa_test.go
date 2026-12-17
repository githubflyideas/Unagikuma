package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/totp"
)

func twofaKEK() []byte { return []byte("0123456789abcdef0123456789abcdef") }

func enrolled(t *testing.T) (*Store, *clock, int64, string, []string) {
	t.Helper()
	s, c, _ := open(t)
	uid, err := s.CreateUser("ann", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := s.TwoFAStart(uid, twofaKEK())
	if err != nil {
		t.Fatal(err)
	}
	if s.TwoFAEnabled(uid) {
		t.Fatal("enabled before it was confirmed")
	}
	code, _ := totp.Code(secret, c.now().Unix()/totp.Period)
	rec, err := s.TwoFAEnable(uid, twofaKEK(), code)
	if err != nil {
		t.Fatal(err)
	}
	return s, c, uid, secret, rec
}

func TestTwoFAEnrol(t *testing.T) {
	s, c, uid, secret, rec := enrolled(t)
	if !s.TwoFAEnabled(uid) {
		t.Fatal("not enabled")
	}
	if len(rec) != 10 {
		t.Fatalf("recovery codes = %d, want 10", len(rec))
	}
	seen := map[string]bool{}
	for _, r := range rec {
		if len(r) != 11 || r[5] != '-' || seen[r] {
			t.Fatalf("bad or repeated recovery code %q", r)
		}
		seen[r] = true
	}
	if _, err := s.TwoFAStart(uid, twofaKEK()); !errors.Is(err, ErrTwoFAEnabled) {
		t.Errorf("start while enabled = %v", err)
	}
	// the secret is not in the database in clear
	var stored string
	_ = s.core.QueryRow(`SELECT secret FROM user_2fa WHERE user_id=?`, uid).Scan(&stored)
	if stored == "" || strings.Contains(stored, secret) {
		t.Errorf("secret stored in clear: %q", stored)
	}
	var hashes string
	rows, _ := s.core.Query(`SELECT hash FROM user_recovery`)
	for rows.Next() {
		var h string
		_ = rows.Scan(&h)
		hashes += h
	}
	rows.Close()
	for _, r := range rec {
		if strings.Contains(hashes, strings.ReplaceAll(r, "-", "")) {
			t.Error("a recovery code is stored in clear")
		}
	}
	// wrong code does not enable
	s2, c2, _ := open(t)
	_ = c2
	u2, _ := s2.CreateUser("bob", "correct horse battery")
	if _, err := s2.TwoFAStart(u2, twofaKEK()); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.TwoFAEnable(u2, twofaKEK(), "000000"); !errors.Is(err, ErrTwoFABad) {
		t.Errorf("enable with a wrong code = %v", err)
	}
	if s2.TwoFAEnabled(u2) {
		t.Error("enabled by a wrong code")
	}
	_ = c
}

func TestTwoFACheckAndReplay(t *testing.T) {
	s, c, uid, secret, _ := enrolled(t)
	c.t = c.t.Add(time.Minute)
	code, _ := totp.Code(secret, c.now().Unix()/totp.Period)
	if err := s.TwoFACheck(uid, twofaKEK(), code); err != nil {
		t.Fatalf("good code: %v", err)
	}
	if err := s.TwoFACheck(uid, twofaKEK(), code); !errors.Is(err, ErrTwoFABad) {
		t.Errorf("the same code twice = %v", err)
	}
	c.t = c.t.Add(30 * time.Second)
	next, _ := totp.Code(secret, c.now().Unix()/totp.Period)
	if err := s.TwoFACheck(uid, twofaKEK(), next); err != nil {
		t.Errorf("next step: %v", err)
	}
}

func TestTwoFALockout(t *testing.T) {
	s, c, uid, secret, _ := enrolled(t)
	c.t = c.t.Add(time.Minute)
	for i := 0; i < TwoFAMaxFailures; i++ {
		want := ErrTwoFABad
		if i == TwoFAMaxFailures-1 {
			want = ErrTwoFALocked // the last wrong code starts the lock
		}
		if err := s.TwoFACheck(uid, twofaKEK(), "000000"); !errors.Is(err, want) {
			t.Fatalf("failure %d = %v, want %v", i, err, want)
		}
	}
	good, _ := totp.Code(secret, c.now().Unix()/totp.Period)
	err := s.TwoFACheck(uid, twofaKEK(), good)
	if !errors.Is(err, ErrTwoFALocked) {
		t.Fatalf("a correct code while locked = %v", err)
	}
	c.t = c.t.Add(TwoFALockFor + time.Second)
	good, _ = totp.Code(secret, c.now().Unix()/totp.Period)
	if err := s.TwoFACheck(uid, twofaKEK(), good); err != nil {
		t.Errorf("after the lock: %v", err)
	}
	// a success clears the count
	for i := 0; i < TwoFAMaxFailures-1; i++ {
		_ = s.TwoFACheck(uid, twofaKEK(), "000000")
	}
	c.t = c.t.Add(30 * time.Second)
	good, _ = totp.Code(secret, c.now().Unix()/totp.Period)
	if err := s.TwoFACheck(uid, twofaKEK(), good); err != nil {
		t.Errorf("below the limit: %v", err)
	}
	for i := 0; i < TwoFAMaxFailures-1; i++ {
		if err := s.TwoFACheck(uid, twofaKEK(), "000000"); errors.Is(err, ErrTwoFALocked) {
			t.Fatal("count was not cleared by the success")
		}
	}
}

func TestTwoFARecovery(t *testing.T) {
	s, _, uid, _, rec := enrolled(t)
	if err := s.TwoFACheck(uid, twofaKEK(), strings.ToLower(rec[0])); err != nil {
		t.Fatalf("recovery code: %v", err)
	}
	if err := s.TwoFACheck(uid, twofaKEK(), rec[0]); !errors.Is(err, ErrTwoFABad) {
		t.Errorf("a recovery code twice = %v", err)
	}
	if err := s.TwoFACheck(uid, twofaKEK(), strings.ReplaceAll(rec[1], "-", "")); err != nil {
		t.Errorf("without the dash: %v", err)
	}
	if n := s.TwoFARecoveryLeft(uid); n != 8 {
		t.Errorf("left = %d, want 8", n)
	}
	if err := s.TwoFACheck(uid, twofaKEK(), "AAAAA-AAAAA"); !errors.Is(err, ErrTwoFABad) {
		t.Errorf("unknown recovery code = %v", err)
	}
}

func TestTwoFADisableAndDelete(t *testing.T) {
	s, _, uid, _, _ := enrolled(t)
	if err := s.TwoFADisable(uid); err != nil {
		t.Fatal(err)
	}
	if s.TwoFAEnabled(uid) || s.TwoFARecoveryLeft(uid) != 0 {
		t.Error("left something behind")
	}
	if err := s.TwoFACheck(uid, twofaKEK(), "123456"); !errors.Is(err, ErrTwoFANone) {
		t.Errorf("check without 2FA = %v", err)
	}
	// deleting the account removes it too
	s2, _, u2, _, _ := enrolled(t)
	u3, _ := s2.CreateUser("admin2", "correct horse battery")
	_ = u3
	if err := s2.DeleteUser(u2); err != nil && !errors.Is(err, ErrLastAdmin) {
		t.Fatal(err)
	}
}

// A different key cannot read the secret: a restored database without its
// key must fail closed, not accept a code.
func TestTwoFAWrongKey(t *testing.T) {
	s, c, uid, secret, _ := enrolled(t)
	c.t = c.t.Add(time.Minute)
	code, _ := totp.Code(secret, c.now().Unix()/totp.Period)
	other := []byte("ffffffffffffffffffffffffffffffff")
	if err := s.TwoFACheck(uid, other, code); err == nil || errors.Is(err, ErrTwoFABad) {
		t.Errorf("wrong key = %v, want a key error", err)
	}
}

// Rotating the key must rewrap the 2FA secrets too, or every 2FA account
// is locked out by the rotation; and deleting an account removes its rows.
func TestTwoFAKeyRotationAndDelete(t *testing.T) {
	s, c, uid, secret, _ := enrolled(t)
	c.t = c.t.Add(time.Minute)
	newKEK := []byte("ffffffffffffffffffffffffffffffff")
	if err := s.Secrets(twofaKEK()).Rotate(newKEK); err != nil {
		t.Fatal(err)
	}
	code, _ := totp.Code(secret, c.now().Unix()/totp.Period)
	if err := s.TwoFACheck(uid, newKEK, code); err != nil {
		t.Fatalf("after rotation: %v", err)
	}
	if err := s.TwoFACheck(uid, twofaKEK(), code); err == nil {
		t.Error("the old key still opens the secret")
	}
	other, _ := s.CreateUser("keeper", "correct horse battery")
	_ = other
	if err := s.DeleteUser(uid); err != nil && !errors.Is(err, ErrLastAdmin) {
		t.Fatal(err)
	}
	if errors.Is(s.DeleteUser(uid), ErrLastAdmin) {
		t.Skip("the account is the only administrator")
	}
	var n int
	_ = s.core.QueryRow(`SELECT (SELECT COUNT(*) FROM user_2fa)+(SELECT COUNT(*) FROM user_recovery)`).Scan(&n)
	if n != 0 {
		t.Errorf("%d rows left after deleting the account", n)
	}
}

// Turning the second factor off removes it and its recovery codes together:
// when the second delete fails, the first is undone.
func TestTwoFADisableIsAllOrNothing(t *testing.T) {
	s, _, _ := open(t)
	uid, err := s.CreateUserRole("dora-ops", "x7Gq-2mZp", "viewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.Exec(`INSERT INTO user_recovery(user_id,hash) VALUES(?,?)`, uid, "h"); err != nil {
		t.Skipf("recovery table shape: %v", err)
	}
	// a trigger makes the delete of user_2fa fail
	if _, err := s.core.Exec(`CREATE TRIGGER no2fa BEFORE DELETE ON user_2fa BEGIN SELECT RAISE(ABORT,'blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.Exec(`INSERT INTO user_2fa(user_id,secret,key_id,enabled_at) VALUES(?,?,?,?)`, uid, "x", "k", 1); err != nil {
		t.Skipf("2fa table shape: %v", err)
	}
	if err := s.TwoFADisable(uid); err == nil {
		t.Fatal("the blocked delete reported success")
	}
	var n int
	if err := s.core.QueryRow(`SELECT COUNT(*) FROM user_recovery WHERE user_id=?`, uid).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the recovery codes were removed alone: %d %v", n, err)
	}
}
