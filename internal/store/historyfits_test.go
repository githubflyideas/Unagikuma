package store

import (
	"os"
	"path/filepath"
	"testing"
)

// coreWith makes a core.db holding the given monitors (id → created_at).
func coreWith(t *testing.T, monitors [][2]int64) string {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range monitors {
		if _, err := s.core.Exec(`INSERT INTO monitors(id, name, created_at) VALUES(?, ?, ?)`, m[0], "m", m[1]); err != nil {
			t.Fatal(err)
		}
		if _, err := s.core.Exec(`UPDATE monitors SET retired_at = 1 WHERE id = ?`, m[0]); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "core.db")
}

// The history fits a restored core.db when every monitor the current one
// has ever had is there under the same id and creation time: an older
// backup of this server. Monitors added since, or another server's backup,
// would put the history under other monitors.
func TestHistoryFits(t *testing.T) {
	cur := coreWith(t, [][2]int64{{1, 100}, {2, 200}})
	for name, c := range map[string]struct {
		restored [][2]int64
		want     bool
	}{
		"same monitors":       {[][2]int64{{1, 100}, {2, 200}}, true},
		"backup has more":     {[][2]int64{{1, 100}, {2, 200}, {3, 300}}, true},
		"monitor added since": {[][2]int64{{1, 100}}, false},
		"another server":      {[][2]int64{{1, 999}, {2, 200}}, false},
		"empty backup":        {nil, false},
	} {
		if got := HistoryFits(cur, coreWith(t, c.restored)); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// No current monitors: nothing to misplace.
	if !HistoryFits(coreWith(t, nil), coreWith(t, [][2]int64{{1, 1}})) {
		t.Error("an empty current core.db does not fit")
	}
	// What cannot be read does not fit.
	junk := filepath.Join(t.TempDir(), "core.db")
	os.WriteFile(junk, []byte("not a database"), 0o600)
	if HistoryFits(cur, junk) || HistoryFits(junk, cur) || HistoryFits(cur, filepath.Join(t.TempDir(), "missing.db")) {
		t.Error("an unreadable core.db fits")
	}
}
