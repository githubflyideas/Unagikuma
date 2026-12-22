// Package uicert manages the web UI's HTTPS certificate: disabled
// (plain HTTP), 1-year auto-renewing self-signed (the default on a
// fresh installation), uploaded PEM, or Traefik-style automatic
// Let's Encrypt (ACME) certificates. An existing installation that
// upgrades keeps whatever it had; it is never switched by itself.
package uicert

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

const (
	ModeOff    = "off"
	ModeSelf   = "self"
	ModeUpload = "upload"
	ModeACME   = "acme"

	SelfLife  = 365 * 24 * time.Hour
	SelfRenew = 30 * 24 * time.Hour

	sslDirName = "ssl"
	configFile = "config.json"
	certFile   = "tls.crt"
	keyFile    = "tls.key"
	acmeDir    = "acme"
)

// Config is persisted under <dataDir>/ssl/config.json.
type Config struct {
	Mode     string   `json:"mode"`
	Redirect bool     `json:"redirect,omitempty"`
	SANs     []string `json:"sans,omitempty"`
	Domains  []string `json:"domains,omitempty"`
	Email    string   `json:"email,omitempty"`
	// StrictSNI refuses ACME handshakes whose SNI is missing or not a
	// configured domain. Default off: such handshakes get the first
	// configured domain's certificate, so clients without SNI and
	// health checks by IP keep working.
	StrictSNI bool `json:"strict_sni,omitempty"`
}

// ApplyRequest updates the SSL configuration.
type ApplyRequest struct {
	Mode      string   `json:"mode"`
	Redirect  bool     `json:"redirect"`
	SANs      []string `json:"sans,omitempty"`
	Domains   []string `json:"domains,omitempty"`
	Email     string   `json:"email,omitempty"`
	StrictSNI bool     `json:"strict_sni,omitempty"`
	CertPEM   string   `json:"cert_pem,omitempty"`
	KeyPEM    string   `json:"key_pem,omitempty"`
}

// Status describes the current UI HTTPS state.
type Status struct {
	Mode        string    `json:"mode"`
	Redirect    bool      `json:"redirect"`
	SANs        []string  `json:"sans,omitempty"`
	Domains     []string  `json:"domains,omitempty"`
	Email       string    `json:"email,omitempty"`
	StrictSNI   bool      `json:"strict_sni,omitempty"`
	CLILocked   bool      `json:"cli_locked,omitempty"`
	CLIHTTP     bool      `json:"cli_http,omitempty"`
	Active      bool      `json:"active"`
	SelfSigned  bool      `json:"self_signed,omitempty"`
	Names       []string  `json:"names,omitempty"`
	NotAfter    time.Time `json:"not_after,omitzero"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Error       string    `json:"error,omitempty"`
	Warnings    []string  `json:"warnings,omitempty"`
}

// Manager holds the active UI certificate and serves live updates without restart.
type Manager struct {
	dir       string
	mu        sync.RWMutex
	cfg       Config
	cert      *tls.Certificate
	leaf      *x509.Certificate
	acmeMgr   *autocert.Manager
	cliLocked bool
	cliHTTP   bool
	lastErr   string
	warnings  []string
	// renewalAllowed reports whether ACME issuance/renewal may run.
	// Nil means always allowed (tests and callers without a licence
	// concept). The server wires it to the registration state:
	// automatic certificates are a registered feature, so when the
	// licence expires or is removed renewal stops, while a
	// certificate already issued keeps serving until its own expiry.
	renewalAllowed func() bool
	// trustedProxy reports peers whose X-Forwarded-Proto is honoured
	// (an L7 proxy terminating TLS in front of a plain-HTTP backend).
	// Nil trusts nobody: the header is then only a claim any client
	// can send, and the HTTPS redirect still applies.
	trustedProxy func(net.IP) bool
}

// SetTrustedProxy wires the --trusted-proxy list so a TLS-terminating
// L7 proxy's X-Forwarded-Proto: https stops the plain-HTTP redirect
// from looping. L4 passthrough needs nothing: TLS reaches us directly.
func (m *Manager) SetTrustedProxy(f func(net.IP) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trustedProxy = f
}

// viaTrustedHTTPS reports an externally-HTTPS request relayed by a
// trusted L7 proxy over plain HTTP.
func (m *Manager) viaTrustedHTTPS(r *http.Request) bool {
	m.mu.RLock()
	f := m.trustedProxy
	m.mu.RUnlock()
	if f == nil {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !f(ip) {
		return false
	}
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// SetRenewalAllowed wires the registration check for ACME issuance
// and renewal. It is consulted on every handshake, challenge and
// cache write, so a licence expiring or being removed takes effect
// without a restart.
func (m *Manager) SetRenewalAllowed(f func() bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.renewalAllowed = f
}

func (m *Manager) renewalOK() bool {
	m.mu.RLock()
	f := m.renewalAllowed
	m.mu.RUnlock()
	return f == nil || f()
}

// gatedCache refuses to store a newly issued or renewed certificate
// (or a new account key) while renewal is not allowed. autocert's
// background renewal loop then fails before it can replace the
// serving certificate, so an expired licence cannot keep ACME
// alive indefinitely. Reads pass through: the certificate already
// issued is still served until it expires.
type gatedCache struct {
	dir string
	ok  func() bool
}

func (c gatedCache) Get(ctx context.Context, name string) ([]byte, error) {
	return autocert.DirCache(c.dir).Get(ctx, name)
}

func (c gatedCache) Put(ctx context.Context, name string, data []byte) error {
	if !c.ok() {
		return errors.New("automatic ACME certificates need a registered installation; renewal is stopped")
	}
	return autocert.DirCache(c.dir).Put(ctx, name, data)
}

func (c gatedCache) Delete(ctx context.Context, name string) error {
	return autocert.DirCache(c.dir).Delete(ctx, name)
}

// New initializes a Manager from dataDir/ssl for an installation that
// already exists: with no saved choice it stays on plain HTTP, so an
// upgrade never switches the console to HTTPS by itself.
func New(dataDir string) (*Manager, error) {
	return newManager(dataDir, false)
}

// NewInstall is New for a start that knows whether this is a fresh
// installation (no account has been created yet). A fresh installation
// with no saved choice starts on a self-signed certificate and
// redirects plain HTTP to it: staying on plain HTTP left owners
// signing in over an unencrypted page (and, with a Secure session
// cookie from an earlier HTTPS visit, unable to sign in at all).
// The redirect can be turned off in Settings; a saved choice —
// including plain HTTP chosen during the first run — always wins.
func NewInstall(dataDir string, fresh bool) (*Manager, error) {
	return newManager(dataDir, fresh)
}

func newManager(dataDir string, fresh bool) (*Manager, error) {
	m := &Manager{
		dir: filepath.Join(dataDir, sslDirName),
		cfg: Config{Mode: ModeOff},
	}
	b, err := os.ReadFile(filepath.Join(m.dir, configFile))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if fresh {
				m.cfg = Config{Mode: ModeSelf, Redirect: true}
				if err := m.ensureSelfSignedLocked(false); err != nil {
					m.lastErr = err.Error()
				} else if err := m.saveConfigLocked(); err != nil {
					m.lastErr = err.Error()
				}
			}
			return m, nil
		}
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		m.lastErr = err.Error()
		return m, nil
	}
	if cfg.Mode == "" {
		cfg.Mode = ModeOff
	}
	m.cfg = cfg
	switch cfg.Mode {
	case ModeSelf:
		if err := m.ensureSelfSignedLocked(false); err != nil {
			m.lastErr = err.Error()
		}
	case ModeUpload:
		if err := m.loadPairLocked(); err != nil {
			m.lastErr = err.Error()
		}
	case ModeACME:
		if err := m.initACMELocked(); err != nil {
			m.lastErr = err.Error()
		}
	}
	return m, nil
}

// SetCLICert locks the manager to a certificate supplied via --tls-cert / --tls-key.
func (m *Manager) SetCLICert(certPath, keyPath string) error {
	c, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return err
	}
	var leaf *x509.Certificate
	if len(c.Certificate) > 0 {
		leaf, _ = x509.ParseCertificate(c.Certificate[0])
		c.Leaf = leaf
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cliLocked = true
	m.cliHTTP = false
	m.cert = &c
	m.leaf = leaf
	m.cfg.Mode = ModeUpload
	m.cfg.Redirect = true
	m.lastErr = ""
	return nil
}

// SetCLIHTTP locks the manager to plain HTTP, as asked by the --http
// flag: the mirror of SetCLICert. The saved choice is left alone, so
// removing the flag brings it back.
func (m *Manager) SetCLIHTTP() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cliLocked = true
	m.cliHTTP = true
	m.cert = nil
	m.leaf = nil
	m.acmeMgr = nil
	m.cfg.Mode = ModeOff
	m.cfg.Redirect = false
	m.lastErr = ""
}

// Status returns a snapshot of the SSL state.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.statusUnlocked()
}

// Apply validates and persists new SSL settings and hot-reloads the certificate.
// It is transactional: on any failure the previous in-memory state and the
// previous files on disk are restored, so a half-written key/cert/config set
// can never be left behind.
func (m *Manager) Apply(req ApplyRequest) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap := m.snapshotLocked()
	st, err := m.applyLocked(req)
	if err != nil {
		m.restoreLocked(snap)
		return Status{}, err
	}
	return st, nil
}

type snapshot struct {
	cfg      Config
	cert     *tls.Certificate
	leaf     *x509.Certificate
	acmeMgr  *autocert.Manager
	lastErr  string
	warnings []string
	files    map[string][]byte
}

func (m *Manager) snapshotLocked() snapshot {
	snap := snapshot{cfg: m.cfg, cert: m.cert, leaf: m.leaf, acmeMgr: m.acmeMgr,
		lastErr: m.lastErr, warnings: slices.Clone(m.warnings), files: map[string][]byte{}}
	snap.cfg.SANs = slices.Clone(m.cfg.SANs)
	snap.cfg.Domains = slices.Clone(m.cfg.Domains)
	for _, name := range []string{configFile, certFile, keyFile} {
		b, err := os.ReadFile(filepath.Join(m.dir, name))
		if err == nil {
			snap.files[name] = b
		} else {
			snap.files[name] = nil
		}
	}
	return snap
}

func (m *Manager) restoreLocked(snap snapshot) {
	m.cfg, m.cert, m.leaf, m.acmeMgr = snap.cfg, snap.cert, snap.leaf, snap.acmeMgr
	m.lastErr, m.warnings = snap.lastErr, snap.warnings
	for name, b := range snap.files {
		path := filepath.Join(m.dir, name)
		if b == nil {
			_ = os.Remove(path)
			continue
		}
		perm := os.FileMode(0o644)
		if name != certFile {
			perm = 0o600
		}
		_ = writeAtomic(path, b, perm)
	}
}

func (m *Manager) applyLocked(req ApplyRequest) (Status, error) {
	if m.cliLocked {
		if m.cliHTTP {
			return Status{}, errors.New("plain HTTP is locked by the command-line --http flag")
		}
		return Status{}, errors.New("TLS certificate is locked by command-line --tls-cert flags")
	}
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = ModeOff
	}
	switch mode {
	case ModeOff:
		m.cfg = Config{Mode: ModeOff}
		m.cert = nil
		m.leaf = nil
		m.acmeMgr = nil
		m.lastErr = ""
		if err := m.saveConfigLocked(); err != nil {
			return Status{}, err
		}
	case ModeSelf:
		sans := cleanList(req.SANs)
		for _, san := range sans {
			if !validSAN(san) {
				return Status{}, fmt.Errorf("invalid name or address %q: use a host name like monitor.lan or an IP address like 192.168.1.10", san)
			}
		}
		m.warnings = nil
		needRegen := !slices.Equal(sans, m.cfg.SANs) || m.cfg.Mode != ModeSelf || m.cert == nil
		m.cfg = Config{Mode: ModeSelf, Redirect: req.Redirect, SANs: sans}
		m.acmeMgr = nil
		if err := m.ensureSelfSignedLocked(needRegen); err != nil {
			return Status{}, err
		}
		m.lastErr = ""
		if err := m.saveConfigLocked(); err != nil {
			return Status{}, err
		}
	case ModeUpload:
		certPEM := strings.TrimSpace(req.CertPEM)
		keyPEM := strings.TrimSpace(req.KeyPEM)
		if certPEM == "" && keyPEM == "" && m.cfg.Mode == ModeUpload && m.cert != nil {
			// Toggling redirect on an already-uploaded certificate.
			m.cfg.Redirect = req.Redirect
			if err := m.saveConfigLocked(); err != nil {
				return Status{}, err
			}
			break
		}
		if certPEM == "" || keyPEM == "" {
			return Status{}, errors.New("both certificate PEM and private key PEM are required")
		}
		pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
		if err != nil {
			return Status{}, fmt.Errorf("invalid certificate or key pair: %w", err)
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return Status{}, fmt.Errorf("parse certificate: %w", err)
		}
		if time.Now().After(leaf.NotAfter) {
			return Status{}, fmt.Errorf("certificate expired on %s", leaf.NotAfter.Format(time.DateOnly))
		}
		if time.Now().Before(leaf.NotBefore) {
			return Status{}, fmt.Errorf("certificate is not valid before %s", leaf.NotBefore.Format(time.DateOnly))
		}
		if rsaKey, ok := leaf.PublicKey.(*rsa.PublicKey); ok && rsaKey.N.BitLen() < 2048 {
			return Status{}, fmt.Errorf("RSA key is only %d bits; use at least 2048 bits", rsaKey.N.BitLen())
		}
		m.warnings = nil
		if len(certNames(leaf)) == 0 {
			m.warnings = append(m.warnings, "certificate has no subject alternative names; browsers will reject it for every host name")
		}
		pair.Leaf = leaf
		if err := os.MkdirAll(m.dir, 0o700); err != nil {
			return Status{}, err
		}
		if err := writeAtomic(filepath.Join(m.dir, keyFile), []byte(keyPEM+"\n"), 0o600); err != nil {
			return Status{}, err
		}
		if err := writeAtomic(filepath.Join(m.dir, certFile), []byte(certPEM+"\n"), 0o644); err != nil {
			return Status{}, err
		}
		m.cfg = Config{Mode: ModeUpload, Redirect: req.Redirect}
		m.cert = &pair
		m.leaf = leaf
		m.acmeMgr = nil
		m.lastErr = ""
		if err := m.saveConfigLocked(); err != nil {
			return Status{}, err
		}
	case ModeACME:
		domains := cleanList(req.Domains)
		if len(domains) == 0 {
			return Status{}, errors.New("at least one domain name is required for automatic ACME certificates")
		}
		for _, d := range domains {
			if err := validACMEDomain(d); err != nil {
				return Status{}, err
			}
		}
		// The contact is optional with the certificate authority; none is
		// made up for the installation.
		email := strings.TrimSpace(req.Email)
		if email != "" && !emailRe.MatchString(email) {
			return Status{}, fmt.Errorf("invalid email address %q", email)
		}
		m.warnings = nil
		m.cfg = Config{Mode: ModeACME, Redirect: req.Redirect, Domains: domains, Email: email, StrictSNI: req.StrictSNI}
		m.cert = nil
		m.leaf = nil
		if err := m.initACMELocked(); err != nil {
			return Status{}, err
		}
		m.lastErr = ""
		if err := m.saveConfigLocked(); err != nil {
			return Status{}, err
		}
	default:
		return Status{}, fmt.Errorf("unknown SSL mode %q", mode)
	}
	return m.statusUnlocked(), nil
}

func (m *Manager) statusUnlocked() Status {
	st := Status{
		Mode:      m.cfg.Mode,
		Redirect:  m.cfg.Redirect,
		SANs:      slices.Clone(m.cfg.SANs),
		Domains:   slices.Clone(m.cfg.Domains),
		Email:     m.cfg.Email,
		StrictSNI: m.cfg.StrictSNI,
		CLILocked: m.cliLocked,
		CLIHTTP:   m.cliHTTP,
		Error:     m.lastErr,
		Warnings:  slices.Clone(m.warnings),
	}
	if m.cliLocked || m.cfg.Mode == ModeSelf || m.cfg.Mode == ModeUpload {
		st.Active = m.cert != nil
		st.SelfSigned = m.cfg.Mode == ModeSelf && !m.cliLocked
		if m.leaf != nil {
			st.Names = certNames(m.leaf)
			st.NotAfter = m.leaf.NotAfter
			st.Fingerprint = certFingerprint(m.leaf)
		}
	} else if m.cfg.Mode == ModeACME {
		st.Active = m.acmeMgr != nil
		st.Names = slices.Clone(m.cfg.Domains)
	}
	return st
}

// GetCertificate serves the active UI certificate to TLS handshakes.
// Returns (nil, nil) when UI HTTPS is disabled so the cluster PKI falls back to its own cert.
func (m *Manager) GetCertificate(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.RLock()
	cli := m.cliLocked
	mode := m.cfg.Mode
	cert := m.cert
	leaf := m.leaf
	acmeMgr := m.acmeMgr
	m.mu.RUnlock()

	if cli {
		return cert, nil
	}
	switch mode {
	case ModeOff:
		return nil, nil
	case ModeSelf:
		if cert == nil || leaf == nil || time.Until(leaf.NotAfter) < SelfRenew {
			m.mu.Lock()
			if err := m.ensureSelfSignedLocked(false); err != nil {
				m.lastErr = "self-signed renewal failed: " + err.Error()
			}
			cert = m.cert
			m.mu.Unlock()
		}
		return cert, nil
	case ModeUpload:
		return cert, nil
	case ModeACME:
		if err := m.checkSNI(h); err != nil {
			return nil, err
		}
		if !m.renewalOK() {
			// Unregistered: never ask autocert, which would issue or
			// renew. Serve the certificate already in the cache until
			// its own expiry; after that there is nothing honest to
			// serve, so say why instead of silently renewing.
			return m.cachedACMECert(h)
		}
		if acmeMgr != nil {
			return acmeMgr.GetCertificate(h)
		}
		return nil, nil
	default:
		return nil, nil
	}
}

// checkSNI enforces StrictSNI: only a configured domain (any case,
// optional trailing dot) may handshake. With StrictSNI off every
// handshake passes and the fallback certificate is served.
func (m *Manager) checkSNI(h *tls.ClientHelloInfo) error {
	m.mu.RLock()
	strict, domains := m.cfg.StrictSNI, slices.Clone(m.cfg.Domains)
	m.mu.RUnlock()
	if !strict {
		return nil
	}
	if h != nil && h.ServerName != "" {
		sni := strings.ToLower(strings.TrimSuffix(h.ServerName, "."))
		for _, d := range domains {
			if strings.EqualFold(d, sni) {
				return nil
			}
		}
	}
	return errors.New("strict SNI: server name is not a configured domain")
}

// cachedACMECert loads the certificate autocert already stored for
// the requested name (or the first configured domain) without any
// issuance or renewal. It serves only while the certificate is
// still valid.
func (m *Manager) cachedACMECert(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.RLock()
	domains := slices.Clone(m.cfg.Domains)
	dir := filepath.Join(m.dir, acmeDir)
	m.mu.RUnlock()
	names := domains
	if h != nil && h.ServerName != "" {
		// The SNI only selects among configured domains; the file
		// name always comes from configuration, never from the
		// client, so a crafted ServerName cannot escape acmeDir.
		sni := strings.ToLower(strings.TrimSuffix(h.ServerName, "."))
		for _, d := range domains {
			if strings.EqualFold(d, sni) {
				names = append([]string{d}, domains...)
				break
			}
		}
	}
	now := time.Now()
	for _, name := range names {
		for _, suffix := range []string{"", "+rsa"} {
			b, err := os.ReadFile(filepath.Join(dir, name+suffix))
			if err != nil {
				continue
			}
			// autocert cache files hold the private key PEM first,
			// then the certificate chain PEM blocks.
			priv, rest := pem.Decode(b)
			if priv == nil || !strings.Contains(priv.Type, "PRIVATE") {
				continue
			}
			var chain [][]byte
			for len(rest) > 0 {
				var blk *pem.Block
				blk, rest = pem.Decode(rest)
				if blk == nil {
					break
				}
				chain = append(chain, blk.Bytes)
			}
			if len(chain) == 0 {
				continue
			}
			leaf, err := x509.ParseCertificate(chain[0])
			if err != nil || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
				continue
			}
			key, err := parseCachedKey(priv.Bytes)
			if err != nil {
				continue
			}
			return &tls.Certificate{Certificate: chain, PrivateKey: key, Leaf: leaf}, nil
		}
	}
	return nil, errors.New("automatic ACME certificates need a registered installation and no unexpired certificate is cached; register again or switch to a self-signed or uploaded certificate")
}

func parseCachedKey(der []byte) (crypto.Signer, error) {
	if k, err := x509.ParseECPrivateKey(der); err == nil {
		return k, nil
	}
	if k, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	signer, ok := k.(crypto.Signer)
	if !ok {
		return nil, errors.New("cached ACME key cannot sign")
	}
	return signer, nil
}

// HTTPHandler handles ACME HTTP-01 challenges and, when HTTPS is active
// and redirecting is on, plain HTTP: browser pages get a 308 to the same
// address on HTTPS, while a session API call gets 426 https_required in
// JSON — an API client following a redirect would resend its password or
// cookie wherever the redirect points, and a script deserves an answer it
// can read. Bearer-token calls, the cluster protocol (/api/v1/agent/…),
// push endpoints and the public status API are not redirected or refused:
// automation and nodes keep working, and turning redirect on must not
// break them silently.
func (m *Manager) HTTPHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.RLock()
		mode := m.cfg.Mode
		redirect := m.cfg.Redirect
		active := (m.cliLocked && m.cert != nil) || (mode == ModeACME && m.acmeMgr != nil) || ((mode == ModeSelf || mode == ModeUpload) && m.cert != nil)
		acmeMgr := m.acmeMgr
		m.mu.RUnlock()

		if mode == ModeACME && acmeMgr != nil && m.renewalOK() && strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/") {
			acmeMgr.HTTPHandler(next).ServeHTTP(w, r)
			return
		}
		// X-Forwarded-Proto is trusted only from a --trusted-proxy
		// peer; from anyone else it is a claim any client can send.
		if active && redirect && r.TLS == nil && !m.viaTrustedHTTPS(r) && !plainHTTPExempt(r) {
			// The visitor's own address is kept (a LAN address or name the
			// certificate does not list still reaches this console), but
			// only a real host name or address: anything else in the Host
			// header is refused rather than echoed into a Location. No
			// redirect is cached, so a forged one cannot stick either.
			if !redirectHostOK(r.Host) {
				http.Error(w, "invalid Host header", http.StatusBadRequest)
				return
			}
			target := "https://" + r.Host + r.URL.RequestURI()
			w.Header().Set("Cache-Control", "no-store")
			if strings.HasPrefix(r.URL.Path, "/api/v1/") {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Header().Set("Location", target)
				w.WriteHeader(http.StatusUpgradeRequired)
				body, _ := json.Marshal(map[string]string{"code": "https_required", "message": "this console requires HTTPS: use " + target})
				_, _ = w.Write(append(body, '\n'))
				return
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
			return
		}
		if r.TLS != nil && active && redirect && (mode == ModeUpload || mode == ModeACME) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// redirectHostOK reports a Host header that is a host name or an IP
// address, with an optional port: what a browser sends for an address
// typed in its bar. Slashes, @, spaces, empty labels and the like are not.
func redirectHostOK(hostport string) bool {
	host := hostport
	switch {
	case strings.HasPrefix(hostport, "[") && strings.HasSuffix(hostport, "]"):
		host = hostport[1 : len(hostport)-1]
	case strings.Contains(hostport, ":"):
		h, port, err := net.SplitHostPort(hostport)
		if err != nil {
			return false
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return false
		}
		host = h
	}
	if host == "" || len(host) > 253 {
		return false
	}
	if strings.HasPrefix(hostport, "[") {
		a, err := netip.ParseAddr(host)
		return err == nil && a.Is6() && a.Zone() == ""
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return !strings.Contains(host, ":") // IPv6 only in brackets
	}
	for _, l := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, c := range l {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

// plainHTTPExempt reports the plain-HTTP calls the redirect and the 426
// never touch: bearer-token API calls, the cluster protocol, push
// endpoints, and the public status API. Signing in and the first-run
// setup take a password, never a token, so a bearer header does not
// exempt them (a session is only read with GET).
func plainHTTPExempt(r *http.Request) bool {
	p := r.URL.Path
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		signIn := (p == "/api/v1/session" || strings.HasPrefix(p, "/api/v1/session/")) && r.Method != http.MethodGet && r.Method != http.MethodHead
		setup := p == "/api/v1/setup" || strings.HasPrefix(p, "/api/v1/setup/")
		return !signIn && !setup
	}
	return p == "/healthz" ||
		strings.HasPrefix(p, "/api/v1/agent/") ||
		strings.HasPrefix(p, "/api/v1/status/") ||
		strings.HasPrefix(p, "/api/push/") ||
		strings.HasPrefix(p, "/push/")
}

// CertPEM returns the active certificate PEM (self, upload, or CLI-locked),
// encoded from the certificate actually being served.
func (m *Manager) CertPEM() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.leaf == nil {
		return nil, errors.New("no downloadable certificate in current mode")
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: m.leaf.Raw}), nil
}

func (m *Manager) saveConfigLocked() error {
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m.cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(m.dir, configFile), append(b, '\n'), 0o600)
}

func (m *Manager) loadPairLocked() error {
	pair, err := tls.LoadX509KeyPair(filepath.Join(m.dir, certFile), filepath.Join(m.dir, keyFile))
	if err != nil {
		return err
	}
	if len(pair.Certificate) > 0 {
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return err
		}
		pair.Leaf = leaf
		m.leaf = leaf
	}
	m.cert = &pair
	return nil
}

func (m *Manager) ensureSelfSignedLocked(force bool) error {
	if !force {
		if err := m.loadPairLocked(); err == nil && m.leaf != nil && time.Until(m.leaf.NotAfter) >= SelfRenew {
			return nil
		}
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return err
	}
	pk, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return err
	}
	now := time.Now()
	dnsNames := []string{"localhost"}
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if host, err := os.Hostname(); err == nil && host != "" && !slices.Contains(dnsNames, host) {
		dnsNames = append(dnsNames, host)
	}
	for _, s := range m.cfg.SANs {
		if ip := net.ParseIP(s); ip != nil {
			ips = append(ips, ip)
		} else if !slices.Contains(dnsNames, s) {
			dnsNames = append(dnsNames, s)
		}
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Unagikuma", Organization: []string{"Unagikuma self-signed"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(SelfLife),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &pk.PublicKey, pk)
	if err != nil {
		return err
	}
	kb, err := x509.MarshalECPrivateKey(pk)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
	if err := writeAtomic(filepath.Join(m.dir, keyFile), keyPEM, 0o600); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(m.dir, certFile), certPEM, 0o644); err != nil {
		return err
	}
	return m.loadPairLocked()
}

func (m *Manager) initACMELocked() error {
	cacheDir := filepath.Join(m.dir, acmeDir)
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return err
	}
	m.acmeMgr = &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      gatedCache{dir: cacheDir, ok: m.renewalOK},
		HostPolicy: autocert.HostWhitelist(m.cfg.Domains...),
		Email:      m.cfg.Email,
	}
	return nil
}

func cleanList(in []string) []string {
	var out []string
	for _, raw := range in {
		for _, part := range strings.Split(raw, ",") {
			s := strings.TrimSpace(part)
			if s != "" && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

func certNames(c *x509.Certificate) []string {
	var names []string
	for _, d := range c.DNSNames {
		if !slices.Contains(names, d) {
			names = append(names, d)
		}
	}
	for _, ip := range c.IPAddresses {
		s := ip.String()
		if !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	return names
}

func certFingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	var b strings.Builder
	b.WriteString("sha256:")
	b.WriteString(hex.EncodeToString(sum[:]))
	return b.String()
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

var (
	hostnameRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

func validSAN(s string) bool {
	if net.ParseIP(s) != nil {
		return true
	}
	return len(s) <= 253 && hostnameRe.MatchString(s)
}

// validACMEDomain rejects names Let's Encrypt can never issue for, with a
// recommendation instead of a cryptic ACME failure later.
func validACMEDomain(d string) error {
	if net.ParseIP(d) != nil {
		return fmt.Errorf("%q is an IP address; automatic certificates need a public domain name like monitor.example.com (use a self-signed or uploaded certificate for an IP)", d)
	}
	if !strings.Contains(d, ".") || strings.HasSuffix(d, ".local") || strings.HasSuffix(d, ".lan") || d == "localhost" {
		return fmt.Errorf("%q is not a public domain name; automatic certificates need one like monitor.example.com (use a self-signed certificate for local names)", d)
	}
	if len(d) > 253 || !hostnameRe.MatchString(d) {
		return fmt.Errorf("invalid domain name %q", d)
	}
	return nil
}

// VerifycryptoUnused keeps crypto import used if needed.
var _ crypto.PrivateKey
