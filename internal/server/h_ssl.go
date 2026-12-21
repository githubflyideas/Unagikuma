package server

import (
	"net/http"
	"time"

	"github.com/githubflyideas/unagikuma/internal/store"
	"github.com/githubflyideas/unagikuma/internal/uicert"
)

func (s *Server) ensureSSL() (*uicert.Manager, error) {
	s.sslMu.Lock()
	defer s.sslMu.Unlock()
	if s.ssl != nil {
		return s.ssl, nil
	}
	m, err := uicert.New(s.app.DataDir())
	if err != nil {
		return nil, err
	}
	m.SetRenewalAllowed(func() bool { return s.app.License().RegisteredAt(time.Now()) })
	s.ssl = m
	return m, nil
}

func (s *Server) sslGet(_ http.ResponseWriter, _ *http.Request) (any, error) {
	m, err := s.ensureSSL()
	if err != nil {
		return nil, err
	}
	return m.Status(), nil
}

func (s *Server) sslPut(_ http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.ensureSSL()
	if err != nil {
		return nil, err
	}
	var req uicert.ApplyRequest
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	// Self-signed and uploaded certificates are free; automatic ACME
	// certificates are a registered feature.
	if req.Mode == uicert.ModeACME && !s.app.License().State().Registered {
		return nil, registrationError(s)
	}
	st, err := m.Apply(req)
	if err != nil {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
	}
	actor := ""
	if ai := authOf(r); ai != nil {
		actor = ai.user
	}
	_ = s.app.Store().Audit(store.AuditEntry{Actor: actor, Action: "ssl.update", Addr: s.ip(r), Detail: map[string]any{"mode": st.Mode, "redirect": st.Redirect}})
	return st, nil
}

func (s *Server) sslCertGet(_ http.ResponseWriter, _ *http.Request) (any, error) {
	m, err := s.ensureSSL()
	if err != nil {
		return nil, err
	}
	b, err := m.CertPEM()
	if err != nil {
		return nil, Errorf(http.StatusNotFound, CodeNotFound, "%v", err)
	}
	return map[string]string{"pem": string(b), "filename": "unagikuma.crt"}, nil
}
