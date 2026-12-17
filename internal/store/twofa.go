package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/totp"
)

// Two-factor sign-in limits.
const (
	TwoFAMaxFailures = 5                // wrong codes in a row before the lock
	TwoFALockFor     = 15 * time.Minute // how long the lock holds
	twoFARecovery    = 10               // recovery codes issued at enrolment
)

var (
	ErrTwoFAEnabled = errors.New("two-factor sign-in is already on")
	ErrTwoFANone    = errors.New("two-factor sign-in is not on for this account")
	ErrTwoFABad     = errors.New("the code is wrong or was already used")
	ErrTwoFALocked  = errors.New("too many wrong codes; try again later")
	ErrTwoFAKey     = errors.New("the 2FA secret was sealed with a different key (unagikuma.key changed?)")
)

// TwoFAStart creates (or replaces) a pending secret and returns it for the
// authenticator app. It is not in force until TwoFAEnable confirms a code.
func (s *Store) TwoFAStart(uid int64, kek []byte) (string, error) {
	secret := totp.NewSecret()
	sealed, err := seal(kek, []byte(secret), aadTwoFA(uid))
	if err != nil {
		return "", err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	var on sql.NullInt64
	err = s.core.QueryRow(`SELECT enabled_at FROM user_2fa WHERE user_id=?`, uid).Scan(&on)
	if err == nil && on.Valid {
		return "", ErrTwoFAEnabled
	}
	_, err = s.core.Exec(`INSERT INTO user_2fa(user_id,key_id,secret) VALUES(?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET key_id=excluded.key_id,secret=excluded.secret,last_step=0,failed=0,locked_until=0`,
		uid, keyID(kek), sealed)
	return secret, err
}

// TwoFAEnable confirms the pending secret with a code, turns the second
// factor on and returns the recovery codes: the only time they are shown.
func (s *Store) TwoFAEnable(uid int64, kek []byte, code string) ([]string, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	secret, last, on, _, _, err := s.twoFARow(uid, kek)
	if err != nil {
		return nil, err
	}
	if on {
		return nil, ErrTwoFAEnabled
	}
	step, ok := totp.Verify(secret, code, s.now(), last)
	if !ok {
		return nil, ErrTwoFABad
	}
	codes := make([]string, twoFARecovery)
	tx, err := s.core.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`DELETE FROM user_recovery WHERE user_id=?`, uid); err != nil {
		return nil, err
	}
	for i := range codes {
		codes[i] = newRecoveryCode()
		if _, err = tx.Exec(`INSERT INTO user_recovery(user_id,hash) VALUES(?,?)`, uid, sha(recoveryKey(codes[i]))); err != nil {
			return nil, err
		}
	}
	if _, err = tx.Exec(`UPDATE user_2fa SET enabled_at=?,last_step=?,failed=0,locked_until=0 WHERE user_id=?`, ms(s.now()), step, uid); err != nil {
		return nil, err
	}
	return codes, tx.Commit()
}

// TwoFACheck verifies a sign-in code: an authenticator code (each used
// once) or a recovery code (each used once). After TwoFAMaxFailures wrong
// ones the account refuses every code, even a right one, for TwoFALockFor.
func (s *Store) TwoFACheck(uid int64, kek []byte, code string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	secret, last, on, failed, locked, err := s.twoFARow(uid, kek)
	if err != nil {
		return err
	}
	if !on {
		return ErrTwoFANone
	}
	now := s.now()
	if locked > ms(now) {
		return ErrTwoFALocked
	}
	if failed >= TwoFAMaxFailures { // a lock that has run out starts a fresh count
		failed = 0
	}
	ok := false
	var step int64
	if k := recoveryKey(code); len(k) == 10 {
		res, e := s.core.Exec(`UPDATE user_recovery SET used_at=? WHERE user_id=? AND hash=? AND used_at IS NULL`, ms(now), uid, sha(k))
		if e != nil {
			return e
		}
		n, _ := res.RowsAffected()
		ok, step = n > 0, last
	} else {
		step, ok = totp.Verify(secret, code, now, last)
	}
	if !ok {
		failed++
		var until int64
		if failed >= TwoFAMaxFailures {
			until = ms(now.Add(TwoFALockFor))
		}
		_, _ = s.core.Exec(`UPDATE user_2fa SET failed=?,locked_until=? WHERE user_id=?`, failed, until, uid)
		if until != 0 {
			return ErrTwoFALocked
		}
		return ErrTwoFABad
	}
	_, err = s.core.Exec(`UPDATE user_2fa SET last_step=?,failed=0,locked_until=0 WHERE user_id=?`, step, uid)
	return err
}

// TwoFADisable removes the second factor and its recovery codes.
func (s *Store) TwoFADisable(uid int64) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	// both or neither: a failure between the two must not leave a user with
	// no second factor but recovery codes, or the reverse
	tx, err := s.core.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM user_recovery WHERE user_id=?`, uid); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM user_2fa WHERE user_id=?`, uid); err != nil {
		return err
	}
	return tx.Commit()
}

// TwoFAEnabled reports whether signing in needs a second factor.
func (s *Store) TwoFAEnabled(uid int64) bool {
	var on sql.NullInt64
	err := s.core.QueryRow(`SELECT enabled_at FROM user_2fa WHERE user_id=?`, uid).Scan(&on)
	return err == nil && on.Valid
}

// TwoFARecoveryLeft counts the unused recovery codes.
func (s *Store) TwoFARecoveryLeft(uid int64) int {
	var n int
	_ = s.core.QueryRow(`SELECT COUNT(*) FROM user_recovery WHERE user_id=? AND used_at IS NULL`, uid).Scan(&n)
	return n
}

// twoFARow reads and unseals a row (write lock held). An unknown row is
// ErrTwoFANone.
func (s *Store) twoFARow(uid int64, kek []byte) (secret string, last int64, on bool, failed int, locked int64, err error) {
	var kid, sealed string
	var en sql.NullInt64
	err = s.core.QueryRow(`SELECT key_id,secret,enabled_at,last_step,failed,locked_until FROM user_2fa WHERE user_id=?`, uid).
		Scan(&kid, &sealed, &en, &last, &failed, &locked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, 0, 0, ErrTwoFANone
	}
	if err != nil {
		return
	}
	if kid != keyID(kek) {
		return "", 0, false, 0, 0, ErrTwoFAKey
	}
	b, e := s.unseal(kek, sealed, aadTwoFA(uid))
	if e != nil {
		return "", 0, false, 0, 0, ErrTwoFAKey
	}
	return string(b), last, en.Valid, failed, locked, nil
}

// newRecoveryCode is 50 random bits as XXXXX-XXXXX.
func newRecoveryCode() string {
	b := make([]byte, 7)
	_, _ = rand.Read(b)
	s := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)[:10]
	return s[:5] + "-" + s[5:]
}

// recoveryKey normalises what a person typed: no dashes or spaces, upper case.
func recoveryKey(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
}

// The same, with the key this Secrets was opened with.

func (x *Secrets) TwoFAStart(uid int64) (string, error) { return x.s.TwoFAStart(uid, x.kek) }
func (x *Secrets) TwoFAEnable(uid int64, code string) ([]string, error) {
	return x.s.TwoFAEnable(uid, x.kek, code)
}
func (x *Secrets) TwoFACheck(uid int64, code string) error { return x.s.TwoFACheck(uid, x.kek, code) }
