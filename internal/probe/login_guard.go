package probe

import (
	"crypto/sha256"
	"strings"
	"sync"
	"time"
)

// A monitor whose password no longer fits signs in again every round, with
// every retry, on every machine of a cluster. Databases and mail servers
// count that: Oracle locks an account after ten wrong passwords, SQL Server
// by the policy of the domain, and SSH and mail servers bar the address. The
// monitor would then lock out the application that uses the same account.
// So a login that was refused is not repeated for a while; the check fails
// with the refusal it got. The first wait is probe.login-retry and each
// further refusal doubles it, up to a day.

// loginLocks are the protocols whose services lock accounts or bar the
// address after refused logins. A broker or a key-value store does not, and
// one that refuses everybody while its user directory restarts must be seen
// to recover in the next round.
var loginLocks = map[string]bool{"oracle": true, "mssql": true, "mysql": true, "postgres": true, "smtp": true, "sftp": true}

const (
	maxLoginWait  = 24 * time.Hour
	maxHeldLogins = 4096 // refusals remembered; the oldest go first
)

type loginKey [sha256.Size]byte

type heldLogin struct {
	detail string
	until  time.Time
	wait   time.Duration
	seen   time.Time
	byHand int // sign-ins somebody asked for since the last one of the monitor's own: 1 allowed, 2 done
}

// loginGuard remembers refused logins. Credentials are kept as a hash only.
type loginGuard struct {
	now func() time.Time

	mu    sync.Mutex
	first time.Duration // 0 = off
	held  map[loginKey]heldLogin
}

var logins = &loginGuard{now: time.Now, first: time.Hour}

// SetLoginRetry sets how long a refused login is not repeated (0 = off).
func SetLoginRetry(d time.Duration) {
	logins.mu.Lock()
	logins.first = d
	if d <= 0 {
		logins.held = nil
	}
	logins.mu.Unlock()
}

// LoginByHand lets the next check sign in although the login was refused
// before: somebody asked for the check, perhaps after correcting the account
// on the server. It does so once between two sign-ins of the monitor's own,
// and a refusal counts like any other: whoever presses the button again and
// again must not lock the account either.
func LoginByHand(s Spec) {
	k, ok := loginOf(s)
	if !ok {
		return
	}
	logins.mu.Lock()
	defer logins.mu.Unlock()
	if h, held := logins.held[k]; held && h.byHand == 0 {
		h.byHand = 1
		logins.held[k] = h
	}
}

// loginOf identifies what a check signs in with; false for a check that
// does not, or whose service does not mind.
func loginOf(s Spec) (loginKey, bool) {
	o := opts(s.Opts)
	proto := strings.ToLower(o.str("proto", ""))
	if !strings.EqualFold(s.Type, "TCP") || !loginLocks[proto] || !o.has("password") && !o.has("key") {
		return loginKey{}, false
	}
	return sha256.Sum256([]byte(strings.Join([]string{proto, strings.ToLower(s.Target), o.str("user", ""), o.str("password", ""), o.str("key", "")}, "\x00"))), true
}

// refusal is the result of a check whose login is not repeated yet.
func (g *loginGuard) refusal(s Spec) (Result, bool) {
	k, ok := loginOf(s)
	if !ok {
		return Result{}, false
	}
	g.mu.Lock()
	h, ok := g.held[k]
	free := !ok || !g.now().Before(h.until)
	if ok && (free || h.byHand == 1) {
		// This sign-in uses up the one by hand, or is the next of its own.
		h.byHand = 2
		if free {
			h.byHand = 0
		}
		free = true
		g.held[k] = h
	}
	g.mu.Unlock()
	if free {
		return Result{}, false
	}
	return Result{Vote: VoteFail, Reason: ReasonAuthError,
		Detail: h.detail + "; not signing in again before " + h.until.Format("2006-01-02 15:04") + " so that the account is not locked"}, true
}

// note remembers a refused login, and forgets it once one is accepted. A
// check that did not get as far as an answer to the login says nothing.
func (g *loginGuard) note(s Spec, r Result) {
	k, ok := loginOf(s)
	if !ok || !r.refused && r.Vote != VoteOK {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !r.refused {
		delete(g.held, k)
		return
	}
	if g.first <= 0 {
		return
	}
	now := g.now()
	h, again := g.held[k]
	if !again && len(g.held) >= maxHeldLogins {
		g.dropOldest()
	}
	h.wait = min(max(h.wait*2, g.first), max(maxLoginWait, g.first))
	h.detail, h.seen, h.until = r.Detail, now, now.Add(h.wait)
	if g.held == nil {
		g.held = map[loginKey]heldLogin{}
	}
	g.held[k] = h
}

func (g *loginGuard) dropOldest() {
	var oldest loginKey
	var at time.Time
	for k, h := range g.held {
		if at.IsZero() || h.seen.Before(at) {
			oldest, at = k, h.seen
		}
	}
	delete(g.held, oldest)
}

// loginRefused is the result of a login the service turned down.
func loginRefused(r Result, format string, args ...any) Result {
	r = failKeep(r, ReasonAuthError, format, args...)
	r.refused = true
	return r
}
