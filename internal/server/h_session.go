package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/store"
)

const sessionTTL = 30 * 24 * time.Hour

// sessionIdle is how long a sign-in may go unused before it ends.
func (s *Server) sessionIdle() time.Duration {
	return s.app.EffectiveConfig().Tunables.Duration("api.session-idle")
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	n, err := s.app.Store().UserCount()
	if err != nil {
		return nil, err
	}
	// https_available lets the sign-in page, reached over plain HTTP,
	// point at the same console on HTTPS instead of taking a password
	// in the clear without saying so.
	return map[string]any{"needed": n == 0, "local": isLoopback(r),
		"https_available": s.ssl != nil && s.ssl.Status().Active}, nil
}

type setupReq struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	Password string `json:"password"`
	Lang     string `json:"lang"`
	Timezone string `json:"timezone"`
}

// setup creates the first account. It needs the one-time token printed in
// the log unless the request comes from this machine.
func (s *Server) setup(w http.ResponseWriter, r *http.Request) (any, error) {
	var req setupReq
	if err := jsonBodyOnly(r); err != nil {
		return nil, err
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if err := s.allowLogin(r, req.Username, false); err != nil {
		return nil, err
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if n, _ := s.app.Store().UserCount(); n > 0 || s.setupToken == "" {
		return nil, Errorf(http.StatusConflict, CodeConflict, "setup is already done")
	}
	if !isLoopback(r) && subtle.ConstantTimeCompare([]byte(req.Token), []byte(s.setupToken)) != 1 {
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "wrong setup token (it is in the file setup-token in the data directory)")
	}
	if req.Username == "" {
		req.Username = "admin"
	}
	id, err := s.app.Store().CreateUser(req.Username, req.Password)
	if err != nil {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
	}
	s.setupToken = ""
	_ = os.Remove(filepath.Join(s.app.DataDir(), setupTokenFile))
	if req.Lang != "" {
		_ = s.app.SetSetting("message_lang", i18n.Normalize(req.Lang))
		prefs, _ := json.Marshal(map[string]any{"lang": i18n.Normalize(req.Lang), "timezone": req.Timezone})
		_ = s.app.Store().SetPrefs(id, string(prefs))
	}
	auditOf(r).actor = req.Username
	// The first account exists: the attempt allowLogin counted was not a failure.
	s.loginFail.OK(clientNet(s.ip(r)))
	s.loginAcct.OK(req.Username)
	res, tag, err := s.startSession(w, r, id, req.Username)
	auditOf(r).session = tag
	return res, err
}

// startSession signs userID in; tag names the new session in the audit log.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64, name string) (res any, tag string, err error) {
	sid, csrf, err := s.app.Store().CreateSession(userID, sessionTTL)
	if err != nil {
		return nil, "", err
	}
	s.setSessionCookie(w, r, sid, int(sessionTTL.Seconds()))
	s.setDeviceCookie(w, r, name)
	return map[string]any{"user": name, "csrf": csrf}, sessionTag(sid), nil
}

func (s *Server) sessionGet(w http.ResponseWriter, r *http.Request) (any, error) {
	ai := authOf(r)
	role := ai.role
	if role == "" {
		role = "token"
	}
	areas := ai.areas
	if areas == nil {
		areas = []string{}
	}
	out := map[string]any{"user": ai.user, "csrf": ai.csrf, "role": role, "areas": areas, "scopes": ai.scopes,
		// Shown under the logo.
		"version": s.app.Version(), "registered": s.app.License().State().Registered,
		// One machine: no site to choose in the history.
		"cluster": s.app.ReplicaStatus().Replica || len(s.app.EffectiveConfig().Nodes) > 0}
	// On a node of a cluster the shared configuration is changed on the
	// master: the UI says so and points there instead of failing on save.
	if s.app.IsMember() {
		out["member"] = true
		if m := s.app.Agent().Member; m != nil {
			out["master_url"] = m.Server
		}
		if c := s.app.EffectiveConfig(); c != nil {
			out["master_name"] = c.MName
		}
	}
	// An account limited to groups: the UI shows only their monitors.
	if ai.group != nil {
		out["groups"] = ai.groups
	}
	return out, nil
}

func (s *Server) sessionLogin(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := jsonBodyOnly(r); err != nil {
		return nil, err
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	_, trusted := s.deviceTrusted(r, req.Username)
	// This machine itself signs in ahead of the network: like a known
	// device it skips the locks a flood trips, and it hashes in the
	// loopback lane, so the owner with shell access always gets in.
	tier := s.loginTier(r, trusted)
	known := tier != store.TierGeneral
	if err := s.allowLogin(r, req.Username, known); err != nil {
		return nil, err
	}
	u, err := s.app.Store().AuthenticateTier(req.Username, req.Password, tier)
	if err != nil {
		// A refused sign-in was already counted by allowLogin; an attempt
		// whose password was not checked (busy, a store error) is given back.
		if !errors.Is(err, store.ErrNotFound) && !known {
			s.releaseLogin(r, req.Username)
		}
		if errors.Is(err, store.ErrBusy) {
			return nil, rateLimited(store.HashWait())
		}
		if errors.Is(err, store.ErrNotFound) {
			if id, user, ok := s.parseDeviceCookie(r); ok && user == req.Username {
				s.loginDevice.Fail(id, s.now())
			}
		}
		s.log.Warn("failed login", "user", req.Username, "ip", s.ip(r))
		_ = s.app.Store().Audit(store.AuditEntry{Actor: req.Username, Action: "session.login_failed", Addr: s.ip(r), Detail: withClient(nil, s.client(r, nil))})
		return nil, Errorf(http.StatusUnauthorized, CodeUnauthorized, "wrong username or password")
	}
	s.loginFail.OK(clientNet(s.ip(r)))
	s.loginAcct.OK(req.Username)
	if id, _, ok := s.parseDeviceCookie(r); ok {
		s.loginDevice.OK(id)
	}
	// The password was right; an account with a second factor gets a ticket
	// for the second step, not a session.
	if s.app.Store().TwoFAEnabled(u.ID) {
		return map[string]any{"needs_2fa": true, "ticket": s.twofa.issue(s.now(), u.ID, u.Username), "expires_in": int(twoFATicketTTL.Seconds())}, nil
	}
	return s.finishLogin(w, r, u.ID, u.Username)
}

func (s *Server) sessionLogout(w http.ResponseWriter, r *http.Request) (any, error) {
	if c, err := r.Cookie(s.sessionCookie()); err == nil {
		_ = s.app.Store().DeleteSession(c.Value)
	}
	if ai := authOf(r); ai != nil {
		_ = s.app.Store().Audit(store.AuditEntry{Actor: ai.user, Action: "session.logout", Addr: s.ip(r), Detail: withClient(nil, s.client(r, ai))})
	}
	s.setSessionCookie(w, r, "", -1)
	return nil, nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	ai := authOf(r)
	// Everyone changes their own password, whatever their role; an API
	// token is not a person and has none.
	if !ai.session {
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "sign in to change your password: an API token has none")
	}
	// Guessing the current password is limited like signing in.
	if err := s.allowLogin(r, ai.user, false); err != nil {
		return nil, err
	}
	if _, err := s.app.Store().Authenticate(ai.user, req.Old); err != nil {
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "the current password is wrong")
	}
	s.loginFail.OK(clientNet(s.ip(r)))
	s.loginAcct.OK(ai.user)
	if err := s.app.Store().SetPassword(ai.userID, req.New); err != nil {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
	}
	res, _, err := s.startSession(w, r, ai.userID, ai.user)
	return res, err
}

func (s *Server) prefsGet(w http.ResponseWriter, r *http.Request) (any, error) {
	ai := authOf(r)
	se, err := s.sessionUser(r)
	if err != nil || se == "" {
		return map[string]any{"user": ai.user}, nil
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(se), &m)
	if v, _ := m["skin"].(string); !s.themeAllowed(v) {
		delete(m, "skin")
	}
	return m, nil
}

func (s *Server) sessionUser(r *http.Request) (string, error) {
	c, err := r.Cookie(s.sessionCookie())
	if err != nil {
		return "", err
	}
	se, err := s.app.Store().SessionByIDIdle(c.Value, s.sessionIdle())
	if err != nil {
		return "", err
	}
	return se.User.Prefs, nil
}

// prefKey is what an account's own preferences may hold: its console
// style, language, time zone and colour theme (key "skin"), each a short word.
var prefKey = regexp.MustCompile(`^[A-Za-z0-9_+./-]{0,64}$`)

func (s *Server) prefsPut(w http.ResponseWriter, r *http.Request) (any, error) {
	var req map[string]any
	if err := decodeJSON(r, 4<<10, &req); err != nil {
		return nil, err
	}
	m := map[string]any{}
	for k, v := range req {
		str, ok := v.(string)
		switch {
		case k != "style" && k != "lang" && k != "timezone" && k != "skin":
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "unknown preference %q (style, lang, timezone and skin are kept)", k)
		case !ok || !prefKey.MatchString(str):
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "preference %s must be a short name (letters, digits and _ + . / -)", k)
		}
		if str != "" {
			m[k] = str
		}
	}
	if v, ok := m["lang"].(string); ok {
		m["lang"] = i18n.Normalize(v)
	}
	// A colour theme of the sixteen is kept for the account only where the
	// installation is registered; the default green and its modes are free.
	if v, _ := m["skin"].(string); themeLocked(v) && !s.app.License().State().Registered {
		return nil, registrationError(s)
	}
	// A registered style is looked at in the console for the session; keeping
	// it for the account needs a registered installation.
	if v, _ := m["style"].(string); v != "" && s.styleRegistered(v) && !s.styleAllowed(v) {
		return nil, registrationError(s)
	}
	b, _ := json.Marshal(m)
	if err := s.app.Store().SetPrefs(authOf(r).userID, string(b)); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *Server) languages(w http.ResponseWriter, r *http.Request) (any, error) {
	return i18n.Langs(), nil
}

func (s *Server) catalog(w http.ResponseWriter, r *http.Request) {
	lang := r.PathValue("lang")
	if len(lang) > 5 && lang[len(lang)-5:] == ".json" {
		lang = lang[:len(lang)-5]
	}
	b, ok := i18n.Catalog(lang)
	if !ok {
		writeError(w, notFound("language"))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	path := s.urlPrefix(r) + "/"
	http.SetCookie(w, &http.Cookie{Name: s.sessionCookie(), Value: value, Path: path, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: s.opts.SecureCookies || s.viaHTTPS(r), MaxAge: maxAge})
}

// viaHTTPS reports whether the browser used HTTPS: the connection is TLS,
// or a proxy this installation trusts says so in X-Forwarded-Proto. From
// anyone else the header is only a claim.
func (s *Server) viaHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !s.fromTrustedProxy(r) {
		return false
	}
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// fromTrustedProxy reports whether the peer of the request is a proxy
// whose forwarding headers are honoured.
func (s *Server) fromTrustedProxy(r *http.Request) bool {
	if s.opts.TrustedProxy == nil {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && s.opts.TrustedProxy(ip)
}
