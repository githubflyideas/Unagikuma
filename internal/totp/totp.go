// Package totp is the time-based one-time password of RFC 6238 with the
// settings every authenticator app reads: SHA-1, 6 digits, 30 seconds.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// Period is how many seconds a code lasts.
	Period = 30
	// Digits is the length of a code.
	Digits = 6
	// Skew is how many periods either side of now are accepted, for a clock
	// that is a little off.
	Skew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret is a new random secret, 160 bits, in the base32 an app reads.
func NewSecret() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic("totp: no randomness: " + err.Error())
	}
	return b32.EncodeToString(b)
}

// Code is the code of one 30-second step (unix time / Period).
func Code(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil || len(key) < 10 {
		return "", errors.New("totp: not a valid secret")
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	h := hmac.New(sha1.New, key)
	h.Write(msg[:])
	sum := h.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", Digits, v%1000000), nil
}

// Verify checks a code a person typed against now, within Skew steps. A
// step is good once: lastStep is the latest step already accepted, and a
// code of that step or an earlier one is refused, so a code seen over a
// shoulder or in a log cannot be used again. It returns the step it matched.
func Verify(secret, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code))
	if len(code) != Digits {
		return 0, false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	cur := now.Unix() / Period
	var matched int64
	// Every step in the window is compared, so the time taken does not say
	// which one a code was close to.
	for s := cur - Skew; s <= cur+Skew; s++ {
		want, err := Code(secret, s)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 && s > lastStep {
			matched = s
		}
	}
	return matched, matched != 0
}

// URI is the otpauth:// address an authenticator app takes as a QR code.
func URI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(Digits))
	q.Set("period", fmt.Sprint(Period))
	// url.Values encodes a space as +, which some apps read literally.
	return "otpauth://totp/" + label + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}
