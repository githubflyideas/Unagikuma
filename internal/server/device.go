package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"
)

// deviceCookiePrefix is the stem of the device cookie, which marks a
// browser that has already signed in successfully. The installation
// number is appended like the session cookie.
const (
	deviceCookiePrefix = "unagikuma_device"
	deviceTTL          = 30 * 24 * time.Hour
)

// deviceCookieFor mirrors sessionCookieFor: plain HTTP gets its own
// name so a Secure device cookie cannot block it after HTTPS is off.
func (s *Server) deviceCookieFor(r *http.Request) string {
	if s.opts.SecureCookies || s.viaHTTPS(r) {
		return s.deviceCookie()
	}
	return s.deviceCookie() + "_http"
}

func (s *Server) deviceCookie() string {
	if s.app == nil {
		return deviceCookiePrefix
	}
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
		Name: s.deviceCookieFor(r), Value: val, Path: path, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: s.opts.SecureCookies || s.viaHTTPS(r),
		MaxAge: int(deviceTTL.Seconds()),
	})
}

func (s *Server) signDevice(username string, exp time.Time) (string, error) {
	return s.app.Store().DeviceToken(username, exp)
}

// parseDeviceCookie returns the cookie's identity (a hash of its
// value, used as a failure key) and the username it was issued to.
func (s *Server) parseDeviceCookie(r *http.Request) (id, username string, ok bool) {
	c, err := r.Cookie(s.deviceCookieFor(r))
	if err != nil {
		c, err = r.Cookie(s.deviceCookie())
	}
	if err != nil || c.Value == "" {
		return "", "", false
	}
	user, ok := s.app.Store().VerifyDeviceToken(c.Value, s.now())
	if !ok {
		return "", "", false
	}
	h := sha256.Sum256([]byte(c.Value))
	return hex.EncodeToString(h[:]), user, true
}

// deviceLink takes the token of a link made by `unagikuma device-link`
// on the server and marks this browser as a known device of that user:
// it can then sign in while the account is locked by a flood of wrong
// passwords. It signs nobody in; the password is still needed.
func (s *Server) deviceLink(w http.ResponseWriter, r *http.Request) {
	user, ok := s.app.Store().VerifyDeviceToken(r.URL.Query().Get("t"), s.now())
	if !ok {
		http.Error(w, "This device link is not valid or has expired. Make a new one on the server with: unagikuma device-link USER", http.StatusBadRequest)
		return
	}
	s.setDeviceCookie(w, r, user)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.urlPrefix(r)+"/", http.StatusFound)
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
