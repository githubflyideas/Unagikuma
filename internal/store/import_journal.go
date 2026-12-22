package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// ImportJournal is the one in-flight configuration import, recorded
// before its first secret is stored and cleared after its last account
// and push token. Phase is "started" until the configuration commit
// lands, then "committed". PreSerial and PreHash describe the
// configuration the import started from, so reconciliation can tell
// whether the commit landed even when the crash came before the phase
// was updated. Secrets and Users name what the import planned to
// create: orphan secrets are removed, missing accounts are surfaced.
type ImportJournal struct {
	Phase     string
	PreSerial uint32
	PreHash   string
	Local     bool
	Secrets   []string
	Users     []string
}

// BeginImportJournal records an import about to store its first secret.
// It refuses while another journal stands: that import must be
// reconciled (or completed by re-importing the same file) first.
func (s *Store) BeginImportJournal(j ImportJournal) error {
	secrets, _ := json.Marshal(j.Secrets)
	users, _ := json.Marshal(j.Users)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.core.Exec(`INSERT INTO import_journal(id,phase,pre_serial,pre_hash,local,secrets,users,created_at)
		VALUES(1,?,?,?,?,?,?,?)`, j.Phase, j.PreSerial, j.PreHash, boolInt(j.Local),
		string(secrets), string(users), ms(s.now()))
	return err
}

// ImportJournal returns the standing journal, if any.
func (s *Store) ImportJournal() (ImportJournal, bool, error) {
	var j ImportJournal
	var local int
	var secrets, users string
	err := s.core.QueryRow(`SELECT phase,pre_serial,pre_hash,local,secrets,users FROM import_journal WHERE id=1`).
		Scan(&j.Phase, &j.PreSerial, &j.PreHash, &local, &secrets, &users)
	if errors.Is(err, sql.ErrNoRows) {
		return j, false, nil
	}
	if err != nil {
		return j, false, err
	}
	j.Local = local != 0
	_ = json.Unmarshal([]byte(secrets), &j.Secrets)
	_ = json.Unmarshal([]byte(users), &j.Users)
	return j, true, nil
}

// SetImportPhase moves the journal to a new phase, optionally narrowing
// the account list to the ones still missing.
func (s *Store) SetImportPhase(phase string, users []string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if users == nil {
		_, err := s.core.Exec(`UPDATE import_journal SET phase=? WHERE id=1`, phase)
		return err
	}
	b, _ := json.Marshal(users)
	_, err := s.core.Exec(`UPDATE import_journal SET phase=?,users=? WHERE id=1`, phase, string(b))
	return err
}

// ClearImportJournal removes the journal: the import finished, or
// reconciliation undid it.
func (s *Store) ClearImportJournal() error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.core.Exec(`DELETE FROM import_journal WHERE id=1`)
	return err
}
