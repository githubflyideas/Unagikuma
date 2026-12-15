package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/importer"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// KumaOptions say where an Uptime Kuma import goes and who runs it.
type KumaOptions struct {
	// Area is the $SCOPE section for the monitors ("" = global).
	Area string
	// Role is given to Uptime Kuma's accounts (default operator). With an
	// Area, operators and viewers are limited to it.
	Role string
	// Manager is an existing account put in charge of Area: a viewer
	// becomes an operator of it, a limited operator gains it.
	Manager string
	// Source is the tool the data comes from: "" (Uptime Kuma) or
	// "nagios" (object configuration).
	Source string
	// ContentType distinguishes browser multipart uploads from raw object text.
	ContentType string
	// Local puts the monitors in this site's own zone instead of the
	// shared configuration: the only choice on a node of a cluster, which
	// cannot change the shared configuration.
	Local bool
}

// convert turns the data into records according to its source.
func (a *App) convert(data []byte, o KumaOptions) (*importer.Result, error) {
	own := a.journalSecrets()
	opts := importer.Options{Area: o.Area, File: "upload", Existing: a.Config().File,
		// The standing journal's secrets are this import's own (a
		// re-import completing a crashed one), not collisions to rename.
		SecretExists: func(name string) bool { return !own[name] && a.secrets.Has(name) },
		UserExists:   func(name string) bool { _, err := a.store.UserID(name); return err == nil }}
	// An import is held to the same limit as any other addition: in a
	// single installation the total, in a cluster the shared
	// configuration's, or this site's own zone's when it goes there.
	st := a.License().State()
	cfg := a.EffectiveConfig()
	opts.TotalNow, opts.TotalLimit = a.MonitorCount(cfg), LimitFor(st, cfg)
	if o.Local && IsCluster(cfg) {
		opts.TotalNow, opts.TotalLimit = a.localMonitorCount(cfg, a.appliedSiteLocal()), SiteLimit(st)
	}
	switch o.Source {
	case "nagios":
		return importer.NagiosUpload(data, o.ContentType, a.Config().Config, opts)
	case "gatus":
		return importer.Gatus(data, a.Config().Config, opts)
	case "checkmate":
		return importer.Checkmate(data, a.Config().Config, opts)
	case "unagikuma":
		return importer.Unagikuma(data, a.Config().Config, opts)
	case "", "kuma":
		return importer.Kuma(data, a.Config().Config, opts)
	default:
		return nil, fmt.Errorf("unknown import source")
	}
}

// UserNote is what happened to one account during an import.
type UserNote struct {
	Username string `json:"username"`
	Result   string `json:"result"` // created | exists | inactive | bad_hash | manager
}

// PreviewKuma converts an Uptime Kuma database or backup without changing
// anything.
func (a *App) PreviewKuma(data []byte, o KumaOptions) (*importer.Result, error) {
	return a.convert(data, o)
}

// ImportKuma adds an Uptime Kuma database's or backup's monitors, channels,
// policies and accounts. Credentials are stored as secrets first (the
// records refer to them); they are removed again if the records are
// refused.
func (a *App) ImportKuma(data []byte, author string, o KumaOptions) (ConfigState, *importer.Result, []UserNote, error) {
	if o.Local {
		o.Area = "" // this site's zone has no areas: it all runs here
	} else if err := a.editable(); err != nil {
		return a.Config(), nil, nil, err // said before anything is stored
	}
	if o.Role == "" {
		o.Role = store.RoleOperator
	}
	if !store.ValidRole(o.Role) {
		return ConfigState{}, nil, nil, fmt.Errorf("unknown role %q", o.Role)
	}
	var mgrID int64
	if o.Manager != "" {
		id, err := a.store.UserID(o.Manager)
		if err != nil {
			return ConfigState{}, nil, nil, fmt.Errorf("user %s not found", o.Manager)
		}
		mgrID = id
	}
	// Settle a crashed import first: its orphan secrets go, a committed
	// one's missing accounts stay on record for this import to complete.
	if err := a.reconcileImportJournal(); err != nil {
		return ConfigState{}, nil, nil, err
	}
	res, err := a.convert(data, o)
	if err != nil {
		return ConfigState{}, nil, nil, err
	}
	if o.Source == "nagios" && res.Blocked {
		return ConfigState{}, nil, nil, errors.New("no Nagios records to import; check the preview and include the referenced object files")
	}
	if err := res.ActivationError(); err != nil {
		return ConfigState{}, nil, nil, err
	}
	if (o.Source == "gatus" || o.Source == "checkmate") && o.Manager != "" {
		return ConfigState{}, nil, nil, fmt.Errorf("account grants are not supported for this import source")
	}
	from := res.Source
	if o.Source == "nagios" {
		from = "Nagios"
	}
	if o.Source == "unagikuma" {
		from = "Unagikuma"
	}
	// The journal goes down before the first secret: from here to the
	// last account, a crash is reconciled at the next start (see
	// import_journal.go) instead of leaving half an import behind.
	secretNames := make([]string, 0, len(res.Secrets))
	for name := range res.Secrets {
		secretNames = append(secretNames, name)
	}
	var userNames []string
	for _, u := range res.Users {
		if u.Active {
			userNames = append(userNames, u.Username)
		}
	}
	preSerial := a.Config().Serial
	if err := a.beginImportJournal(o.Local, secretNames, userNames); err != nil {
		return ConfigState{}, nil, nil, err
	}
	own := a.journalSecrets()
	var stored []string
	// undo removes this import's secrets and the journal, joining any
	// failure onto the error that caused it.
	undo := func(err error) error {
		return errors.Join(err, a.undoImportSecrets(stored), a.store.ClearImportJournal())
	}
	for name, value := range res.Secrets {
		if a.secrets.Has(name) && !own[name] {
			return ConfigState{}, nil, nil, undo(fmt.Errorf("secret %s already exists; was this backup imported before?", name))
		}
		if err := importFailpoint("secret"); err != nil {
			return ConfigState{}, nil, nil, undo(err)
		}
		existed := a.secrets.Has(name) // a completing re-import's own secret: undo must not delete what the configuration already references
		if err := a.secrets.Put(name, value, nil); err != nil {
			return ConfigState{}, nil, nil, undo(err)
		}
		if !existed {
			stored = append(stored, name)
		}
	}
	st := a.Config()
	if len(res.Records) > 0 && o.Local {
		if err := a.importSiteLocal(res, author); err != nil {
			return st, res, nil, undo(err)
		}
	} else if len(res.Records) > 0 {
		st, err = a.editConfigImport(author, fmt.Sprintf("import from %s: %d monitors, %d channels", from, res.Monitors, res.Channels),
			func(f *config.File) error { return f.AppendBlock(res.Render(f.EndArea())) })
		if err != nil {
			return st, res, nil, undo(err)
		}
	}
	if err := a.store.SetImportPhase("committed", nil); err != nil {
		// The configuration is in; reconciliation recognises the commit
		// by hash even with the phase still "started", so this is a
		// warning, not a reason to undo a landed import.
		a.log.Warn("import journal phase", "err", err)
	}
	// Accounts once the section exists. Expected refusals (exists,
	// quota, unsupported hash) are notes; a store failure mid-way is
	// hard: the whole import rolls back rather than half-landing.
	var areas []string
	if o.Area != "" && o.Role != store.RoleAdmin {
		areas = []string{o.Area}
	}
	var notes []UserNote
	var created []string
	hardFail := func(err error) (ConfigState, *importer.Result, []UserNote, error) {
		if rb := a.rollbackImport(preSerial, o.Local, created, stored); rb != nil {
			err = errors.Join(err, fmt.Errorf("rolling the import back: %w", rb))
		}
		return a.Config(), res, notes, err
	}
	for _, u := range res.Users {
		n := UserNote{Username: u.Username, Result: "created"}
		switch {
		case !u.Active:
			n.Result = "inactive" // disabled in Uptime Kuma: not carried over
		case a.AllowAdd("users") != nil:
			n.Result = "quota"
		case !store.ValidHash(u.Hash):
			n.Result = "bad_hash"
		default:
			if err := importFailpoint("user"); err != nil {
				return hardFail(err)
			}
			if _, err := a.store.CreateUserHash(u.Username, u.Hash, o.Role, areas); err != nil {
				if r := resultOf(err); r != "bad_hash" {
					n.Result = r
				} else {
					return hardFail(err)
				}
			} else {
				created = append(created, u.Username)
			}
		}
		notes = append(notes, n)
	}
	// Uptime Kuma push URLs keep working.
	for name, tok := range res.PushTokens {
		if err := a.store.SetPushToken(name, tok); err != nil {
			res.Notes = append(res.Notes, "The push URL of "+name+" could not be kept ("+err.Error()+"); use the new one shown on the monitor.")
		}
	}
	if mgrID != 0 && o.Area != "" {
		if err := importFailpoint("grant"); err != nil {
			return hardFail(err)
		}
		if err := a.grantArea(mgrID, o.Area); err != nil {
			return hardFail(err)
		}
		notes = append(notes, UserNote{Username: o.Manager, Result: "manager"})
	}
	if err := a.store.ClearImportJournal(); err != nil {
		a.log.Warn("import journal clear", "err", err)
	}
	return st, res, notes, nil
}

func resultOf(err error) string {
	var lim *store.UserLimitError
	if errors.As(err, &lim) {
		return "quota"
	}
	if errors.Is(err, store.ErrUserExists) {
		return "exists"
	}
	return "bad_hash"
}

// grantArea puts a user in charge of a section: unrestricted operators
// and administrators already are.
func (a *App) grantArea(id int64, area string) error {
	users, err := a.store.Users()
	if err != nil {
		return err
	}
	for _, u := range users {
		if u.ID != id {
			continue
		}
		switch {
		case u.Role == store.RoleAdmin, u.Role == store.RoleOperator && len(u.Areas) == 0:
			return nil
		case u.Role == store.RoleViewer:
			return a.store.SetRole(id, store.RoleOperator, []string{area})
		}
		for _, x := range u.Areas {
			if x == area {
				return nil
			}
		}
		return a.store.SetRole(id, store.RoleOperator, append(u.Areas, area))
	}
	return store.ErrNotFound
}

// importSiteLocal appends an import's records to this site's own zone. The
// import ceiling already held the count, so the everyday limit does not
// refuse it here.
func (a *App) importSiteLocal(res *importer.Result, author string) error {
	cur := a.SiteLocal()
	if strings.TrimSpace(cur) == "" {
		cur = "$FILE revision=1\n"
	}
	f, diags := config.Parse(a.siteLocalPath(), []byte(withFileHeader(cur)))
	if config.HasErrors(diags) {
		return errors.New("this site's own configuration has errors; fix it before importing into it")
	}
	if err := f.AppendBlock(res.Render(f.EndArea())); err != nil {
		return err
	}
	_, diags, err := a.setSiteLocal(string(f.Bytes()), author)
	if err != nil && len(diags) > 0 {
		return &InvalidError{Diags: diags}
	}
	return err
}
