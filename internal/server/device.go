package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// deviceCookiePrefix is the stem of the device cookie, which marks a
// browser that has already signed in successfully. The installation
// number is appended like the session cookie.
const (
	deviceCookiePrefix = "unagikuma_device"
	deviceTTL          = 30 * 24 * time.Hour
)

func (s *Server) deviceCookie() string {
	id := s.app.License().InstallationID()
	if id == "" {
		return deviceCookiePrefix
	}
	return deviceCookiePrefix + "_" + id
}

func (s *Server) setDeviceCookie(w http.ResponseWriter, r *http.Request, username string) {
	val, err := s.signDevice(username, s.now().Add(deviceTTL))
	if err != nil {
		s.log.Warn("device cookie: cannot sign", "err", err)
		return
	}
	path := s.urlPrefix(r) + "/"
	http.SetCookie(w, &http.Cookie{
		Name: s.deviceCookie(), Value: val, Path: path, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: s.opts.SecureCookies || viaHTTPS(r),
		MaxAge: int(deviceTTL.Seconds()),
	})
}

func (s *Server) signDevice(username string, exp time.Time) (string, error) {
	key, err := s.app.Store().InstanceKey()
	if err != nil {
		return "", err
	}
	nonce := randomHex(8)
	payload := username + "|" + strconv.FormatInt(exp.Unix(), 10) + "|" + nonce
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(payload))
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(payload)) + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

// parseDeviceCookie returns the cookie's identity (a hash of its
// value, used as a failure key) and the username it was issued to.
func (s *Server) parseDeviceCookie(r *http.Request) (id, username string, ok bool) {
	c, err := r.Cookie(s.deviceCookie())
	if err != nil || c.Value == "" {
		return "", "", false
	}
	enc := base64.RawURLEncoding
	raw, mac, okSplit := strings.Cut(c.Value, ".")
	if !okSplit {
		return "", "", false
	}
	payload, err1 := enc.DecodeString(raw)
	sum, err2 := enc.DecodeString(mac)
	if err1 != nil || err2 != nil {
		return "", "", false
	}
	key, err := s.app.Store().InstanceKey()
	if err != nil {
		return "", "", false
	}
	want := hmac.New(sha256.New, []byte(key))
	want.Write(payload)
	if !hmac.Equal(sum, want.Sum(nil)) {
		return "", "", false
	}
	user, rest, okUser := strings.Cut(string(payload), "|")
	expStr, _, okExp := strings.Cut(rest, "|")
	if !okUser || !okExp || user == "" {
		return "", "", false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || !s.now().Before(time.Unix(exp, 0)) {
		return "", "", false
	}
	h := sha256.Sum256([]byte(c.Value))
	return hex.EncodeToString(h[:]), user, true
}

// deviceTrusted reports whether r carries a still-valid device cookie
// for username that has not itself been locked out by its own failures.
func (s *Server) deviceTrusted(r *http.Request, username string) (id string, ok bool) {
	id, user, ok := s.parseDeviceCookie(r)
	if !ok || user != username {
		return id, false
	}
	if _, locked := s.loginDevice.Locked(id, s.now()); locked {
		return id, false
	}
	return id, true
}
