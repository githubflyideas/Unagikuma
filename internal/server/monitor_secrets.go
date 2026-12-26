package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// typedSecret is a credential typed into the monitor form, and the secret
// it is going to be stored as.
type typedSecret struct {
	opt   int // its place in the record's options
	name  string
	value string
}

// monitorCredential reports an option whose value is a credential when it
// is written out: a proxy only when it names a user.
func monitorCredential(k, v string) bool {
	if v == "" || v == "***" || strings.Contains(v, "${") || !secretOpt(k) {
		return false
	}
	if k == "proxy" {
		u, err := url.Parse(v)
		return err == nil && u.User != nil
	}
	return true
}

// typedSecrets finds the credentials an administrator typed into a
// monitor, and names the secret for each: mon_<monitor>_<option>, or the
// next free name when something else uses that one. old is the monitor
// being edited (its own secrets are replaced, not duplicated). A monitor of
// this site's own configuration has its installation in the name: the
// master's secrets are copied to every machine, and a monitor of the same
// name there must not replace this one's password.
func (s *Server) typedSecrets(spec config.RecordSpec, old string) []typedSecret {
	var out []typedSecret
	site := ""
	if old != "" && s.isSiteLocal(old) {
		if epoch, err := s.app.Store().DBEpoch(); err == nil && len(epoch) >= 8 {
			site = "_" + epoch[:8]
		}
	}
	for i, o := range spec.Opts {
		if !monitorCredential(o.Key, o.Value) {
			continue
		}
		base := "mon_" + spec.Name + "_" + strings.NewReplacer("-", "_", ".", "_").Replace(o.Key) + site
		if !config.ValidName(base) {
			sum := sha256.Sum256([]byte(base))
			base = "mon_" + hex.EncodeToString(sum[:12])
		}
		name := base
		for n := 2; !s.secretFree(name, old); n++ {
			name = base + "_" + strconv.Itoa(n)
		}
		out = append(out, typedSecret{i, name, o.Value})
	}
	return out
}

// secretFree reports whether a monitor may keep its credential under
// name: nothing has it yet, or only that monitor uses it.
func (s *Server) secretFree(name, monitor string) bool {
	if !s.app.SecretStore().Has(name) {
		return true
	}
	users := s.secretUsers(name)
	return monitor != "" && len(users) == 1 && users[0] == monitor
}

// saveWithSecrets saves a monitor whose credentials were typed into the
// form: they are stored encrypted, and the record refers to them. save
// writes the given record. The record is tried first with the values in
// place, so a refused save stores nothing; should save still fail, the
// store is put back as it was.
func (s *Server) saveWithSecrets(r *http.Request, req recordReq, spec config.RecordSpec, old string, save func(config.RecordSpec) error) error {
	if !req.EncryptCredentials || readOnly(r) {
		return save(spec) // as written; the secret store is the administrators'
	}
	spec.Target, spec.Opts = loginToOption(spec.Type, spec.Target, spec.Opts)
	typed := s.typedSecrets(spec, old)
	if len(typed) == 0 {
		return save(spec)
	}
	if err := s.tryRecord(spec, old); err != nil {
		return err
	}
	spec.Opts = slices.Clone(spec.Opts)
	type was struct {
		name, value string
		had         bool
	}
	var before []was
	undo := func() {
		for _, b := range before {
			var err error
			if b.had {
				err = s.app.SecretStore().Put(b.name, b.value, nil)
			} else {
				err = s.app.SecretStore().Delete(b.name)
			}
			if err != nil {
				s.log.Warn("a monitor was not saved, and its credential could not be put back", "secret", b.name, "err", err)
			}
		}
	}
	replaced := false
	for _, x := range typed {
		v, err := s.app.SecretStore().Get(x.name)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			undo()
			return err
		}
		had := err == nil
		if err := s.app.SecretStore().Put(x.name, x.value, nil); err != nil {
			undo()
			return err
		}
		before = append(before, was{x.name, v, had})
		replaced = replaced || had
		spec.Opts[x.opt].Value = "${secret:" + x.name + "}"
	}
	if err := save(spec); err != nil {
		undo()
		return err
	}
	if replaced {
		s.app.Reapply() // the record may read as before: checks take the new value now
	}
	return nil
}

// tryRecord validates the configuration as it would be with spec in it,
// in memory only.
func (s *Server) tryRecord(spec config.RecordSpec, old string) error {
	text := s.app.Config().Text
	local := old != "" && s.isSiteLocal(old)
	if local {
		return nil // the site's own zone validates before it writes
	}
	f, diags := config.Parse("monitors.conf", []byte(text))
	if config.HasErrors(diags) {
		return nil // reported by the save itself
	}
	spec.Opts = slices.Clone(spec.Opts) // the caller's stays as it was
	for i, o := range spec.Opts {       // a record is one line
		spec.Opts[i].Value = strings.ReplaceAll(o.Value, "\n", `\n`)
	}
	if old != "" && old != spec.Name {
		if err := f.RenameRecord(old, spec.Name); err != nil {
			return err
		}
	}
	if err := f.UpsertRecord(spec); err != nil {
		return err
	}
	if _, diags := s.app.ValidateConfig(f.Bytes()); config.HasErrors(diags) {
		return &app.InvalidError{Diags: diags}
	}
	return nil
}
