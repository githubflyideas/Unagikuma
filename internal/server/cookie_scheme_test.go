package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Turning HTTPS off must not strand sign-in: the Secure session cookie
// set over HTTPS cannot be overwritten from plain HTTP, so plain HTTP
// uses its own cookie name.
func TestSessionCookieNameDiffersByScheme(t *testing.T) {
	s := &Server{}
	httpsReq := httptest.NewRequest("GET", "https://example.test/", nil)
	httpsReq.TLS = &tls.ConnectionState{}
	httpReq := httptest.NewRequest("GET", "http://example.test/", nil)
	if s.sessionCookieFor(httpsReq) == s.sessionCookieFor(httpReq) {
		t.Fatal("session cookie name must differ between HTTPS and plain HTTP")
	}
	if s.deviceCookieFor(httpsReq) == s.deviceCookieFor(httpReq) {
		t.Fatal("device cookie name must differ between HTTPS and plain HTTP")
	}
	// Plain HTTP sign-in sets a cookie the browser will send back.
	rr := httptest.NewRecorder()
	s.setSessionCookie(rr, httpReq, "sid", 3600)
	cookies := rr.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != s.sessionCookieFor(httpReq) || cookies[0].Secure {
		t.Fatalf("plain HTTP cookie = %+v", cookies)
	}
	// Reading prefers the request scheme's cookie.
	req := httptest.NewRequest("GET", "http://example.test/", nil)
	req.AddCookie(&http.Cookie{Name: s.sessionCookieFor(httpReq), Value: "plain"})
	req.AddCookie(&http.Cookie{Name: s.sessionCookie(), Value: "secure"})
	c, err := s.requestSessionCookie(req)
	if err != nil || c.Value != "plain" {
		t.Fatalf("requestSessionCookie = %v, %v", c, err)
	}
}
