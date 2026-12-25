package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/ratelimit"
	"github.com/githubflyideas/unagikuma/internal/store"
	"github.com/githubflyideas/unagikuma/internal/uicert"
)

// Options configure the server.
type Options struct {
	Log *slog.Logger
	// Web is the UI file system (index.html at its root); nil serves no UI.
	Web fs.FS
	// TrustedProxy reports peers whose X-Forwarded-For is honoured.
	TrustedProxy func(net.IP) bool
	// SecureCookies marks the session cookie Secure (behind TLS).
	SecureCookies bool
}

// Server is the HTTP layer.
// routeInfo is a registered API route (for the tests that walk them all).
type routeInfo struct{ pattern, scope string }

type Server struct {
	routeList []routeInfo
	// rawRoutes records the /api routes registered directly on the mux
	// (they authenticate themselves, or are public). routeList and
	// rawRoutes together are the whole API surface; openapi_test.go
	// checks the published spec against both.
	rawRoutes   []routeInfo
	app         *app.App
	opts        Options
	log         *slog.Logger
	hub         *Hub
	ssl         *uicert.Manager
	sslMu       sync.Mutex
	mux         *http.ServeMux
	now         func() time.Time
	api         *ratelimit.Keyed
	login       *ratelimit.Keyed
	loginFail   *ratelimit.Failures // failed sign-ins per source net
	twofa       ticketBox
	loginAcct   *ratelimit.Failures // failed sign-ins per account
	loginDevice *ratelimit.Failures // failed sign-ins per device cookie
	joins       *ratelimit.Keyed    // cluster requests not yet authenticated
	push        *ratelimit.Keyed    // per push token
	pushMiss    *ratelimit.Keyed    // made-up push tokens, per client network
	pushSeen    pushSeenSet
	// pushResolved, when set, runs in a push after its token resolved to
	// a monitor and before it takes the monitor's record; tests set it to
	// rotate the URL in that window.
	pushResolved func()
	pushRej      *pushRejects
	subs         *ratelimit.Keyed // public status page subscriptions, per IP

	setupMu    sync.Mutex
	setupToken string

	pageCache pageCache
	etags     etagCache
	uptimes   uptimeCache
	idem      idemCache

	// Live events are handed to a worker so the engine never waits for
	// the HTTP layer (enriching a state event reads back from the engine).
	pubq      chan pubEvent
	pubLost   atomic.Bool
	done      chan struct{}
	closeOnce sync.Once
	// engineProbe asks the engine a question; /healthz waits healthWait for
	// the answer. health holds the one question in flight, so a stuck
	// engine and a busy load balancer leave a single goroutine waiting.
	engineProbe func()
	healthWait  time.Duration
	health      struct {
		mu sync.Mutex
		ch chan struct{}
	}
}

type pubEvent struct {
	typ string
	v   any
}

// authInfo is the authenticated caller.
type authInfo struct {
	user    string
	userID  int64
	csrf    string // session only
	scopes  map[string]bool
	session bool
	token   string
	// sessionTag names this sign-in (or token) in the audit log.
	sessionTag string
	role       string
	areas      []string // $SCOPE sections a limited operator may change
	// group is set for an account limited to some monitor groups (not an
	// administrator): it sees and changes only the monitors in them.
	group  *groupScope
	groups []string
}

type ctxKey struct{}

func authOf(r *http.Request) *authInfo {
	a, _ := r.Context().Value(ctxKey{}).(*authInfo)
	return a
}

// sessionCookiePrefix is the stem of the session cookie. The installation
// number is appended so two instances on the same host (browsers do not
// isolate cookies by port) do not share a login.
const sessionCookiePrefix = "unagikuma_session"

func (s *Server) sessionCookie() string {
	if s.app == nil {
		return sessionCookiePrefix
	}
	id := s.app.License().InstallationID()
	if id == "" {
		return sessionCookiePrefix
	}
	return sessionCookiePrefix + "_" + id
}

// sessionCookieFor is the cookie name for this request's scheme. The
// plain-HTTP name differs: a Secure cookie set over HTTPS cannot be
// overwritten or cleared from plain HTTP, so sharing one name left the
// browser holding the old Secure cookie after HTTPS was turned off —
// sign-in succeeded but no session cookie was ever sent back, which
// looked exactly like a wrong password. HTTPS keeps the original name
// so existing signed-in browsers stay signed in.
func (s *Server) sessionCookieFor(r *http.Request) string {
	if s.opts.SecureCookies || s.viaHTTPS(r) {
		return s.sessionCookie()
	}
	return s.sessionCookie() + "_http"
}

// requestSessionCookie reads the session cookie for either scheme,
// preferring this request's own.
func (s *Server) requestSessionCookie(r *http.Request) (*http.Cookie, error) {
	if c, err := r.Cookie(s.sessionCookieFor(r)); err == nil && c.Value != "" {
		return c, nil
	}
	return r.Cookie(s.sessionCookie())
}

// New builds the server and starts publishing live events.
func New(a *app.App, o Options) *Server {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	boot := make([]byte, 4)
	_, _ = rand.Read(boot)
	s := &Server{app: a, opts: o, log: o.Log, mux: http.NewServeMux(), now: time.Now, healthWait: 5 * time.Second}
	s.engineProbe = func() { a.Engine().Overview() }
	s.hub = NewHub(hex.EncodeToString(boot), 1024, func() int { return a.EffectiveConfig().Tunables.Int("api.max-sse") })
	// Failed sign-ins per source net and per account, counted in front
	// of the password check (see allowLogin): the shape vyos-sflow uses.
	s.loginFail = ratelimit.NewFailures(loginMaxFails, loginFailWindow, loginLockFor, 0)
	s.loginAcct = ratelimit.NewFailures(loginMaxFails, loginFailWindow, loginLockFor, 0)
	s.loginDevice = ratelimit.NewFailures(loginMaxFails, loginFailWindow, loginLockFor, 0)
	// The other limits take their rates from the tunables in applyRates.
	s.api, s.login = ratelimit.NewKeyed(1, 1, 0), ratelimit.NewKeyed(1, 1, 0)
	s.joins, s.push, s.subs = ratelimit.NewKeyed(1, 1, 0), ratelimit.NewKeyed(1, 1, 0), ratelimit.NewKeyed(1, 1, 0)
	s.pushMiss = ratelimit.NewKeyed(1, 1, 0)
	s.applyRates()
	s.pushRej = &pushRejects{window: time.Minute, write: func(e store.AuditEntry) {
		s.log.Warn("push refused", "count", e.Detail["count"], "target", e.Target, "addr", e.Addr)
		if err := a.Store().Audit(e); err != nil {
			s.log.Error("audit", "err", err)
		}
	}}
	s.pubq, s.done = make(chan pubEvent, 4096), make(chan struct{})
	a.SetPublisher(func(typ string, v any) {
		select {
		case s.pubq <- pubEvent{typ, v}:
		default:
			s.pubLost.Store(true)
		}
	})
	go s.publishLoop()
	s.routes()
	s.prepareSetupToken()
	return s
}

// applyRates sets the request limits from the rate tunables ($SET
// api.rate and the like), at the start and after every configuration
// change, so a changed limit holds at once, as the tunables page shows.
func (s *Server) applyRates() {
	ts := s.app.EffectiveConfig().Tunables
	rate := func(key string) (float64, int) {
		r := ts.Rate(key)
		return r, max(1, int(r*10))
	}
	ar, ab := rate("api.rate")
	lr, _ := rate("api.login-rate")
	pr, pb := rate("api.push-rate")
	jr, _ := rate("cluster.join-rate")
	sr, _ := rate("statuspage.subscribe-rate")
	s.api.SetRate(ar, ab)
	s.login.SetRate(lr, 3)
	s.joins.SetRate(jr, 10)
	s.push.SetRate(pr, pb)
	s.pushMiss.SetRate(pr, pb)
	s.subs.SetRate(sr, 3)
}

// setupTokenFile holds the one-time setup token in the data directory
// until the first account is made. The token is not written to the log,
// which is often kept and shared; the log names the file.
const setupTokenFile = "setup-token"

// prepareSetupToken makes the setup token on a first run and writes it,
// readable by the owner only, to setupTokenFile; otherwise it removes a
// file a finished setup left.
func (s *Server) prepareSetupToken() {
	path := filepath.Join(s.app.DataDir(), setupTokenFile)
	if n, _ := s.app.Store().UserCount(); n > 0 {
		_ = os.Remove(path)
		return
	}
	s.setupToken = randomHex(16)
	_ = os.Remove(path) // a file left by another user is not reused
	if err := os.WriteFile(path, []byte(s.setupToken+"\n"), 0o600); err != nil {
		s.log.Warn("first run: the setup token file cannot be written; only this machine can finish setup", "file", path, "err", err)
		return
	}
	s.log.Info("first run: open the web UI to finish setup; from another machine it asks for the setup token in this file", "file", path)
}

// SetupTokenFile is where the setup token is ("" once set up).
func (s *Server) SetupTokenFile() string {
	if s.SetupToken() == "" {
		return ""
	}
	return filepath.Join(s.app.DataDir(), setupTokenFile)
}

// Close stops the live event worker and ends the open live streams.
func (s *Server) Close() { s.closeOnce.Do(func() { close(s.done); s.hub.Close(); s.pushRej.close() }) }

func (s *Server) publishLoop() {
	for {
		var ev pubEvent
		select {
		case <-s.done:
			return
		case ev = <-s.pubq:
		}
		if s.pubLost.Swap(false) {
			// Events were dropped: tell clients to refetch everything.
			s.hub.Publish("reset", map[string]any{})
			s.applyRates()
		}
		if ev.typ == "serial" {
			s.applyRates()
		}
		monitor := ""
		switch v := ev.v.(type) {
		case map[string]any:
			if n, ok := v["name"].(string); ok {
				monitor = n
			}
			if n, ok := v["monitor"].(string); ok {
				monitor = n
			}
		case engine.Event:
			monitor = v.Monitor
		}
		if ev.typ == "state" {
			if m, ok := ev.v.(map[string]any); ok {
				if name, _ := m["name"].(string); name != "" {
					if row, ok := s.row(name); ok {
						ev.v = row
					}
				}
			}
		}
		s.hub.PublishFor(ev.typ, monitor, ev.v)
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// SetupToken returns the one-time setup token ("" once set up).
func (s *Server) SetupToken() string {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.setupToken
}

// Handler returns the root handler with the common middleware.
func (s *Server) Handler() http.Handler {
	return bodyDeadline(s.securityHeaders(recoverer(s.log, s.domainOnly(s.methodGuard(s.mux)))))
}

// apiFunc is a handler returning a value to encode or an error.
type apiFunc func(w http.ResponseWriter, r *http.Request) (any, error)

// Failed sign-ins from one source net or one account: this many
// inside the window lock that key out for loginLockFor. The lock is
// checked before the password is, so a locked key costs no password
// check at all — checking one is the expensive part (argon2id). A
// success clears the count (see sessionLogin). A previously successful
// device cookie, and this machine itself, skip these locks and the
// per-source rate so a flood against the account cannot lock the real
// user out.
const (
	loginMaxFails   = 5
	loginFailWindow = time.Minute
	loginLockFor    = time.Minute
)

// allowLogin applies the sign-in limits in order: the failure lockout
// for the caller's source net and account first (the cheapest refusal
// and the one that protects the password checks), then the per-source
// request limit. There is no global "all logins" rejection path: a
// flood spread over many addresses is bounded by the hash queue, not
// by refusing legitimate sign-ins.
func (s *Server) allowLogin(r *http.Request, username string, trusted bool) error {
	if trusted {
		return nil
	}
	now := s.now()
	net := clientNet(s.ip(r))
	// The attempt is counted against the source net and the account before
	// the password is checked, so attempts arriving together cannot all
	// pass while the first failures are still being checked.
	if wait, locked := s.loginFail.Reserve(net, now); locked {
		return rateLimited(wait)
	}
	if username != "" {
		if wait, locked := s.loginAcct.Reserve(username, now); locked {
			s.loginFail.Release(net)
			return rateLimited(wait)
		}
	}
	if ok, wait := s.login.Allow(net, now); !ok {
		s.releaseLogin(r, username)
		return rateLimited(wait)
	}
	return nil
}

// releaseLogin gives back the attempt allowLogin counted when the password
// was not checked after all.
func (s *Server) releaseLogin(r *http.Request, username string) {
	s.loginFail.Release(clientNet(s.ip(r)))
	if username != "" {
		s.loginAcct.Release(username)
	}
}

// scopeError refuses a request the caller's access does not cover, in
// the caller's terms: a signed-in account has a role, a token has scopes.
func scopeError(ai *authInfo, scope string) error {
	if ai.session {
		return Errorf(http.StatusForbidden, CodeForbidden, "your role (%s) does not allow this", ai.role)
	}
	return Errorf(http.StatusForbidden, CodeForbidden, "this token lacks the %q scope", scope)
}

// handle registers an API endpoint with authentication and scope checks.
// scope "" means public; "read" also accepts any authenticated caller.
func (s *Server) handle(pattern, scope string, f apiFunc) {
	s.routeList = append(s.routeList, routeInfo{pattern, scope})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if scope != "" {
			ai, err := s.authenticate(r)
			if err != nil {
				writeErrorFor(w, r, err)
				return
			}
			if !ai.scopes[scope] && !ai.scopes["admin"] {
				writeErrorFor(w, r, scopeError(ai, scope))
				return
			}
			if ai.group != nil && !groupRoutes[pattern] {
				writeErrorFor(w, r, errGroupOnly)
				return
			}
			if ai.session && r.Method != http.MethodGet && r.Method != http.MethodHead {
				if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Unagikuma-CSRF")), []byte(ai.csrf)) != 1 {
					writeErrorFor(w, r, Errorf(http.StatusForbidden, CodeCSRF, "missing or wrong CSRF token"))
					return
				}
			}
			key := "u:" + ai.user
			if ai.token != "" {
				key = "t:" + ai.token
			}
			if ok, wait := s.api.Allow(key, s.now()); !ok {
				writeErrorFor(w, r, rateLimited(wait))
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, ai))
		}
		if (scope == "write" || scope == "admin") && r.Method != "GET" && r.Method != "HEAD" && !s.app.ConfigAuthority() && sharedConfigRoute(r.URL.Path) && !s.ownRecord(pattern, r) {
			writeErrorFor(w, r, Errorf(http.StatusConflict, CodeConflict, "configuration is read-only on this site"))
			return
		}
		audit := r.Method != http.MethodGet && r.Method != http.MethodHead && scope != "read" && !noAudit[pattern]
		var rec *auditRec
		if audit {
			r, rec = withAudit(r)
		}
		respond := func(v any, err error) {
			if err == errHandled {
				return
			}
			if err != nil {
				writeErrorFor(w, r, err)
				return
			}
			if audit {
				s.writeAudit(pattern, r, authOf(r), rec, v)
			}
			// An account, a sign-in or a token changed: streams opened by
			// it end now, not at the next heartbeat.
			if r.Method != http.MethodGet && r.Method != http.MethodHead && authChanging(r.URL.Path) {
				s.hub.Recheck()
			}
			if r.Method == http.MethodDelete {
				deleted(w, v)
				return
			}
			if v == nil {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			writeJSON(w, http.StatusOK, listEnvelope(v))
		}
		if ai := authOf(r); ai != nil {
			caller := "u:" + ai.user
			if ai.token != "" {
				caller = "t:" + ai.token
			}
			if s.idempotent(w, r, caller, func(r *http.Request) (any, error) { return f(w, r) }, respond) {
				return
			}
		}
		respond(f(w, r))
	})
	s.mux.Handle(pattern, h)
}

// handleRaw registers an API endpoint that does not go through handle:
// it authenticates itself (or is public, scope ""). The registration is
// recorded in rawRoutes so the route table stays enumerable for the
// OpenAPI drift test.
func (s *Server) handleRaw(pattern, scope string, h http.Handler) {
	s.rawRoutes = append(s.rawRoutes, routeInfo{pattern, scope})
	s.mux.Handle(pattern, h)
}

var errUnauthorized = Errorf(http.StatusUnauthorized, CodeUnauthorized, "login required")

// authenticate resolves a session cookie or a bearer token.
func (s *Server) authenticate(r *http.Request) (*authInfo, error) {
	st := s.app.Store()
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		plain := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		tok, err := st.TokenByPlain(plain)
		if err != nil {
			return nil, errUnauthorized
		}
		ai := &authInfo{user: "token:" + tok.Name, userID: tok.UserID, scopes: map[string]bool{}, token: tok.Prefix, sessionTag: tok.Prefix}
		for _, sc := range tok.Scopes {
			ai.scopes[sc] = true
		}
		// write implies ack implies read.
		if ai.scopes["write"] {
			ai.scopes["ack"] = true
		}
		if ai.scopes["ack"] || ai.scopes["write"] {
			ai.scopes["read"] = true
		}
		if len(tok.Groups) > 0 {
			// Limited to groups, like an account: it sees only their
			// monitors, and changes them only with the write scope. It
			// never reaches what is not listed for such callers.
			role := store.RoleViewer
			if ai.scopes["write"] {
				role = store.RoleOperator
			}
			ai.groups, ai.role = tok.Groups, role
			ai.group = groupScopeFor(s.app.EffectiveConfig(), role, tok.Groups)
			delete(ai.scopes, "admin")
		}
		return ai, nil
	}
	c, err := s.requestSessionCookie(r)
	if err != nil {
		if n, _ := st.UserCount(); n == 0 {
			return nil, Errorf(http.StatusUnauthorized, CodeSetupRequired, "setup required")
		}
		return nil, errUnauthorized
	}
	se, err := st.SessionByIDIdle(c.Value, s.sessionIdle())
	if err != nil {
		// A cookie left by an earlier installation on the same address
		// must not hide that this one still needs its first account.
		if n, _ := st.UserCount(); n == 0 {
			return nil, Errorf(http.StatusUnauthorized, CodeSetupRequired, "setup required")
		}
		return nil, errUnauthorized
	}
	ai := &authInfo{user: se.User.Username, userID: se.User.ID, csrf: se.CSRF, session: true, sessionTag: sessionTag(c.Value),
		scopes: roleScopes(se.User.Role), role: se.User.Role, areas: se.User.Areas, groups: se.User.Groups}
	if gs := groupScopeFor(s.app.EffectiveConfig(), se.User.Role, se.User.Groups); gs != nil {
		ai.group, ai.scopes = gs, gs.scopes()
	}
	return ai, nil
}

func (s *Server) ip(r *http.Request) string { return clientIP(r, s.opts.TrustedProxy) }

// isLoopback reports whether the request comes from this machine itself.
// A request relayed by a reverse proxy on this machine also arrives from
// loopback, so any forwarding header disqualifies it.
func isLoopback(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Host", "X-Forwarded-Proto"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// loopbackClient reports whether the effective client is this machine
// itself: a direct loopback request, or one relayed by a trusted
// proxy on this machine whose forwarded client (the right-most
// X-Forwarded-For entry, the one the proxy appended) is loopback.
// A proxied flood from the network never qualifies: its forwarded
// client is the remote address, whatever it claims further left.
func (s *Server) loopbackClient(r *http.Request) bool {
	if isLoopback(r) {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	peer := net.ParseIP(host)
	if peer == nil || !peer.IsLoopback() || s.opts.TrustedProxy == nil || !s.opts.TrustedProxy(peer) {
		return false
	}
	xff := r.Header.Get("X-Forwarded-For")
	if xff == "" {
		return false
	}
	parts := strings.Split(xff, ",")
	client := net.ParseIP(strings.TrimSpace(parts[len(parts)-1]))
	return client != nil && client.IsLoopback()
}

// loginTier is the hash lane a sign-in attempt hashes in: this
// machine itself first, then a device that has already signed in,
// then everyone else.
func (s *Server) loginTier(r *http.Request, trustedDevice bool) store.HashTier {
	switch {
	case s.loopbackClient(r):
		return store.TierLoopback
	case trustedDevice:
		return store.TierTrusted
	default:
		return store.TierGeneral
	}
}

func qInt(r *http.Request, k string, def int) int {
	if v := r.URL.Query().Get(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func qInt64(r *http.Request, k string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(k), 10, 64)
	return n
}

func (s *Server) maxBody() int64 { return int64(s.app.EffectiveConfig().Tunables.Int("api.max-body")) }

func notFound(what string) error {
	return Errorf(http.StatusNotFound, CodeNotFound, "%s not found", i18n.Noun(what))
}

// ownRecord reports a change to a monitor of this site's own configuration,
// which is edited where it runs, also on a member of a cluster.
func (s *Server) ownRecord(pattern string, r *http.Request) bool {
	switch pattern {
	case "PUT /api/v1/monitors/{name}", "DELETE /api/v1/monitors/{name}", "POST /api/v1/monitors/{name}/push/rotate":
		return s.isSiteLocal(s.monitorParam(r))
	}
	return false
}

func sharedConfigRoute(path string) bool {
	// Pause and resume are site-local: allowed on every node, including a
	// read-only replica, and must not require the master's configuration.
	if strings.HasSuffix(path, "/pause") || strings.HasSuffix(path, "/bulk_pause") {
		return false
	}
	if strings.HasSuffix(path, "/test") || strings.HasSuffix(path, "/predict") || strings.HasSuffix(path, "/push-token") {
		return false
	}
	for _, p := range []string{"/api/v1/config", "/api/v1/monitors", "/api/v1/channels", "/api/v1/policies", "/api/v1/teams", "/api/v1/people", "/api/v1/tunables", "/api/v1/maintenance", "/api/v1/nodes", "/api/v1/status_pages", "/api/v1/import"} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// SetSSL attaches the UI SSL/HTTPS certificate manager.
func (s *Server) SetSSL(m *uicert.Manager) { s.ssl = m }
