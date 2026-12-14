package app

import (
	"errors"
	"fmt"
	"sort"

	"github.com/githubflyideas/unagikuma/internal/store"
)

// An import crosses three stores that share no transaction: secrets,
// the configuration file, then accounts and push tokens. The journal
// (store.ImportJournal) is written before the first secret and cleared
// after the last account, so a crash in between is reconciled instead
// of leaving orphan secrets that block re-import or monitors whose
// accounts never arrived:
//
//   - crash before the configuration commit: the planned secrets are
//     orphans (nothing references them) and are removed;
//   - crash after the commit: the monitors stay, the journal stays,
//     and re-importing the same file completes the accounts — the
//     secret guard recognises the journal's own secrets instead of
//     refusing or renaming them.
//
// importHook is a fault-injection point for tests: returning an error
// at a stage fails the import there, as a disk-full or store error
// would. Stages: "secret" (before each secret), "user" (before each
// account), "grant" (before the manager grant).
var importHook func(stage string) error

func importFailpoint(stage string) error {
	if importHook == nil {
		return nil
	}
	return importHook(stage)
}

// journalSecrets names the secrets the standing journal planned, so
// conversion treats them as this import's own rather than collisions.
func (a *App) journalSecrets() map[string]bool {
	j, ok, err := a.store.ImportJournal()
	if err != nil || !ok {
		return nil
	}
	out := make(map[string]bool, len(j.Secrets))
	for _, n := range j.Secrets {
		out[n] = true
	}
	return out
}

// importCommitted says whether the journal's configuration commit
// landed: the phase says so, or the configuration no longer matches
// the hash the import started from (the crash came between the commit
// and the phase update).
func (a *App) importCommitted(j store.ImportJournal) bool {
	if j.Phase == "committed" {
		return true
	}
	if j.Local {
		return shaOf([]byte(a.SiteLocal())) != j.PreHash
	}
	return a.Config().SHA != j.PreHash
}

// reconcileImportJournalStep is the startup form: a reconciliation
// failure is logged and retried at the next start or import, never a
// reason to refuse to run.
func (a *App) reconcileImportJournalStep() error {
	if err := a.reconcileImportJournal(); err != nil {
		a.log.Error("import journal reconciliation", "err", err)
	}
	return nil
}

// reconcileImportJournal settles a journal left by a crashed import.
// It runs at startup and before a new import. A pre-commit journal is
// undone (orphan secrets removed, journal cleared); a committed one
// is narrowed to the accounts still missing and surfaced — re-import
// of the same file completes it, and the journal clears itself once
// every planned account exists.
func (a *App) reconcileImportJournal() error {
	j, ok, err := a.store.ImportJournal()
	if err != nil || !ok {
		return err
	}
	if !a.importCommitted(j) {
		var errs []error
		for _, n := range j.Secrets {
			if a.secrets.Has(n) {
				if err := a.secrets.Delete(n); err != nil {
					errs = append(errs, fmt.Errorf("removing orphan secret %s: %w", n, err))
				}
			}
		}
		if len(errs) > 0 {
			return errors.Join(errs...) // journal stands; the next start retries
		}
		a.log.Warn("an import was interrupted before its configuration was saved; its secrets were removed — import the file again",
			"secrets", len(j.Secrets))
		return a.store.ClearImportJournal()
	}
	var missing []string
	for _, name := range j.Users {
		if _, err := a.store.UserID(name); err != nil {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		a.log.Warn("an import was interrupted after its configuration was saved; its accounts are all present, but push URLs may not have been kept — re-importing the same file is safe")
		return a.store.ClearImportJournal()
	}
	a.log.Error("an import was interrupted after its configuration was saved; re-import the same file to create the missing accounts",
		"missing_accounts", missing)
	return a.store.SetImportPhase("committed", missing)
}

// beginImportJournal records the import before its first secret. A
// standing committed journal may only be taken over by an import that
// shares a secret or an account with it — the same file completing
// itself; anything else is refused with the reason, so the incomplete
// import is never silently forgotten.
func (a *App) beginImportJournal(local bool, secretNames, userNames []string) error {
	if j, ok, err := a.store.ImportJournal(); err != nil {
		return err
	} else if ok {
		own := a.journalSecrets()
		shared := false
		for _, n := range secretNames {
			shared = shared || own[n]
		}
		for _, u := range userNames {
			for _, m := range j.Users {
				shared = shared || u == m
			}
		}
		if !shared {
			return fmt.Errorf("an earlier import was interrupted after its configuration was saved and accounts %v are still missing; re-import that file to finish it first", j.Users)
		}
		if err := a.store.ClearImportJournal(); err != nil {
			return err
		}
	}
	preHash := a.Config().SHA
	if local {
		preHash = shaOf([]byte(a.SiteLocal()))
	}
	sort.Strings(secretNames)
	sort.Strings(userNames)
	return a.store.BeginImportJournal(store.ImportJournal{
		Phase: "started", PreSerial: a.Config().Serial, PreHash: preHash,
		Local: local, Secrets: secretNames, Users: userNames,
	})
}

// undoImportSecrets removes the secrets this import stored, reporting
// every failure instead of dropping it: a secret that could not be
// removed is named, so it can be deleted by hand and does not silently
// block the next import.
func (a *App) undoImportSecrets(stored []string) error {
	var errs []error
	for _, n := range stored {
		if err := a.secrets.Delete(n); err != nil {
			errs = append(errs, fmt.Errorf("secret %s could not be removed: %w", n, err))
		}
	}
	return errors.Join(errs...)
}

// rollbackImport undoes a committed import whose later stage failed
// hard: the configuration returns to the pre-import serial (shared
// configuration only — a site-local import has no snapshot, so its
// records stay and the error says so), accounts this import created
// are removed, and its secrets go last, once nothing references them.
func (a *App) rollbackImport(preSerial uint32, local bool, createdUsers []string, stored []string) error {
	var errs []error
	if !local && preSerial != 0 {
		if _, err := a.Rollback(preSerial, "import", nil); err != nil {
			errs = append(errs, fmt.Errorf("rolling the configuration back to revision %d: %w", preSerial, err))
		}
	}
	for _, name := range createdUsers {
		if id, err := a.store.UserID(name); err == nil {
			if err := a.store.DeleteUser(id); err != nil {
				errs = append(errs, fmt.Errorf("removing account %s: %w", name, err))
			}
		}
	}
	if err := a.undoImportSecrets(stored); err != nil {
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		errs = append(errs, a.store.ClearImportJournal())
	}
	return errors.Join(errs...)
}
