package store

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// RotateDBEpoch is used only after a full runtime restore. Historical source
// identities stay unchanged; future observations and incidents use a new epoch.
func (s *Store) RotateDBEpoch(source string) error {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	old, err := s.DBEpoch()
	if err != nil {
		return err
	}
	s.seen.drop(source)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.core.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, table := range []string{"events", "decisions", "deliveries", "evidence", "acks"} {
		if _, err := tx.Exec("UPDATE "+table+" SET source_epoch=?,original_id=id WHERE site='' AND source_epoch=''", old); err != nil {
			return err
		}
	}
	if _, err := s.hist.Exec("UPDATE rounds SET source_epoch=?,original_id=rowid WHERE site='' AND source_epoch=''", old); err != nil {
		return err
	}
	epoch := hex.EncodeToString(b)
	for _, v := range [][2]string{{"db_epoch", epoch}, {"observation_seq", "0"}} {
		if _, err := tx.Exec("INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", v[0], v[1]); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM site_observations WHERE node=?", source); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("restore epoch: %w", err)
	}
	s.epoch.Store(&epoch)
	return nil
}
