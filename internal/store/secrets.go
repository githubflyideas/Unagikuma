package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Secrets use envelope encryption: each value is sealed with its own random
// data key (AES-256-GCM), and the data key is sealed with the installation
// key (KEK). Rotating the KEK only rewraps the small data keys.

// LoadOrCreateKey returns the 32-byte KEK: UNAGIKUMA_SECRET_KEY (base64)
// when set, else the key file in dir, created with mode 0600 if missing.
func LoadOrCreateKey(dir string) ([]byte, error) {
	if v := os.Getenv("UNAGIKUMA_SECRET_KEY"); v != "" {
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
		if err != nil || len(k) != 32 {
			return nil, errors.New("UNAGIKUMA_SECRET_KEY must be 32 bytes, base64-encoded")
		}
		return k, nil
	}
	path := filepath.Join(dir, "unagikuma.key")
	if b, err := os.ReadFile(path); err == nil {
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(k) != 32 {
			return nil, fmt.Errorf("%s is not a valid key", path)
		}
		return k, nil
	}
	// No key file. A new key is only right for a directory with nothing
	// sealed in it: with secrets already there it would make every one of
	// them unreadable, and the server would start as if nothing were wrong.
	if hasSecrets(dir) {
		return nil, fmt.Errorf("%s is missing, but the data directory holds saved secrets that only it can open: put the key file back (or set UNAGIKUMA_SECRET_KEY), or restore from a backup", path)
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := createKeyFile(path, k); err != nil {
		if errors.Is(err, os.ErrExist) {
			// Another process made the key first (the server and an import
			// starting together): use theirs.
			return LoadOrCreateKey(dir)
		}
		return nil, err
	}
	return k, nil
}

// createKeyFile writes the key under a temporary name and links it into
// place, so the file never exists half written and an existing one is never
// replaced (os.ErrExist). A file system without links gets an exclusive
// create instead.
func createKeyFile(path string, k []byte) error {
	data := []byte(base64.StdEncoding.EncodeToString(k) + "\n")
	tmp, err := os.CreateTemp(filepath.Dir(path), ".unagikuma.key.*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), path); err == nil || errors.Is(err, os.ErrExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// hasSecrets reports whether the databases in dir already hold a saved
// secret. A missing or unreadable database holds none.
func hasSecrets(dir string) bool {
	path := filepath.Join(dir, "core.db")
	if _, err := os.Stat(path); err != nil {
		return false
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return false
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM secrets`).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

func keyID(kek []byte) string {
	h := sha256.Sum256(kek)
	return hex.EncodeToString(h[:4])
}

// sealV2 marks a value bound to the row that holds it: the row's own
// name (the additional data of AES-GCM), so a sealed value moved to
// another row, by someone who can write the database file, does not
// open there. Values without it were sealed by earlier versions with no
// additional data; they are read until the store has sealed them again.
const sealV2 = "v2:"

func seal(key, plain []byte, aad string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return sealV2 + base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, []byte(aad))), nil
}

// unseal opens a value of the row named by aad. A value with no binding
// is taken only until the store has sealed all of its values again.
func (s *Store) unseal(key []byte, sealed, aad string) ([]byte, error) {
	var ad []byte
	if rest, ok := strings.CutPrefix(sealed, sealV2); ok {
		sealed, ad = rest, []byte(aad)
	} else if s.sealStrict() {
		return nil, errors.New("a sealed value without its binding")
	}
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(b) < gcm.NonceSize() {
		return nil, errors.New("corrupt secret")
	}
	return gcm.Open(nil, b[:gcm.NonceSize()], b[gcm.NonceSize():], ad)
}

// The rows' binding strings.
func aadValue(name string) string { return "secret/value/" + name }
func aadDEK(name string) string   { return "secret/dek/" + name }
func aadTwoFA(uid int64) string   { return "2fa/" + strconv.FormatInt(uid, 10) }

const sealStrictKey = "sealed_aad"

// sealStrict reports whether every sealed value of this database is
// bound (a setting written once they all are).
func (s *Store) sealStrict() bool {
	s.strictOnce.Do(func() {
		var v string
		if s.core.QueryRow(`SELECT value FROM settings WHERE key=?`, sealStrictKey).Scan(&v) == nil && v == "1" {
			s.strictV.Store(true)
		}
	})
	return s.strictV.Load()
}

// bindSealed seals the values an earlier version left unbound again, each
// to its row, and then records that none is left. It does nothing for a
// value sealed with another key (that one is the other key's to move).
func (x *Secrets) bindSealed() {
	s := x.s
	if s.sealStrict() {
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.core.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	kid := keyID(x.kek)
	complete := true
	type srow struct{ name, dek, val string }
	var srows []srow
	rows, err := tx.Query(`SELECT name,key_id,dek,value FROM secrets`)
	if err != nil {
		return
	}
	for rows.Next() {
		var r srow
		var k string
		if rows.Scan(&r.name, &k, &r.dek, &r.val) != nil {
			rows.Close()
			return
		}
		if k != kid {
			complete = false
			continue
		}
		srows = append(srows, r)
	}
	rows.Close()
	for _, r := range srows {
		if strings.HasPrefix(r.dek, sealV2) && strings.HasPrefix(r.val, sealV2) {
			continue
		}
		d, e1 := s.unseal(x.kek, r.dek, aadDEK(r.name))
		v, e2 := s.unseal(d, r.val, aadValue(r.name))
		if e1 != nil || e2 != nil {
			complete = false
			continue
		}
		nd, e1 := seal(x.kek, d, aadDEK(r.name))
		nv, e2 := seal(d, v, aadValue(r.name))
		if e1 != nil || e2 != nil {
			return
		}
		if _, err := tx.Exec(`UPDATE secrets SET dek=?, value=? WHERE name=?`, nd, nv, r.name); err != nil {
			return
		}
	}
	type trow struct {
		uid int64
		sec string
	}
	var trows []trow
	rows, err = tx.Query(`SELECT user_id,key_id,secret FROM user_2fa`)
	if err == nil {
		for rows.Next() {
			var r trow
			var k string
			if rows.Scan(&r.uid, &k, &r.sec) != nil {
				rows.Close()
				return
			}
			if k != kid {
				complete = false
				continue
			}
			trows = append(trows, r)
		}
		rows.Close()
	}
	for _, r := range trows {
		if strings.HasPrefix(r.sec, sealV2) {
			continue
		}
		plain, err := s.unseal(x.kek, r.sec, aadTwoFA(r.uid))
		if err != nil {
			complete = false
			continue
		}
		n, err := seal(x.kek, plain, aadTwoFA(r.uid))
		if err != nil {
			return
		}
		if _, err := tx.Exec(`UPDATE user_2fa SET secret=? WHERE user_id=?`, n, r.uid); err != nil {
			return
		}
	}
	if complete {
		if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES(?, '1') ON CONFLICT(key) DO UPDATE SET value='1'`, sealStrictKey); err != nil {
			return
		}
	}
	if tx.Commit() == nil && complete {
		s.strictV.Store(true)
	}
}

// SecretInfo describes a secret without its value.
type SecretInfo struct {
	Name      string    `json:"name"`
	Scopes    []string  `json:"scopes,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Secrets is the encrypted secret store.
type Secrets struct {
	s   *Store
	kek []byte
}

// Secrets binds the secret store to a KEK.
func (s *Store) Secrets(kek []byte) *Secrets {
	x := &Secrets{s: s, kek: kek}
	x.bindSealed()
	return x
}

// Put stores or replaces a secret.
func (x *Secrets) Put(name, value string, scopes []string) error {
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return err
	}
	val, err := seal(dek, []byte(value), aadValue(name))
	if err != nil {
		return err
	}
	wrapped, err := seal(x.kek, dek, aadDEK(name))
	if err != nil {
		return err
	}
	sc, _ := json.Marshal(scopes)
	x.s.wmu.Lock()
	defer x.s.wmu.Unlock()
	_, err = x.s.core.Exec(`INSERT INTO secrets(name,key_id,dek,value,scopes,updated_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET key_id=excluded.key_id,dek=excluded.dek,value=excluded.value,scopes=excluded.scopes,updated_at=excluded.updated_at`,
		name, keyID(x.kek), wrapped, val, string(sc), ms(x.s.now()))
	return err
}

// Get decrypts a secret.
func (x *Secrets) Get(name string) (string, error) {
	var kid, dek, val string
	err := x.s.core.QueryRow(`SELECT key_id,dek,value FROM secrets WHERE name=?`, name).Scan(&kid, &dek, &val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if kid != keyID(x.kek) {
		return "", errors.New("secret was encrypted with a different key (unagikuma.key changed?)")
	}
	d, err := x.s.unseal(x.kek, dek, aadDEK(name))
	if err != nil {
		return "", errors.New("cannot unwrap the secret's key")
	}
	v, err := x.s.unseal(d, val, aadValue(name))
	if err != nil {
		return "", errors.New("cannot decrypt the secret")
	}
	return string(v), nil
}

// Stamp changes whenever a secret is put again ("" when there is none):
// a digest of its ciphertext, sealed afresh on every Put. It reveals nothing
// of the value.
func (x *Secrets) Stamp(name string) string {
	var val string
	if x.s.core.QueryRow(`SELECT value FROM secrets WHERE name=?`, name).Scan(&val) != nil {
		return ""
	}
	h := sha256.Sum256([]byte(val))
	return hex.EncodeToString(h[:8])
}

// Has reports whether a secret exists.
func (x *Secrets) Has(name string) bool {
	var n int
	_ = x.s.core.QueryRow(`SELECT COUNT(*) FROM secrets WHERE name=?`, name).Scan(&n)
	return n > 0
}

// Delete removes a secret.
func (x *Secrets) Delete(name string) error {
	x.s.wmu.Lock()
	defer x.s.wmu.Unlock()
	_, err := x.s.core.Exec(`DELETE FROM secrets WHERE name=?`, name)
	return err
}

// List returns secret names and scopes, never values.
func (x *Secrets) List() ([]SecretInfo, error) {
	rows, err := x.s.core.Query(`SELECT name,scopes,updated_at FROM secrets ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SecretInfo{}
	for rows.Next() {
		var si SecretInfo
		var sc sql.NullString
		var up int64
		if err := rows.Scan(&si.Name, &sc, &up); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(sc.String), &si.Scopes)
		si.UpdatedAt = fromMS(up)
		out = append(out, si)
	}
	return out, rows.Err()
}

// Rotate rewraps every data key with a new KEK in one transaction.
func (x *Secrets) Rotate(newKEK []byte) error {
	x.s.wmu.Lock()
	defer x.s.wmu.Unlock()
	tx, err := x.s.core.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT name,dek FROM secrets`)
	if err != nil {
		return err
	}
	type rw struct{ name, dek string }
	var all []rw
	for rows.Next() {
		var r rw
		if err := rows.Scan(&r.name, &r.dek); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	rows.Close()
	for _, r := range all {
		d, err := x.s.unseal(x.kek, r.dek, aadDEK(r.name))
		if err != nil {
			return fmt.Errorf("secret %s: cannot unwrap with the current key", r.name)
		}
		wrapped, err := seal(newKEK, d, aadDEK(r.name))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE secrets SET dek=?, key_id=? WHERE name=?`, wrapped, keyID(newKEK), r.name); err != nil {
			return err
		}
	}
	// The second-factor secrets are sealed with the key itself.
	trows, err := tx.Query(`SELECT user_id,secret FROM user_2fa`)
	if err != nil {
		return err
	}
	type tf struct {
		uid    int64
		sealed string
	}
	var tfs []tf
	for trows.Next() {
		var r tf
		if err := trows.Scan(&r.uid, &r.sealed); err != nil {
			trows.Close()
			return err
		}
		tfs = append(tfs, r)
	}
	trows.Close()
	for _, r := range tfs {
		plain, err := x.s.unseal(x.kek, r.sealed, aadTwoFA(r.uid))
		if err != nil {
			return fmt.Errorf("two-factor secret of user %d: cannot open with the current key", r.uid)
		}
		re, err := seal(newKEK, plain, aadTwoFA(r.uid))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE user_2fa SET secret=?, key_id=? WHERE user_id=?`, re, keyID(newKEK), r.uid); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	x.kek = newKEK
	return nil
}

// CheckRestoreKey refuses a backup unpacked into dir whose saved secrets
// could not be opened after the restore: the key is the backup's own
// unagikuma.key, else UNAGIKUMA_SECRET_KEY, else the one in keyDir (the
// installation being restored over). A backup made without a passphrase
// leaves the key out.
func CheckRestoreKey(dir, keyDir string) error {
	path := filepath.Join(dir, "core.db")
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT DISTINCT key_id FROM secrets`)
	if err != nil {
		return nil // no secrets table: nothing sealed
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	// Two-factor secrets are sealed with the same key (an older backup has no such table).
	if r2, err := db.Query(`SELECT DISTINCT key_id FROM user_2fa`); err == nil {
		for r2.Next() {
			var id string
			if r2.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		r2.Close()
	}
	if len(ids) == 0 {
		return nil
	}
	var kek []byte
	readKey := func(d string) []byte {
		b, err := os.ReadFile(filepath.Join(d, "unagikuma.key"))
		if err != nil {
			return nil
		}
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(k) != 32 {
			return nil
		}
		return k
	}
	if kek = readKey(dir); kek == nil {
		if v := os.Getenv("UNAGIKUMA_SECRET_KEY"); v != "" {
			kek, _ = base64.StdEncoding.DecodeString(strings.TrimSpace(v))
		} else {
			kek = readKey(keyDir)
		}
	}
	const how = "make the backup again with a passphrase (it then carries the key), or restore it on the server it came from"
	if len(kek) != 32 {
		return fmt.Errorf("this backup holds saved secrets (passwords, tokens) but not the key that opens them; %s", how)
	}
	for _, id := range ids {
		if id != keyID(kek) {
			return fmt.Errorf("this backup holds saved secrets (passwords, tokens) sealed with a key this server does not have; %s", how)
		}
	}
	return nil
}
