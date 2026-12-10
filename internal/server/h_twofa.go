package server

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/githubflyideas/unagikuma/internal/store"
	"github.com/githubflyideas/unagikuma/internal/totp"
)

// A right password for an account with a second factor earns a ticket, not a
// session: the ticket is held in memory only, is good for a few minutes, and
// is spent by the right code. The count of wrong codes is the store's, per
// account, so a stolen password gets five tries per lock, not five per ticket.
const (
	twoFATicketTTL = 5 * time.Minute
	twoFATicketMax = 1024 // tickets held at once; the oldest give way
	twoFAIssuer    = "Unagikuma"
)

type twoFATicket struct {
	uid  int64
	user string
	exp  time.Time
}

type ticketBox struct {
	mu sync.Mutex
	m  map[string]twoFATicket
}

func (b *ticketBox) issue(now time.Time, uid int64, user string) string {
	raw := make([]byte, 24)
	_, _ = rand.Read(raw)
	id := base64.RawURLEncoding.EncodeToString(raw)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string]twoFATicket{}
	}
	for k, t := range b.m {
		if !t.exp.After(now) {
			delete(b.m, k)
		}
	}
	for len(b.m) >= twoFATicketMax {
		var oldest string
		var at time.Time
		for k, t := range b.m {
			if oldest == "" || t.exp.Before(at) {
				oldest, at = k, t.exp
			}
		}
		delete(b.m, oldest)
	}
	b.m[id] = twoFATicket{uid: uid, user: user, exp: now.Add(twoFATicketTTL)}
	return id
}

func (b *ticketBox) peek(now time.Time, id string) (twoFATicket, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, ok := b.m[id]
	if ok && !t.exp.After(now) {
		delete(b.m, id)
		return twoFATicket{}, false
	}
	return t, ok
}

func (b *ticketBox) drop(id string) {
	b.mu.Lock()
	delete(b.m, id)
	b.mu.Unlock()
}

// finishLogin starts the session and records the sign-in.
func (s *Server) finishLogin(w http.ResponseWriter, r *http.Request, uid int64, user string) (any, error) {
	res, tag, err := s.startSession(w, r, uid, user)
	if err != nil {
		return nil, err
	}
	_ = s.app.Store().Audit(store.AuditEntry{Actor: user, Action: "session.login", Addr: s.ip(r),
		Detail: withClient(nil, s.client(r, &authInfo{sessionTag: tag}))})
	return res, nil
}

// session2FA is the second step of signing in.
func (s *Server) session2FA(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if err := jsonBodyOnly(r); err != nil {
		return nil, err
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if len(req.Code) > 64 {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "code too long")
	}
	t, ok := s.twofa.peek(s.now(), req.Ticket)
	if !ok {
		return nil, Errorf(http.StatusUnauthorized, CodeUnauthorized, "the sign-in expired: enter your password again")
	}
	if u, ok := s.userByID(t.uid); !ok || u.Disabled {
		s.twofa.drop(req.Ticket)
		return nil, Errorf(http.StatusUnauthorized, CodeUnauthorized, "the sign-in expired: enter your password again")
	}
	if err := s.allowLogin(r, t.user, false); err != nil {
		return nil, err
	}
	err := s.app.SecretStore().TwoFACheck(t.uid, req.Code)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrTwoFALocked):
		s.releaseLogin(r, t.user)
		_ = s.app.Store().Audit(store.AuditEntry{Actor: t.user, Action: "session.2fa_locked", Addr: s.ip(r), Detail: withClient(nil, s.client(r, nil))})
		return nil, rateLimited(store.TwoFALockFor)
	case errors.Is(err, store.ErrTwoFANone):
		s.releaseLogin(r, t.user)
		s.twofa.drop(req.Ticket)
		return nil, Errorf(http.StatusUnauthorized, CodeUnauthorized, "the sign-in expired: enter your password again")
	case errors.Is(err, store.ErrTwoFABad):
		_ = s.app.Store().Audit(store.AuditEntry{Actor: t.user, Action: "session.2fa_failed", Addr: s.ip(r), Detail: withClient(nil, s.client(r, nil))})
		return nil, Errorf(http.StatusUnauthorized, CodeUnauthorized, "wrong code")
	default:
		s.releaseLogin(r, t.user)
		s.log.Error("two-factor check", "user", t.user, "err", err)
		return nil, Errorf(http.StatusInternalServerError, CodeInternal, "two-factor check failed: see the server log")
	}
	s.twofa.drop(req.Ticket)
	s.loginFail.OK(clientNet(s.ip(r)))
	s.loginAcct.OK(t.user)
	return s.finishLogin(w, r, t.uid, t.user)
}

// ownPassword is the check that guards changing one's own second factor.
func (s *Server) ownPassword(r *http.Request, password string) (*authInfo, error) {
	ai := authOf(r)
	if !ai.session {
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "sign in to manage two-factor sign-in: an API token has none")
	}
	if err := s.allowLogin(r, ai.user, false); err != nil {
		return nil, err
	}
	if _, err := s.app.Store().Authenticate(ai.user, password); err != nil {
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "the password is wrong")
	}
	s.loginFail.OK(clientNet(s.ip(r)))
	s.loginAcct.OK(ai.user)
	return ai, nil
}

func (s *Server) twofaStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	ai := authOf(r)
	st := s.app.Store()
	return map[string]any{"enabled": st.TwoFAEnabled(ai.userID), "recovery_left": st.TwoFARecoveryLeft(ai.userID)}, nil
}

func (s *Server) twofaSetup(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	ai, err := s.ownPassword(r, req.Password)
	if err != nil {
		return nil, err
	}
	secret, err := s.app.SecretStore().TwoFAStart(ai.userID)
	if errors.Is(err, store.ErrTwoFAEnabled) {
		return nil, Errorf(http.StatusConflict, CodeConflict, "two-factor sign-in is already on")
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"secret": secret, "uri": totp.URI(twoFAIssuer, ai.user, secret)}, nil
}

func (s *Server) twofaEnable(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	ai := authOf(r)
	if !ai.session {
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "sign in to manage two-factor sign-in: an API token has none")
	}
	// No sign-in budget is spent here: the caller holds a session and the
	// password was just checked by setup; a wrong code only fails.
	codes, err := s.app.SecretStore().TwoFAEnable(ai.userID, req.Code)
	switch {
	case errors.Is(err, store.ErrTwoFABad):
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "wrong code: check the clock on your phone")
	case errors.Is(err, store.ErrTwoFAEnabled):
		return nil, Errorf(http.StatusConflict, CodeConflict, "two-factor sign-in is already on")
	case errors.Is(err, store.ErrTwoFANone):
		return nil, Errorf(http.StatusConflict, CodeConflict, "start the setup first")
	case err != nil:
		return nil, err
	}
	return map[string]any{"recovery_codes": codes}, nil
}

func (s *Server) twofaDisable(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	ai, err := s.ownPassword(r, req.Password)
	if err != nil {
		return nil, err
	}
	switch err := s.app.SecretStore().TwoFACheck(ai.userID, req.Code); {
	case errors.Is(err, store.ErrTwoFALocked):
		return nil, rateLimited(store.TwoFALockFor)
	case errors.Is(err, store.ErrTwoFABad):
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "wrong code")
	case errors.Is(err, store.ErrTwoFANone):
		return nil, Errorf(http.StatusConflict, CodeConflict, "two-factor sign-in is not on")
	case err != nil:
		return nil, err
	}
	if err := s.app.Store().TwoFADisable(ai.userID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// userTwofaReset lets an administrator take the second factor off an account
// whose phone is lost; the person signs in with the password and sets it up again.
func (s *Server) userTwofaReset(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, notFound("user")
	}
	u, ok := s.userByID(id)
	if !ok {
		return nil, notFound("user")
	}
	if err := s.app.Store().TwoFADisable(id); err != nil {
		return nil, err
	}
	auditOf(r).target = u.Username
	return map[string]any{"ok": true}, nil
}
