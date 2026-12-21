package store

import (
	"database/sql"
	"os"
)

// HistoryFits reports whether the history kept with the current core.db
// can stay beside the restored one: every monitor the current core.db has
// ever had (retired ones included) is in the restored core.db under the
// same id and creation time, as in an older backup of this server. History
// rows carry only the monitor id, so with anything else they would show
// under other monitors. A file that cannot be read does not fit.
func HistoryFits(currentCore, restoredCore string) bool {
	cur, ok := coreMonitorIDs(currentCore)
	if !ok {
		return false
	}
	restored, ok := coreMonitorIDs(restoredCore)
	if !ok {
		return false
	}
	for id, created := range cur {
		if c, ok := restored[id]; !ok || c != created {
			return false
		}
	}
	return true
}

func coreMonitorIDs(path string) (map[int64]int64, bool) {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(1000)")
	if err != nil {
		return nil, false
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id, created_at FROM monitors`)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	ids := map[int64]int64{}
	for rows.Next() {
		var id, created int64
		if err := rows.Scan(&id, &created); err != nil {
			return nil, false
		}
		ids[id] = created
	}
	return ids, rows.Err() == nil
}
