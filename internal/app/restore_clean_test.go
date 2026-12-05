package app

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// A backup is taken from a running server, so its database says the
// server never shut down. The first start after a restore is not a crash.
func TestRestoreIsNotAnAbnormalExit(t *testing.T) {
	for _, restored := range []bool{false, true} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "monitors.conf"), []byte(testConfig), 0o600)
		a, err := New(Options{DataDir: dir, Probe: (&fakeProbes{fail: map[string]bool{}}).run})
		if err != nil {
			t.Fatal(err)
		}
		a.Store().SetSetting("never_started", "")
		a.Store().Close()
		// As in a copy of a running server.
		db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "core.db"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE settings SET value='0' WHERE key='clean_shutdown'`); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if restored {
			os.WriteFile(filepath.Join(dir, ".db-epoch-reset"), []byte("x\n"), 0o600)
		}
		a, err = New(Options{DataDir: dir, Probe: (&fakeProbes{fail: map[string]bool{}}).run})
		if err != nil {
			t.Fatal(err)
		}
		if a.Store().FirstRun {
			t.Fatal("second start counted as the first")
		}
		if a.Store().PrevClean != restored {
			t.Errorf("restored=%v: PrevClean=%v", restored, a.Store().PrevClean)
		}
		a.Store().Close()
	}
}
