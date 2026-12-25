package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// CopyControlFrom copies only authority-owned notification configuration.
// Incidents, ACKs, intents, delivery health, evidence and audit chains stay local.
// Promotion also transfers agent authentication hashes with configuration
// authority; ordinary replica refreshes do not. src is an immutable snapshot.
func (s *Store) CopyControlFrom(src *Store, changes bool) error {
	tables := []string{"people", "contacts"}
	if changes {
		tables = append(tables, "agent_tokens")
	}
	type snapshot struct {
		name string
		cols []string
		rows [][]any
	}
	var snapshots []snapshot
	for _, name := range tables {
		rows, err := src.core.Query("SELECT * FROM " + name)
		if err != nil {
			return err
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return err
		}
		snap := snapshot{name: name, cols: cols}
		for rows.Next() {
			values := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range values {
				ptrs[i] = &values[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return err
			}
			for i, v := range values {
				if b, ok := v.([]byte); ok {
					values[i] = string(b)
				}
			}
			snap.rows = append(snap.rows, values)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		snapshots = append(snapshots, snap)
	}
	tx, err := s.core.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// contacts references people; neither table references local incidents.
	for i := len(snapshots) - 1; i >= 0; i-- {
		if _, err := tx.Exec("DELETE FROM " + snapshots[i].name); err != nil {
			return err
		}
	}
	for _, snap := range snapshots {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(snap.cols)), ",")
		query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", snap.name, strings.Join(snap.cols, ","), placeholders)
		for _, row := range snap.rows {
			if _, err := tx.Exec(query, row...); err != nil {
				return err
			}
		}
	}
	// Offboarding must also revoke an existing local login; never copy passwords.
	if _, err := tx.Exec("UPDATE users SET disabled=1 WHERE username IN (SELECT username FROM people WHERE left_at>0 AND username!='')"); err != nil {
		return err
	}
	return tx.Commit()
}

// CopyStatusPages brings the announcements and the subscribers of the
// public status pages along when this server takes over: people who asked
// to be told about outages must not have to ask again. What this server has
// itself stays.
func (s *Store) CopyStatusPages(src *Store) error {
	copyRows := func(tx *sql.Tx, read, write string, n int) error {
		rows, err := src.core.Query(read)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v := make([]any, n)
			p := make([]any, n)
			for i := range v {
				p[i] = &v[i]
			}
			if err := rows.Scan(p...); err != nil {
				return err
			}
			if _, err := tx.Exec(write, v...); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.core.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := copyRows(tx, `SELECT page,email,token,created_at,confirmed_at FROM subscribers`,
		`INSERT OR IGNORE INTO subscribers(page,email,token,created_at,confirmed_at) VALUES(?,?,?,?,?)`, 5); err != nil {
		return err
	}
	if err := copyRows(tx, `SELECT title,body,severity,author,pinned,starts_at,ends_at,created_at,updated_at,resolved_at FROM announcements ORDER BY id`,
		`INSERT INTO announcements(title,body,severity,author,pinned,starts_at,ends_at,created_at,updated_at,resolved_at)
		SELECT ?1,?2,?3,?4,?5,?6,?7,?8,?9,?10 WHERE NOT EXISTS(SELECT 1 FROM announcements WHERE title=?1 AND created_at=?8)`, 10); err != nil {
		return err
	}
	return tx.Commit()
}
