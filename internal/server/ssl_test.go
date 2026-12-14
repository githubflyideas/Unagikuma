package server

import (
	"strings"
	"testing"
)

func TestSSLRequiresRegistrationAndLifecycle(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	// Self-signed/upload are free; only ACME needs registration.
	var er struct{ Code string }
	if c := e.do("PUT", "/api/v1/ssl", map[string]any{"mode": "acme", "domains": []string{"mon.example.com"}}, &er); c != 402 || er.Code != CodeRegistration {
		t.Fatalf("PUT /api/v1/ssl acme unregistered: %d %+v", c, er)
	}

	var st struct {
		Mode       string   `json:"mode"`
		Active     bool     `json:"active"`
		SelfSigned bool     `json:"self_signed"`
		Domains    []string `json:"domains"`
	}
	if c := e.do("GET", "/api/v1/ssl", nil, &st); c != 200 || st.Mode != "off" || st.Active {
		t.Fatalf("GET /api/v1/ssl default: %d %+v", c, st)
	}
	if c := e.do("PUT", "/api/v1/ssl", map[string]any{"mode": "self", "redirect": true, "sans": []string{"monitor.lan"}}, &st); c != 200 || !st.Active || !st.SelfSigned {
		t.Fatalf("PUT /api/v1/ssl self: %d %+v", c, st)
	}
	var cert struct {
		PEM      string `json:"pem"`
		Filename string `json:"filename"`
	}
	if c := e.do("GET", "/api/v1/ssl/cert", nil, &cert); c != 200 || !strings.Contains(cert.PEM, "BEGIN CERTIFICATE") {
		t.Fatalf("GET /api/v1/ssl/cert: %d %+v", c, cert)
	}
	e.register()
	if c := e.do("PUT", "/api/v1/ssl", map[string]any{"mode": "acme", "domains": []string{"mon.example.com"}}, &st); c != 200 || !st.Active || st.Mode != "acme" {
		t.Fatalf("PUT /api/v1/ssl acme: %d %+v", c, st)
	}
	if c := e.do("PUT", "/api/v1/ssl", map[string]any{"mode": "off"}, &st); c != 200 || st.Active || st.Mode != "off" {
		t.Fatalf("PUT /api/v1/ssl off: %d %+v", c, st)
	}
}
