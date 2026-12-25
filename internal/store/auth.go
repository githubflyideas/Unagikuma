package store

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

// ErrNotFound is returned for missing users, sessions and tokens.
var ErrNotFound = errors.New("not found")

// argon2id parameters: interactive logins on small hardware.
const (
	argonTime    = 2
	argonMemory  = 64 * 1024
	argonThreads = 2
	argonKeyLen  = 32
)

func randomString(n int) string {
	b := make([]byte, n)
	// crypto/rand.Read cannot fail: since Go 1.24 it never returns an
	// error (the runtime aborts if the system source is unusable).
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// HashTier is the priority lane a password check hashes in. A flood
// of unauthenticated attempts must never starve the owner: general
// attempts are capped as they always were, and one slot each is
// reserved for a device that has already signed in and for this
// machine itself (loopback), which network attempts cannot occupy.
type HashTier int

const (
	// TierGeneral is an unauthenticated attempt from the network.
	TierGeneral HashTier = iota
	// TierTrusted carries a valid device cookie for the account.
	TierTrusted
	// TierLoopback comes from this machine itself.
	TierLoopback
)

// maxHashes is how many password hashes may run at the same time.
// Each argon2id hash takes argonMemory (64 MiB). General attempts
// keep their two slots, so a flood's hashing memory stays under
// 2 × 64 MiB = 128 MiB, handed back when the gate goes idle, which a small
// VM (512 MiB) can afford; the trusted and loopback lanes add one
// reserved slot each on top, reached only by a valid device cookie
// or from this machine, so the higher peak needs the owner or a
// known device signing in during the flood. A hash takes about a
// tenth of a second; callers past their lane's cap wait up to
// hashWait, then the check returns ErrBusy instead of blocking
// without bound. Queueing alone could not protect a legitimate
// sign-in: on a small CPU the two flood hashes in flight outlast
// the wait, so the lanes are reserved, not just ordered.
const maxHashes = 4

// tierCap is how many hashes each lane may run at once; the caps sum
// to maxHashes, so every lane's slot is there when it is needed.
var tierCap = [3]int{2, 1, 1}

// hashWait is how long a password check waits for a free slot.
const hashWait = 3 * time.Second

// HashWait is the password-check queue deadline, for Retry-After.
func HashWait() time.Duration { return hashWait }

// ErrBusy means the password-hash queue did not free a slot in time.
var ErrBusy = errors.New("password check is busy")

// hashGate is a bounded semaphore with a reserved lane per tier.
type hashGate struct {
	mu     sync.Mutex
	held   [3]int
	queues [3][]chan struct{}
}

var hashes = &hashGate{}

func dropCh(q []chan struct{}, ch chan struct{}) []chan struct{} {
	for i, c := range q {
		if c == ch {
			return append(q[:i], q[i+1:]...)
		}
	}
	return q
}

func (g *hashGate) total() int {
	return g.held[TierGeneral] + g.held[TierTrusted] + g.held[TierLoopback]
}

// enter takes a slot in the caller's lane when one is free (it
// returns nil) or queues the caller and returns the channel the slot
// will be handed over on.
func (g *hashGate) enter(tier HashTier) chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held[tier] < tierCap[tier] && g.total() < maxHashes {
		g.held[tier]++
		return nil
	}
	ch := make(chan struct{}, 1)
	g.queues[tier] = append(g.queues[tier], ch)
	return ch
}

func (g *hashGate) acquire(tier HashTier, wait time.Duration) (func(), error) {
	ch := g.enter(tier)
	if ch == nil {
		return func() { g.release(tier) }, nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ch:
		return func() { g.release(tier) }, nil
	case <-timer.C:
		g.cancel(ch, tier)
		return nil, ErrBusy
	}
}

func (g *hashGate) cancel(ch chan struct{}, tier HashTier) {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-ch:
		// A slot was handed over just as we gave up; pass it on.
		g.held[tier]--
		g.handOff()
		return
	default:
	}
	g.queues[tier] = dropCh(g.queues[tier], ch)
}

func (g *hashGate) release(tier HashTier) {
	g.mu.Lock()
	g.held[tier]--
	g.handOff()
	idle := g.total() == 0
	g.mu.Unlock()
	// Hand the hashing memory back only once the gate is idle.
	// Doing it after every hash makes a flood trigger a full GC per
	// completion, stealing the small CPU the reserved lanes are
	// trying to sign in on; while hashes keep running the arena is
	// simply reused, so the memory bound is unchanged.
	if idle {
		debug.FreeOSMemory()
	}
}

// handOff gives a freed slot to the highest-priority waiter whose
// lane has room: loopback first, then trusted, then general.
func (g *hashGate) handOff() {
	for _, tier := range []HashTier{TierLoopback, TierTrusted, TierGeneral} {
		if len(g.queues[tier]) > 0 && g.held[tier] < tierCap[tier] && g.total() < maxHashes {
			ch := g.queues[tier][0]
			g.queues[tier] = g.queues[tier][1:]
			g.held[tier]++
			ch <- struct{}{}
			return
		}
	}
}

// hashSlot waits for a general slot with no deadline (used when
// hashing a new password) and returns its release.
func hashSlot() func() {
	if ch := hashes.enter(TierGeneral); ch != nil {
		<-ch
	}
	return func() { hashes.release(TierGeneral) }
}

// dummyHash is checked against when the account does not exist, so the
// answer takes as long as for a real one; it is made once.
var dummyHash = sync.OnceValue(func() string { return HashPassword("x") })

// HashPassword hashes with argon2id in the PHC string format.
func HashPassword(pw string) string {
	defer hashSlot()()
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// isBcrypt reports a bcrypt hash, as written by Uptime Kuma and many
// other tools: imported accounts keep their passwords.
func isBcrypt(hash string) bool {
	return strings.HasPrefix(hash, "$2a$") || strings.HasPrefix(hash, "$2b$") || strings.HasPrefix(hash, "$2y$")
}

// Bounds on a stored or imported argon2id hash. The parameters come
// from the hash string, so they are checked before use: a sign-in's
// memory and time stay within known limits. The ranges accept this
// product's own hashes (m=64 MiB, t=2, p=2, a
// 16-byte salt and a 32-byte output, unchanged since they were
// introduced) and the settings other tools commonly write, while
// keeping one check's memory at most four times our own.
const (
	argonMinMemory  = 8 * 1024   // KiB
	argonMaxMemory  = 256 * 1024 // KiB
	argonMinTime    = 1
	argonMaxTime    = 10
	argonMinThreads = 1
	argonMaxThreads = 16
	argonMinSalt    = 8
	argonMaxSalt    = 64
	argonMinKey     = 16
	argonMaxKey     = 64
)

// ErrInvalidHash means a stored hash is not one CheckPassword can
// verify: an unknown shape, or parameters outside the bounds above.
var ErrInvalidHash = errors.New("unsupported password hash")

// parseArgon2Hash parses an argon2id PHC string and checks every
// parameter against the bounds, so the values are safe to hand to
// argon2. Anything else — another version, parameters out of order
// or with trailing junk, padded or invalid base64 — is refused.
func parseArgon2Hash(hash string) (memory, time, threads uint32, salt, key []byte, ok bool) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v=19" {
		return 0, 0, 0, nil, nil, false
	}
	param := func(s, name string, lo, hi uint32) (uint32, bool) {
		v, found := strings.CutPrefix(s, name+"=")
		if !found || v == "" || strings.Trim(v, "0123456789") != "" {
			return 0, false
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n < uint64(lo) || n > uint64(hi) {
			return 0, false
		}
		return uint32(n), true
	}
	fields := strings.Split(parts[3], ",")
	if len(fields) != 3 {
		return 0, 0, 0, nil, nil, false
	}
	var good bool
	if memory, good = param(fields[0], "m", argonMinMemory, argonMaxMemory); !good {
		return 0, 0, 0, nil, nil, false
	}
	if time, good = param(fields[1], "t", argonMinTime, argonMaxTime); !good {
		return 0, 0, 0, nil, nil, false
	}
	if threads, good = param(fields[2], "p", argonMinThreads, argonMaxThreads); !good {
		return 0, 0, 0, nil, nil, false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	key, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil ||
		len(salt) < argonMinSalt || len(salt) > argonMaxSalt ||
		len(key) < argonMinKey || len(key) > argonMaxKey {
		return 0, 0, 0, nil, nil, false
	}
	return memory, time, threads, salt, key, true
}

// maxBcryptCost bounds an imported bcrypt hash: tools write 10-12, and
// 14 takes about a second. Each step doubles the work, so a cost of 31
// would hold a hash slot for days on one sign-in.
const maxBcryptCost = 14

// bcryptCostOK reports a bcrypt hash whose cost is within the bounds.
func bcryptCostOK(hash string) bool {
	c, err := bcrypt.Cost([]byte(hash))
	return err == nil && c >= bcrypt.MinCost && c <= maxBcryptCost
}

// ValidHash reports whether a stored hash is one CheckPassword verifies.
func ValidHash(hash string) bool {
	if isBcrypt(hash) {
		return bcryptCostOK(hash)
	}
	_, _, _, _, _, ok := parseArgon2Hash(hash)
	return ok
}

// CheckPasswordErr verifies a password, waiting up to hashWait for a
// slot in the caller's lane. A timeout returns ErrBusy; a hash that
// is not one we verify returns ErrInvalidHash, before any hashing.
func CheckPasswordErr(hash, pw string, tier HashTier) (bool, error) {
	if isBcrypt(hash) {
		if !bcryptCostOK(hash) {
			return false, ErrInvalidHash
		}
		rel, err := hashes.acquire(tier, hashWait)
		if err != nil {
			return false, err
		}
		defer rel()
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil, nil
	}
	m, t, p, salt, want, ok := parseArgon2Hash(hash)
	if !ok {
		return false, ErrInvalidHash
	}
	rel, err := hashes.acquire(tier, hashWait)
	if err != nil {
		return false, err
	}
	defer rel()
	got := argon2.IDKey([]byte(pw), salt, t, m, uint8(p), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// User is an account.
type User struct {
	ID       int64    `json:"id"`
	Username string   `json:"username"`
	Prefs    string   `json:"-"`     // JSON
	Role     string   `json:"role"`  // admin | operator | viewer
	Areas    []string `json:"areas"` // $SCOPE sections an operator may edit; empty = all
	// Groups are the monitor groups (group= on a monitor) the account sees
	// and, as an operator, changes; empty = none. Administrators see all,
	// including monitors with no group.
	Groups   []string  `json:"groups"`
	Created  time.Time `json:"created_at"`
	Disabled bool      `json:"disabled,omitempty"` // left: cannot log in, its tokens stop working
}

// Roles.
const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
)

// ValidRole reports whether r is a role.
func ValidRole(r string) bool { return r == RoleAdmin || r == RoleOperator || r == RoleViewer }

func splitAreas(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\n")
}

// UserCount returns the number of users (0 = setup needed).
func (s *Store) UserCount() (int, error) {
	var n int
	err := s.core.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser adds an administrator.
func (s *Store) CreateUser(username, password string) (int64, error) {
	return s.CreateUserRole(username, password, RoleAdmin, nil)
}

// ErrUserExists means the username is taken.
var ErrUserExists = errors.New("a user with this name exists")

// UserLimitError means the account limit is reached.
type UserLimitError struct {
	Used, Limit int
	Licensed    bool // the limit is the one of a licence the installation has
}

func (e *UserLimitError) Error() string {
	if e.Licensed {
		return fmt.Sprintf("this licence allows up to %d accounts and %d are in use; a larger licence is needed for more (Settings › Registration)", e.Limit, e.Used)
	}
	return fmt.Sprintf("an installation may have %d accounts and %d are in use; register for more (Settings › Registration)", e.Limit, e.Used)
}

// CreateUserRole adds an account with a role, optionally limited to some
// configuration sections.
func (s *Store) CreateUserRole(username, password, role string, areas []string) (int64, error) {
	if err := ValidatePassword(username, password); err != nil {
		return 0, err
	}
	if !ValidRole(role) {
		return 0, fmt.Errorf("unknown role %q", role)
	}
	// The limit is checked before the costly hash, one creation at a
	// time: of many requests at once, only those that fit are hashed.
	// insertUser checks it again in its transaction for other processes.
	s.createMu.Lock()
	defer s.createMu.Unlock()
	if err := s.userLimitReached(); err != nil {
		return 0, err
	}
	if _, err := s.UserID(username); err == nil {
		return 0, ErrUserExists
	}
	return s.insertUser(username, HashPassword(password), role, areas)
}

// userLimitReached returns a *UserLimitError when no account can be added.
func (s *Store) userLimitReached() error {
	if s.UserLimit == nil {
		return nil
	}
	limit := s.UserLimit()
	if limit <= 0 {
		return nil
	}
	n, err := s.UserCount()
	if err != nil {
		return err
	}
	if n >= limit {
		return &UserLimitError{Used: n, Limit: limit, Licensed: s.UserLimitLicensed != nil && s.UserLimitLicensed()}
	}
	return nil
}

// CreateUserHash adds an account whose password hash comes from another
// system (bcrypt or argon2id).
func (s *Store) CreateUserHash(username, hash, role string, areas []string) (int64, error) {
	if !ValidHash(hash) {
		return 0, fmt.Errorf("unsupported password hash for user %q", username)
	}
	if !ValidRole(role) {
		return 0, fmt.Errorf("unknown role %q", role)
	}
	if _, err := s.UserID(username); err == nil {
		return 0, ErrUserExists
	}
	return s.insertUser(username, hash, role, areas)
}

// insertUser adds the account and gives it its entry in the list of
// people (see LinkUsers).
func (s *Store) insertUser(username, hash, role string, areas []string) (int64, error) {
	limit := 0
	if s.UserLimit != nil {
		limit = s.UserLimit()
	}
	s.wmu.Lock()
	id, err := func() (int64, error) {
		// One transaction (taken for writing at once): the count and the
		// insert cannot be split by another request or process.
		tx, err := s.core.Begin()
		if err != nil {
			return 0, err
		}
		defer func() { _ = tx.Rollback() }()
		if limit > 0 {
			var n int
			if err := tx.QueryRow(`SELECT count(*) FROM users`).Scan(&n); err != nil {
				return 0, err
			}
			if n >= limit {
				return 0, &UserLimitError{Used: n, Limit: limit, Licensed: s.UserLimitLicensed != nil && s.UserLimitLicensed()}
			}
		}
		res, err := tx.Exec(`INSERT INTO users(username,password,created_at,role,areas) VALUES(?,?,?,?,?)`,
			username, hash, ms(s.now()), role, strings.Join(areas, "\n"))
		if err != nil {
			return 0, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		return id, tx.Commit()
	}()
	s.wmu.Unlock()
	if err != nil {
		return 0, err
	}
	_, _ = s.LinkUsers() // the account works without it; the next start adds it
	return id, nil
}

// Users lists the accounts.
func (s *Store) Users() ([]User, error) {
	rows, err := s.core.Query(`SELECT id,username,role,areas,groups,created_at,disabled FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		var areas, groups string
		var created int64
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &areas, &groups, &created, &u.Disabled); err != nil {
			return nil, err
		}
		u.Areas, u.Groups, u.Created = splitAreas(areas), splitAreas(groups), fromMS(created)
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetGroups sets the monitor groups an account sees (empty: all). Its
// sessions end so the new view applies at once.
func (s *Store) SetGroups(userID int64, groups []string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	res, err := s.core.Exec(`UPDATE users SET groups=? WHERE id=?`, strings.Join(groups, "\n"), userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.core.Exec(`DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

// ErrLastAdmin protects the only remaining administrator.
var ErrLastAdmin = errors.New("the last administrator cannot be removed or demoted")

// SetRole changes a user's role and sections; the last administrator
// keeps the role. Sessions end so the new rights apply at once.
func (s *Store) SetRole(userID int64, role string, areas []string) error {
	if !ValidRole(role) {
		return fmt.Errorf("unknown role %q", role)
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if role != RoleAdmin && s.onlyAdmin(userID) {
		return ErrLastAdmin
	}
	res, err := s.core.Exec(`UPDATE users SET role=?, areas=? WHERE id=?`, role, strings.Join(areas, "\n"), userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.core.Exec(`DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

// DeleteUser removes an account, its sessions and its API tokens.
func (s *Store) DeleteUser(userID int64) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.onlyAdmin(userID) {
		return ErrLastAdmin
	}
	if _, err := s.core.Exec(`DELETE FROM tokens WHERE user_id=?`, userID); err != nil {
		return err
	}
	res, err := s.core.Exec(`DELETE FROM users WHERE id=?`, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// onlyAdmin reports whether userID is the one administrator (lock held).
func (s *Store) onlyAdmin(userID int64) bool {
	var role string
	var admins int
	_ = s.core.QueryRow(`SELECT role FROM users WHERE id=?`, userID).Scan(&role)
	_ = s.core.QueryRow(`SELECT COUNT(*) FROM users WHERE role='admin' AND disabled=0`).Scan(&admins)
	return role == RoleAdmin && admins <= 1
}

// UserID looks up an account by name.
func (s *Store) UserID(username string) (int64, error) {
	var id int64
	err := s.core.QueryRow(`SELECT id FROM users WHERE username=?`, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// SetPassword changes a user's password and ends their sessions.
func (s *Store) SetPassword(userID int64, password string) error {
	// The same rule as a new account, the user name included: a changed
	// or reset password must not be the one a guesser tries first.
	var username string
	err := s.core.QueryRow(`SELECT username FROM users WHERE id=?`, userID).Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := ValidatePassword(username, password); err != nil {
		return err
	}
	h := HashPassword(password)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := s.core.Exec(`UPDATE users SET password=? WHERE id=?`, h, userID); err != nil {
		return err
	}
	_, err = s.core.Exec(`DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

// Authenticate checks a username and password.
func (s *Store) Authenticate(username, password string) (*User, error) {
	return s.AuthenticateTier(username, password, TierGeneral)
}

// AuthenticateTier is Authenticate, with the password check hashing
// in the caller's lane: a device that has already signed in as this
// user, or this machine itself, is not stuck behind a flood.
func (s *Store) AuthenticateTier(username, password string, tier HashTier) (*User, error) {
	var u User
	var hash string
	var prefs sql.NullString
	var areas, groups string
	err := s.core.QueryRow(`SELECT id,username,password,prefs,role,areas,groups FROM users WHERE username=? AND disabled=0`, username).Scan(&u.ID, &u.Username, &hash, &prefs, &u.Role, &areas, &groups)
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same time as a real check so usernames cannot be probed.
		if _, err := CheckPasswordErr(dummyHash(), password, tier); errors.Is(err, ErrBusy) {
			return nil, err
		}
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	ok, err := CheckPasswordErr(hash, password, tier)
	if errors.Is(err, ErrInvalidHash) {
		// A stored hash we cannot verify is a failed sign-in, like a
		// wrong password — never a server error.
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	if isBcrypt(hash) {
		// An imported hash: store our own from now on.
		h := HashPassword(password)
		s.wmu.Lock()
		_, _ = s.core.Exec(`UPDATE users SET password=? WHERE id=?`, h, u.ID)
		s.wmu.Unlock()
	}
	u.Prefs, u.Areas, u.Groups = prefs.String, splitAreas(areas), splitAreas(groups)
	return &u, nil
}

// Session is a logged-in browser.
type Session struct {
	User    User
	CSRF    string
	Expires time.Time
}

// CreateSession returns the session id (only its hash is stored).
func (s *Store) CreateSession(userID int64, ttl time.Duration) (id, csrf string, err error) {
	id, csrf = randomString(32), randomString(24)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	now := s.now()
	_, err = s.core.Exec(`INSERT INTO sessions(id_hash,user_id,csrf,created_at,expires_at,last_seen) VALUES(?,?,?,?,?,?)`,
		sha(id), userID, csrf, ms(now), ms(now.Add(ttl)), ms(now))
	return id, csrf, err
}

// SessionByID resolves a session cookie.
func (s *Store) SessionByID(id string) (*Session, error) { return s.SessionByIDIdle(id, 0) }

// SessionByIDIdle resolves a session cookie; with idle > 0 a session that
// has not been used for that long is over (and is removed). Use moves the
// mark forward at most once a minute, so reading stays cheap.
func (s *Store) SessionByIDIdle(id string, idle time.Duration) (*Session, error) {
	var se Session
	var exp, created int64
	var seen sql.NullInt64
	var prefs sql.NullString
	var areas, groups string
	err := s.core.QueryRow(`SELECT u.id,u.username,u.prefs,u.role,u.areas,u.groups,s.csrf,s.expires_at,s.created_at,s.last_seen FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.id_hash=? AND u.disabled=0`, sha(id)).
		Scan(&se.User.ID, &se.User.Username, &prefs, &se.User.Role, &areas, &groups, &se.CSRF, &exp, &created, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	se.Expires, se.User.Prefs, se.User.Areas, se.User.Groups = fromMS(exp), prefs.String, splitAreas(areas), splitAreas(groups)
	now := s.now()
	if now.After(se.Expires) {
		return nil, ErrNotFound
	}
	// A session made before 3.7.0 has no mark (every new one has): its
	// idle time counts from now, the first time it is seen after the
	// upgrade, not from when it was made, so an upgrade does not sign out
	// everyone who signed in more than api.session-idle ago.
	last := ms(now)
	if seen.Valid {
		last = seen.Int64
	}
	if idle > 0 && now.Sub(fromMS(last)) > idle {
		_ = s.DeleteSession(id)
		return nil, ErrNotFound
	}
	if !seen.Valid || now.Sub(fromMS(last)) > time.Minute {
		s.wmu.Lock()
		_, _ = s.core.Exec(`UPDATE sessions SET last_seen=? WHERE id_hash=?`, ms(now), sha(id))
		s.wmu.Unlock()
	}
	return &se, nil
}

// DeleteSession logs out.
func (s *Store) DeleteSession(id string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.core.Exec(`DELETE FROM sessions WHERE id_hash=?`, sha(id))
	return err
}

// SetPrefs stores a user's UI preferences (JSON).
func (s *Store) SetPrefs(userID int64, prefs string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.core.Exec(`UPDATE users SET prefs=? WHERE id=?`, prefs, userID)
	return err
}

// Token is an API token (the plaintext is shown once at creation).
type Token struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Prefix string   `json:"prefix"`
	Scopes []string `json:"scopes"`
	// Groups limits the token to the monitors in these groups, as an
	// account's groups do; empty: not limited.
	Groups    []string   `json:"groups"`
	UserID    int64      `json:"user_id"`
	Username  string     `json:"username"` // the administrator who made it ("" once that account is gone)
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"last_used,omitempty"`
	// ExpiresAt is when the token stops working; nil: it does not expire.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Bounds of a token's lifetime when it has one.
const (
	MinTokenTTL = time.Hour
	MaxTokenTTL = 730 * 24 * time.Hour
)

// CreateToken returns the plaintext token "uk_..." (it does not expire).
func (s *Store) CreateToken(userID int64, name string, scopes, groups []string) (string, error) {
	return s.CreateTokenTTL(userID, name, scopes, groups, 0)
}

// CreateTokenTTL is CreateToken with a lifetime between MinTokenTTL and
// MaxTokenTTL; 0 means no expiry.
func (s *Store) CreateTokenTTL(userID int64, name string, scopes, groups []string, ttl time.Duration) (string, error) {
	var exp any
	if ttl != 0 {
		if ttl < MinTokenTTL || ttl > MaxTokenTTL {
			return "", fmt.Errorf("a token lives between %d hour and %d days", int(MinTokenTTL/time.Hour), int(MaxTokenTTL/(24*time.Hour)))
		}
		exp = ms(s.now().Add(ttl))
	}
	plain := "uk_" + randomString(30)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.core.Exec(`INSERT INTO tokens(name,prefix,hash,scopes,groups,user_id,created_at,expires_at) VALUES(?,?,?,?,?,?,?,?)`,
		name, plain[:10], sha(plain), strings.Join(scopes, ","), strings.Join(groups, "\n"), userID, ms(s.now()), exp)
	return plain, err
}

// TokenByPlain resolves a bearer token and records its use. Only tokens
// made by an account that is still an enabled administrator count: tokens
// are made by administrators, and one who is moved to another role (or
// disabled) must not keep an administrator's reach through them.
func (s *Store) TokenByPlain(plain string) (*Token, error) {
	var t Token
	var scopes, groups string
	var created int64
	err := s.core.QueryRow(`SELECT id,name,prefix,scopes,groups,user_id,created_at FROM tokens t WHERE hash=?
		AND (t.expires_at IS NULL OR t.expires_at > ?)
		AND EXISTS (SELECT 1 FROM users u WHERE u.id=t.user_id AND u.disabled=0 AND u.role='admin')`, sha(plain), ms(s.now())).
		Scan(&t.ID, &t.Name, &t.Prefix, &scopes, &groups, &t.UserID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Scopes, t.Groups, t.CreatedAt = strings.Split(scopes, ","), splitAreas(groups), fromMS(created)
	s.wmu.Lock()
	_, _ = s.core.Exec(`UPDATE tokens SET last_used=? WHERE id=?`, ms(s.now()), t.ID)
	s.wmu.Unlock()
	return &t, nil
}

// Tokens lists API tokens.
func (s *Store) Tokens() ([]Token, error) {
	rows, err := s.core.Query(`SELECT t.id,t.name,t.prefix,t.scopes,t.groups,COALESCE(t.user_id,0),COALESCE(u.username,''),t.created_at,t.last_used,t.expires_at
		FROM tokens t LEFT JOIN users u ON u.id=t.user_id ORDER BY t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var t Token
		var scopes, groups string
		var created int64
		var last, expires sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &scopes, &groups, &t.UserID, &t.Username, &created, &last, &expires); err != nil {
			return nil, err
		}
		t.Scopes, t.Groups, t.CreatedAt = strings.Split(scopes, ","), splitAreas(groups), fromMS(created)
		if last.Valid {
			lu := fromMS(last.Int64)
			t.LastUsed = &lu
		}
		if expires.Valid {
			ex := fromMS(expires.Int64)
			t.ExpiresAt = &ex
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteToken revokes a token.
func (s *Store) DeleteToken(id int64) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.core.Exec(`DELETE FROM tokens WHERE id=?`, id)
	return err
}

// DeleteUserTokens revokes every API token of a user and says how many.
func (s *Store) DeleteUserTokens(userID int64) (int, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	res, err := s.core.Exec(`DELETE FROM tokens WHERE user_id=?`, userID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// PushToken returns the push token of a monitor, creating one if needed.
// Only the hash is stored; the plaintext is derived from a per-install
// secret (and a rotation counter) so the UI can show the URL again.
func (s *Store) PushToken(monitor string) (string, error) {
	plain, err := s.pushTokenOf(monitor)
	if err != nil {
		return "", err
	}
	return plain, s.storePushToken(monitor, plain)
}

func (s *Store) pushTokenOf(monitor string) (string, error) {
	if plain, _ := s.Setting("push_plain:" + monitor); plain != "" {
		return plain, nil // brought over from another tool or machine: kept as it was
	}
	key, err := s.instanceKey()
	if err != nil {
		return "", err
	}
	gen, _ := s.Setting("push_gen:" + monitor)
	return "p" + sha(key + "|push|" + monitor + "|" + gen)[:31], nil
}

// CopiedPushToken is the token CopyPushTokens brought for a monitor;
// ErrNotFound before it did. One made here would be an address nobody knows.
func (s *Store) CopiedPushToken(monitor string) (string, error) {
	plain, err := s.Setting("push_plain:" + monitor)
	if err == nil && plain == "" {
		err = ErrNotFound
	}
	return plain, err
}

// CopyPushTokens takes over the push tokens of these monitors from src, the
// master's state: a job keeps its address when another machine becomes the
// master, and any machine of the cluster knows whose push it has received.
// Tokens that are the same already cost one read each.
func (s *Store) CopyPushTokens(src *Store, monitors []string) error {
	news := map[string]string{}
	for _, m := range monitors {
		plain, err := src.pushTokenOf(m)
		if err != nil {
			return err
		}
		if have, err := s.MonitorByPushToken(plain); err == nil && have == m {
			if kept, _ := s.pushTokenOf(m); kept == plain {
				continue
			}
		}
		news[m] = plain
	}
	if len(news) == 0 {
		return nil
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.core.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for m, plain := range news {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`DELETE FROM push_tokens WHERE hash=? AND monitor<>?`, []any{sha(plain), m}},
			{`INSERT INTO push_tokens(hash,monitor,created_at) VALUES(?,?,?) ON CONFLICT(monitor) DO UPDATE SET hash=excluded.hash`, []any{sha(plain), m, ms(s.now())}},
			{`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, []any{"push_plain:" + m, plain}},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) storePushToken(monitor, plain string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.core.Exec(`INSERT INTO push_tokens(hash,monitor,created_at) VALUES(?,?,?) ON CONFLICT(monitor) DO UPDATE SET hash=excluded.hash`,
		sha(plain), monitor, ms(s.now()))
	return err
}

var pushTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{6,128}$`)

// SetPushToken gives a monitor a push token chosen elsewhere: the one it
// had in Uptime Kuma, so senders keep working. A token used by another
// monitor is refused.
func (s *Store) SetPushToken(monitor, plain string) error {
	if !pushTokenRe.MatchString(plain) {
		return errors.New("a push token is 6 to 128 letters, digits, - or _")
	}
	if m, err := s.MonitorByPushToken(plain); err == nil && m != monitor {
		return fmt.Errorf("the push token is already used by %s", m)
	}
	if err := s.SetSetting("push_plain:"+monitor, plain); err != nil {
		return err
	}
	return s.storePushToken(monitor, plain)
}

// MonitorByPushToken resolves a push token.
func (s *Store) MonitorByPushToken(plain string) (string, error) {
	var m string
	err := s.core.QueryRow(`SELECT monitor FROM push_tokens WHERE hash=?`, sha(plain)).Scan(&m)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return m, err
}

// RotatePushToken invalidates a monitor's push URL and returns the new token.
// What the old URL took (its seq= and id= record) goes with it.
func (s *Store) RotatePushToken(monitor string) (string, error) {
	if err := s.DeleteSetting("push_plain:" + monitor); err != nil {
		return "", err
	}
	if err := s.DeleteSetting("push_seen:" + monitor); err != nil {
		return "", err
	}
	gen, _ := s.Setting("push_gen:" + monitor)
	n, _ := strconv.Atoi(gen)
	if err := s.SetSetting("push_gen:"+monitor, strconv.Itoa(n+1)); err != nil {
		return "", err
	}
	return s.PushToken(monitor)
}

// instanceKey is a random per-installation secret.
func (s *Store) instanceKey() (string, error) {
	k, err := s.Setting("instance_key")
	if err != nil || k != "" {
		return k, err
	}
	k = randomString(32)
	return k, s.SetSetting("instance_key", k)
}

// InstanceKey is the installation secret used to sign device cookies.
func (s *Store) InstanceKey() (string, error) { return s.instanceKey() }

var errPasswordName = errors.New("the password may not be the user name")

var errPasswordCommon = errors.New("that password is too common or too simple: choose a longer one that is not a known word or a run of one character")

// commonPassword lists passwords every guessing list starts with, and the
// product's own name. Compared lower-case.
var commonPassword = func() map[string]bool {
	m := map[string]bool{}
	for _, p := range []string{
		"password", "password1", "password12", "password123", "passw0rd", "p@ssw0rd", "p@ssword", "12345678", "123456789", "1234567890",
		"123123123", "12341234", "87654321", "987654321", "11111111", "00000000", "22222222", "88888888", "66666666", "qwertyui",
		"qwerty123", "qwertyuiop", "asdfghjk", "asdf1234", "abcd1234", "abcdefgh", "abc12345", "1q2w3e4r", "1qaz2wsx", "q1w2e3r4",
		"iloveyou", "letmein1", "welcome1", "welcome123", "admin123", "admin1234", "adminadmin", "administrator", "unagikuma",
		"changeme", "changeme123", "monitor123", "football", "baseball", "trustno1", "superman", "dragon12", "sunshine",
	} {
		m[p] = true
	}
	return m
}()

func allSame(p string) bool {
	r := []rune(p)
	for _, c := range r[1:] {
		if c != r[0] {
			return false
		}
	}
	return true
}

// ValidatePassword is the rule for a new password: at least 8 characters, not
// the user's name, not a password every guessing list starts with, not one
// character repeated.
func ValidatePassword(username, password string) error {
	if utf8.RuneCountInString(password) < 8 { // characters, not bytes: three Chinese characters are not eight
		return errors.New("password must be at least 8 characters")
	}
	if strings.EqualFold(password, username) {
		return errPasswordName
	}
	if commonPassword[strings.ToLower(password)] || allSame(password) {
		return errPasswordCommon
	}
	return nil
}
