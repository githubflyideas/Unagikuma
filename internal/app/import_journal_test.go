package app

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/githubflyideas/unagikuma/internal/store"
)

func kumaJSON(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../importer/testdata/kuma.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// kumaDB builds a minimal Uptime Kuma database: two accounts and one
// monitor, no secrets.
func kumaDB(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kuma.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("kuma-pass-1"), 4)
	for _, q := range []string{
		`CREATE TABLE user (id INTEGER PRIMARY KEY, username TEXT, password TEXT, active BOOLEAN)`,
		`CREATE TABLE monitor (id INTEGER PRIMARY KEY, name TEXT, active BOOLEAN, interval INT, hostname TEXT, port INT, type TEXT)`,
		`INSERT INTO user VALUES (1, 'kumaone', '` + string(hash) + `', 1)`,
		`INSERT INTO user VALUES (2, 'kumatwo', '` + string(hash) + `', 1)`,
		`INSERT INTO monitor VALUES (1, 'BJ core', 1, 30, '10.10.0.9', 22, 'port')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func journalStands(t *testing.T, a *App) bool {
	t.Helper()
	_, ok, err := a.store.ImportJournal()
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

// A secret store failure mid-import leaves nothing behind: no secrets,
// no journal, the configuration untouched.
func TestImportSecretFailureUndoesAll(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	serial := a.Config().Serial
	calls := 0
	importHook = func(stage string) error {
		if stage == "secret" {
			calls++
			if calls == 2 {
				return errors.New("disk full")
			}
		}
		return nil
	}
	defer func() { importHook = nil }()
	if _, _, _, err := a.ImportKuma(kumaJSON(t), "alice", KumaOptions{}); err == nil {
		t.Fatal("import succeeded despite the injected failure")
	}
	if a.Config().Serial != serial {
		t.Fatal("configuration changed on a failed import")
	}
	if list, _ := a.secrets.List(); len(list) != 0 {
		t.Fatalf("secrets left behind: %v", list)
	}
	if journalStands(t, a) {
		t.Fatal("journal left behind")
	}
	// And the same file imports cleanly afterwards.
	importHook = nil
	if _, _, _, err := a.ImportKuma(kumaJSON(t), "alice", KumaOptions{}); err != nil {
		t.Fatalf("re-import after failure: %v", err)
	}
}

// The configuration commit failing at the rename (a full disk) keeps
// the old configuration and undoes the secrets.
func TestImportConfigCommitFailureUndoesAll(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	serial := a.Config().Serial
	renameFile = func(old, new string) error { return errors.New("no space left on device") }
	defer func() { renameFile = os.Rename }()
	if _, _, _, err := a.ImportKuma(kumaJSON(t), "alice", KumaOptions{}); err == nil {
		t.Fatal("import succeeded despite the failed commit")
	}
	if a.Config().Serial != serial {
		t.Fatal("configuration changed on a failed commit")
	}
	if list, _ := a.secrets.List(); len(list) != 0 {
		t.Fatalf("secrets left behind: %v", list)
	}
	if journalStands(t, a) {
		t.Fatal("journal left behind")
	}
}

// An account failure after the configuration commit rolls the whole
// import back: monitors out, the account already created removed.
func TestImportAccountFailureRollsBack(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	calls := 0
	importHook = func(stage string) error {
		if stage == "user" {
			calls++
			if calls == 2 {
				return errors.New("disk full")
			}
		}
		return nil
	}
	defer func() { importHook = nil }()
	if _, _, _, err := a.ImportKuma(kumaDB(t), "alice", KumaOptions{}); err == nil {
		t.Fatal("import succeeded despite the injected failure")
	}
	if a.Config().Config.FindMonitor("bj-core") != nil {
		t.Fatal("imported monitor survived the rollback")
	}
	for _, name := range []string{"kumaone", "kumatwo"} {
		if _, err := a.store.UserID(name); err == nil {
			t.Fatalf("account %s survived the rollback", name)
		}
	}
	if journalStands(t, a) {
		t.Fatal("journal left behind")
	}
}

// A crash after the secrets but before the configuration commit: the
// next start removes the orphan secrets and the file imports cleanly,
// with no renamed duplicates.
func TestImportCrashBeforeCommitReconciled(t *testing.T) {
	a, _, _, dir := newApp(t, testConfig)
	if err := a.secrets.Put("kuma_tg_ops_token", "123:ABC", nil); err != nil {
		t.Fatal(err)
	}
	if err := a.store.BeginImportJournal(store.ImportJournal{
		Phase: "started", PreSerial: a.Config().Serial, PreHash: a.Config().SHA,
		Secrets: []string{"kuma_tg_ops_token"},
	}); err != nil {
		t.Fatal(err)
	}
	a.Store().Close()

	a2, err := New(Options{DataDir: dir, Probe: (&fakeProbes{fail: map[string]bool{}}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Store().Close()
	if a2.secrets.Has("kuma_tg_ops_token") {
		t.Fatal("orphan secret survived reconciliation")
	}
	if journalStands(t, a2) {
		t.Fatal("journal survived reconciliation")
	}
	if _, _, _, err := a2.ImportKuma(kumaJSON(t), "alice", KumaOptions{}); err != nil {
		t.Fatalf("import after reconciliation: %v", err)
	}
	if !a2.secrets.Has("kuma_tg_ops_token") || a2.secrets.Has("kuma_tg_ops_token_2") {
		t.Fatal("secret renamed instead of imported under its own name")
	}
}

// A crash after the configuration commit but before the accounts: the
// journal stands across a restart, an unrelated import is refused
// with the reason, and re-importing the same file completes the
// accounts and clears the journal.
func TestImportCrashAfterCommitCompletedByReimport(t *testing.T) {
	a, _, _, dir := newApp(t, testConfig)
	data := kumaDB(t)
	if _, _, _, err := a.ImportKuma(data, "alice", KumaOptions{}); err != nil {
		t.Fatal(err)
	}
	// Rewind to the crash moment: configuration in, accounts not.
	for _, name := range []string{"kumaone", "kumatwo"} {
		id, err := a.store.UserID(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.store.DeleteUser(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.store.BeginImportJournal(store.ImportJournal{
		Phase: "committed", PreSerial: a.Config().Serial, PreHash: a.Config().SHA,
		Users: []string{"kumaone", "kumatwo"},
	}); err != nil {
		t.Fatal(err)
	}
	a.Store().Close()

	a2, err := New(Options{DataDir: dir, Probe: (&fakeProbes{fail: map[string]bool{}}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Store().Close()
	if !journalStands(t, a2) {
		t.Fatal("committed journal was dropped at startup")
	}
	if _, _, _, err := a2.ImportKuma(kumaJSON(t), "alice", KumaOptions{}); err == nil {
		t.Fatal("an unrelated import was allowed over an incomplete one")
	}
	if _, _, notes, err := a2.ImportKuma(data, "alice", KumaOptions{}); err != nil {
		t.Fatalf("completing re-import: %v (%v)", err, notes)
	}
	for _, name := range []string{"kumaone", "kumatwo"} {
		if _, err := a2.store.UserID(name); err != nil {
			t.Fatalf("account %s not completed: %v", name, err)
		}
	}
	if journalStands(t, a2) {
		t.Fatal("journal not cleared after completion")
	}
}
