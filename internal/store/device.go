package store

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// DeviceToken signs a device mark for username that is valid until exp:
// "user|exp|nonce" and its HMAC with the installation key. The server sets
// it as the device cookie after a sign-in; `unagikuma device-link` puts a
// short-lived one in a link for a browser that has never signed in.
func (s *Store) DeviceToken(username string, exp time.Time) (string, error) {
	key, err := s.instanceKey()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	payload := username + "|" + strconv.FormatInt(exp.Unix(), 10) + "|" + hex.EncodeToString(nonce)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(payload))
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(payload)) + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

// VerifyDeviceToken returns the user a token was signed for, when the
// signature is right and it has not expired at now.
func (s *Store) VerifyDeviceToken(value string, now time.Time) (string, bool) {
	enc := base64.RawURLEncoding
	raw, mac, ok := strings.Cut(value, ".")
	if !ok {
		return "", false
	}
	payload, err1 := enc.DecodeString(raw)
	sum, err2 := enc.DecodeString(mac)
	if err1 != nil || err2 != nil {
		return "", false
	}
	key, err := s.instanceKey()
	if err != nil {
		return "", false
	}
	want := hmac.New(sha256.New, []byte(key))
	want.Write(payload)
	if !hmac.Equal(sum, want.Sum(nil)) {
		return "", false
	}
	user, rest, okUser := strings.Cut(string(payload), "|")
	expStr, _, okExp := strings.Cut(rest, "|")
	if !okUser || !okExp || user == "" {
		return "", false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || !now.Before(time.Unix(exp, 0)) {
		return "", false
	}
	return user, true
}
