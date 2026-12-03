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

// maxHashes is how many password hashes may run at the same time. Each
// argon2id hash takes argonMemory (64 MiB). Two slots keep a flood's
// hashing memory under 2 × 64 MiB = 128 MiB, handed back after every
// hash, which a small VM (512 MiB) can afford. A hash takes about a
// tenth of a second; further callers wait up to hashWait, then the
// check returns ErrBusy instead of blocking without bound. Callers
// with a trusted device cookie are queued ahead of the rest so a
// legitimate sign-in is not stuck behind a flood.
const maxHashes = 2

// hashWait is how long a password check waits for a free slot.
const hashWait = 3 * time.Second

// HashWait is the password-check queue deadline, for Retry-After.
func HashWait() time.Duration { return hashWait }

// ErrBusy means the password-hash queue did not free a slot in time.
var ErrBusy = errors.New("password check is busy")

// hashGate is a bounded semaphore with a trusted-first waiter queue.
type hashGate struct {
	mu      sync.Mutex
	used    int
	trusted []chan struct{}
	general []chan struct{}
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

// enter takes a slot when one is free (it returns nil) or queues the
// caller and returns the channel the slot will be handed over on.
func (g *hashGate) enter(trusted bool) chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.used < maxHashes {
		g.used++
		return nil
	}
	ch := make(chan struct{}, 1)
	if trusted {
		g.trusted = append(g.trusted, ch)
	} else {
		g.general = append(g.general, ch)
	}
	return ch
}

func (g *hashGate) acquire(trusted bool, wait time.Duration) (func(), error) {
	ch := g.enter(trusted)
	if ch == nil {
		return g.release, nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ch:
		return g.release, nil
	case <-timer.C:
		g.cancel(ch)
		return nil, ErrBusy
	}
}

func (g *hashGate) cancel(ch chan struct{}) {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-ch:
		// A slot was handed over just as we gave up; pass it on or drop it.
		g.handOffOrDec()
		return
	default:
	}
	g.trusted = dropCh(g.trusted, ch)
	g.general = dropCh(g.general, ch)
}

func (g *hashGate) release() {
	g.mu.Lock()
	g.handOffOrDec()
	g.mu.Unlock()
	debug.FreeOSMemory()
}

func (g *hashGate) handOffOrDec() {
	if len(g.trusted) > 0 {
		ch := g.trusted[0]
		g.trusted = g.trusted[1:]
		ch <- struct{}{}
		return
	}
	if len(g.general) > 0 {
		ch := g.general[0]
		g.general = g.general[1:]
		ch <- struct{}{}
		return
	}
	g.used--
}

// hashSlot waits for a free slot with no deadline (used when hashing a
// new password) and returns its release.
func hashSlot() func() {
	if ch := hashes.enter(false); ch != nil {
		<-ch
	}
	return hashes.release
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

// ValidHash reports whether a stored hash is one CheckPassword verifies.
func ValidHash(hash string) bool {
	if isBcrypt(hash) {
		_, err := bcrypt.Cost([]byte(hash))
		return err == nil
	}
	return strings.HasPrefix(hash, "$argon2id$") && len(strings.Split(hash, "$")) == 6
}

// CheckPassword verifies a password in constant time. It waits up to
// hashWait for a hash slot; a timeout is reported as a failed check.
// Prefer CheckPasswordErr when the caller must distinguish a busy queue.
func CheckPassword(hash, pw string) bool {
	ok, _ := CheckPasswordErr(hash, pw, false)
	return ok
}

// CheckPasswordErr verifies a password, waiting up to hashWait for a
// hash slot. trusted callers are served ahead of the general queue.
// A timeout returns ErrBusy.
func CheckPasswordErr(hash, pw string, trusted bool) (bool, error) {
	rel, err := hashes.acquire(trusted, hashWait)
	if err != nil {
		return false, err
	}
	defer rel()
	if isBcrypt(hash) {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil, nil
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, nil
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m > 1<<22 || t > 20 {
		return false, nil
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false, nil
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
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
type UserLimitError struct{ Used, Limit int }

func (e *UserLimitError) Error() string {
	return fmt.Sprintf("an installation may have %d accounts and %d are in use; register for more (Settings › Registration)", e.Limit, e.Used)
}

// CreateUserRole adds an account with a role, optionally limited to some
// configuration sections.
func (s *Store) CreateUserRole(username, password, role string, areas []string) (int64, error) {
	if len(password) < 8 {
		return 0, errors.New("password must be at least 8 characters")
	}
	if !ValidRole(role) {
		return 0, fmt.Errorf("unknown role %q", role)
	}
	if _, err := s.UserID(username); err == nil {
		return 0, ErrUserExists
	}
	return s.insertUser(username, HashPassword(password), role, areas)
}

// CreateUserHash adds an account whose password hash comes from another
// system (bcrypt or argon2id).
func (s *Store) CreateUserHash(username, hash, role string, areas []string) (int64, error) {
	if !ValidHash(hash) {
		return 0, errors.New("unsupported password hash")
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
				return 0, &UserLimitError{Used: n, Limit: limit}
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
	if len(password) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	h := HashPassword(password)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := s.core.Exec(`UPDATE users SET password=? WHERE id=?`, h, userID); err != nil {
		return err
	}
	_, err := s.core.Exec(`DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

// Authenticate checks a username and password.
func (s *Store) Authenticate(username, password string) (*User, error) {
	return s.AuthenticateTrusted(username, password, false)
}

// AuthenticateTrusted is Authenticate, with the password check placed
// at the front of the hash queue when trusted is set (a device that
// has already signed in as this user).
func (s *Store) AuthenticateTrusted(username, password string, trusted bool) (*User, error) {
	var u User
	var hash string
	var prefs sql.NullString
	var areas, groups string
	err := s.core.QueryRow(`SELECT id,username,password,prefs,role,areas,groups FROM users WHERE username=? AND disabled=0`, username).Scan(&u.ID, &u.Username, &hash, &prefs, &u.Role, &areas, &groups)
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same time as a real check so usernames cannot be probed.
		if _, err := CheckPasswordErr(dummyHash(), password, trusted); errors.Is(err, ErrBusy) {
			return nil, err
		}
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	ok, err := CheckPasswordErr(hash, password, trusted)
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
	_, err = s.core.Exec(`INSERT INTO sessions(id_hash,user_id,csrf,created_at,expires_at) VALUES(?,?,?,?,?)`,
		sha(id), userID, csrf, ms(s.now()), ms(s.now().Add(ttl)))
	return id, csrf, err
}

// SessionByID resolves a session cookie.
func (s *Store) SessionByID(id string) (*Session, error) {
	var se Session
	var exp int64
	var prefs sql.NullString
	var areas, groups string
	err := s.core.QueryRow(`SELECT u.id,u.username,u.prefs,u.role,u.areas,u.groups,s.csrf,s.expires_at FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.id_hash=? AND u.disabled=0`, sha(id)).
		Scan(&se.User.ID, &se.User.Username, &prefs, &se.User.Role, &areas, &groups, &se.CSRF, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	se.Expires, se.User.Prefs, se.User.Areas, se.User.Groups = fromMS(exp), prefs.String, splitAreas(areas), splitAreas(groups)
	if s.now().After(se.Expires) {
		return nil, ErrNotFound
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
}

// CreateToken returns the plaintext token "uk_...".
func (s *Store) CreateToken(userID int64, name string, scopes, groups []string) (string, error) {
	plain := "uk_" + randomString(30)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.core.Exec(`INSERT INTO tokens(name,prefix,hash,scopes,groups,user_id,created_at) VALUES(?,?,?,?,?,?,?)`,
		name, plain[:10], sha(plain), strings.Join(scopes, ","), strings.Join(groups, "\n"), userID, ms(s.now()))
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
		AND EXISTS (SELECT 1 FROM users u WHERE u.id=t.user_id AND u.disabled=0 AND u.role='admin')`, sha(plain)).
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
	rows, err := s.core.Query(`SELECT t.id,t.name,t.prefix,t.scopes,t.groups,COALESCE(t.user_id,0),COALESCE(u.username,''),t.created_at,t.last_used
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
		var last sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &scopes, &groups, &t.UserID, &t.Username, &created, &last); err != nil {
			return nil, err
		}
		t.Scopes, t.Groups, t.CreatedAt = strings.Split(scopes, ","), splitAreas(groups), fromMS(created)
		if last.Valid {
			lu := fromMS(last.Int64)
			t.LastUsed = &lu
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
	if plain, _ := s.Setting("push_plain:" + monitor); plain != "" {
		// Brought over from another tool: kept as it was.
		return plain, s.storePushToken(monitor, plain)
	}
	key, err := s.instanceKey()
	if err != nil {
		return "", err
	}
	gen, _ := s.Setting("push_gen:" + monitor)
	plain := "p" + sha(key + "|push|" + monitor + "|" + gen)[:31]
	return plain, s.storePushToken(monitor, plain)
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
func (s *Store) RotatePushToken(monitor string) (string, error) {
	if err := s.DeleteSetting("push_plain:" + monitor); err != nil {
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
