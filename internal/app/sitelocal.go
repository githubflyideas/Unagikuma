package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// The site-local zone: monitors, channels and policies that belong to this
// site only. It lives in its own file, is never sent to other nodes, never
// part of the master's state copy, and neither the master's sync, a join
// nor a promotion overwrites it. This node checks and alerts on it in every
// role: master, following replica, replica on its own, replaced master.

// SiteLocalFile is the zone's file name in the data directory. Its name
// matches monitors.conf so the two are recognised as the same format.
const SiteLocalFile = "local.monitors.conf"

// siteLocalPath is the zone's file.
func (a *App) siteLocalPath() string { return a.dataPath(SiteLocalFile) }

// SiteLocal returns the zone's text ("" when there is none).
func (a *App) SiteLocal() string {
	b, _ := os.ReadFile(a.siteLocalPath())
	return string(b)
}

// siteLocalAppliedKey keeps the text of the zone last applied: a zone
// that grows past the monitor limit is not applied, the last one runs on.
const siteLocalAppliedKey = "site_local.applied"

// appliedSiteLocal is the zone as last applied (nil when there is none).
func (a *App) appliedSiteLocal() *config.Config {
	v, _ := a.store.Setting(siteLocalAppliedKey)
	if v == "" {
		return nil
	}
	_, cfg, diags := config.Load(a.siteLocalPath(), []byte(v), a.validators())
	if config.HasErrors(diags) {
		return nil
	}
	return cfg
}

// siteLocalCapDiag refuses a zone that would grow past its limit and past
// what already runs. In a single installation the zone counts together
// with the shared configuration; in a cluster it has a limit of its own,
// judged here, at this site.
func (a *App) siteLocalCapDiag(next *config.Config) *config.Diagnostic {
	st := a.License().State()
	global := a.EffectiveConfig()
	limit, shared := MonitorLimit(st), CountMonitors(global, a.seeded)
	what := "monitors"
	if IsCluster(global) {
		limit, shared, what = SiteLimit(st), 0, "this site's own monitors"
	}
	if limit == 0 {
		return nil
	}
	was := shared + a.localMonitorCount(global, a.appliedSiteLocal())
	now := shared + a.localMonitorCount(global, next)
	if now <= limit || now <= was {
		return nil
	}
	msg := fmt.Sprintf("this site's own configuration would raise the number of %s to %d, past this installation's limit of %d; to register, please contact the author (Settings › Registration)", what, now, limit)
	if st.Registered {
		msg = fmt.Sprintf("this site's own configuration would raise the number of %s to %d, past this licence's limit of %d; for a larger limit, please contact the author (Settings › Registration)", what, now, limit)
	}
	return &config.Diagnostic{Pos: config.Pos{Line: 1, Col: 1}, Severity: config.SevError, Code: "monitor_limit", Msg: msg}
}

// loadSiteLocal parses the zone; nil when there is none or it has errors
// (they are logged, the rest of the configuration still applies). A zone
// changed by hand past the monitor limit is not applied: the last applied
// one runs on, and a banner says why.
func (a *App) loadSiteLocal() *config.Config {
	b, err := os.ReadFile(a.siteLocalPath())
	if err != nil || len(b) == 0 {
		_ = a.store.DeleteSetting(siteLocalAppliedKey)
		return nil
	}
	_, cfg, diags := config.Load(a.siteLocalPath(), b, a.validators())
	if config.HasErrors(diags) {
		a.log.Warn("the site-local configuration has errors; it is not applied", "file", a.siteLocalPath())
		return nil
	}
	applied, _ := a.store.Setting(siteLocalAppliedKey)
	if applied == string(b) {
		return cfg
	}
	if applied != "" { // the first zone seen (an upgrade) is the status quo
		if d := a.siteLocalCapDiag(cfg); d != nil {
			a.log.Warn("the site-local configuration grew past the monitor limit; the last applied one runs on", "file", a.siteLocalPath())
			a.cfg.setBanner(&Banner{Kind: "error", Code: "monitor_limit", Message: d.Msg, Diags: []config.Diagnostic{*d}})
			return a.appliedSiteLocal()
		}
	}
	_ = a.store.SetSetting(siteLocalAppliedKey, string(b))
	return cfg
}

// withFileHeader puts the $FILE line in front of a zone that has none: the
// zone is only edited here, so its revision needs no care, and asking a
// person to type a header first only gets in the way.
func withFileHeader(text string) string {
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, ";") {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(l), "$FILE") {
			return text
		}
		break
	}
	return "$FILE revision=1\n" + text
}

// SetSiteLocal validates and saves the zone ("" removes it), then applies.
// It returns the text as saved: a missing $FILE line is added.
func (a *App) SetSiteLocal(text, author string) (string, []config.Diagnostic, error) {
	return a.setSiteLocal(text, author)
}

func (a *App) setSiteLocal(text, author string) (string, []config.Diagnostic, error) {
	if strings.TrimSpace(text) == "" {
		text = ""
	} else {
		text = withFileHeader(text)
	}
	if text == "" {
		if err := os.Remove(a.siteLocalPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return text, nil, err
		}
	} else {
		_, next, diags := config.Load(a.siteLocalPath(), []byte(text), a.validators())
		if config.HasErrors(diags) {
			return text, diags, errors.New("the site-local configuration has errors")
		}
		if d := a.siteLocalCapDiag(next); d != nil {
			return text, []config.Diagnostic{*d}, errors.New(d.Msg)
		}
		if err := os.WriteFile(a.siteLocalPath()+".tmp", []byte(text), 0o600); err != nil {
			return text, nil, err
		}
		if err := os.Rename(a.siteLocalPath()+".tmp", a.siteLocalPath()); err != nil {
			return text, nil, err
		}
		// Checked above: it is what runs from now on.
		_ = a.store.SetSetting(siteLocalAppliedKey, text)
	}
	_ = a.store.Audit(store.AuditEntry{Actor: author, Action: "config.site_local", Target: "site-local"})
	a.Reapply()
	return text, nil, nil
}

// addSiteLocal adds the zone to what this node's engine runs. Names the
// cluster configuration already uses keep the cluster's definition.
func (a *App) addSiteLocal(ec *engine.Config, lc *config.Config) {
	if lc == nil {
		return
	}
	le := a.engineConfig(lc)
	taken := map[string]bool{}
	for _, m := range ec.Monitors {
		taken[m.Name] = true
	}
	mons := append([]engine.MonitorSpec(nil), ec.Monitors...)
	for _, m := range le.Monitors {
		if taken[m.Name] {
			a.log.Warn("a site-local monitor has the name of a cluster monitor; the cluster's is used", "monitor", m.Name)
			continue
		}
		m.Nodes = nil
		mons = append(mons, m)
	}
	ec.Monitors = mons
	ch := make(map[string]engine.ChannelSpec, len(ec.Channels)+len(le.Channels))
	for k, v := range ec.Channels {
		ch[k] = v
	}
	for k, v := range le.Channels {
		if _, ok := ch[k]; !ok {
			ch[k] = v
		}
	}
	ec.Channels = ch
	pol := make(map[string]engine.PolicySpec, len(ec.Policies)+len(le.Policies))
	for k, v := range ec.Policies {
		pol[k] = v
	}
	for k, v := range le.Policies {
		// The site's own policy wins over a built-in one without channels.
		if cur, ok := pol[k]; !ok || len(cur.Chain) == 0 {
			pol[k] = v
		}
	}
	ec.Policies = pol
}

// siteLocalDefs are the zone's monitors, for history ids.
func siteLocalDefs(lc *config.Config) []store.MonitorDef {
	if lc == nil {
		return nil
	}
	var out []store.MonitorDef
	for _, m := range lc.Monitors {
		out = append(out, store.MonitorDef{Name: m.Name, DefHash: m.DefHash})
	}
	return out
}

// ---- a site's own configuration in a cluster ----
//
// A node sends the master its own configuration's text when it changes,
// with its status. The master keeps it as a copy — never applied, never
// sent on — so that a site's own monitors survive the loss of its disk.
// The copy plays no part in any limit.

// localReport is this site's own configuration for the master.
func (a *App) localReport() (int, string, string) {
	text, _ := a.store.Setting(siteLocalAppliedKey)
	return a.localMonitorCount(a.EffectiveConfig(), a.appliedSiteLocal()), shaOf([]byte(text)), text
}

// onSiteLocalReport keeps a node's copy of its own configuration.
func (a *App) onSiteLocalReport(node string, _ int, _ string, text *string) {
	if text == nil {
		return
	}
	dir := a.dataPath("sites")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	path := filepath.Join(dir, safeFileName(node)+"."+SiteLocalFile)
	if err := os.WriteFile(path+".tmp", []byte(*text), 0o600); err == nil {
		_ = os.Rename(path+".tmp", path)
	}
}

// safeFileName keeps letters, digits, '-', '_' and '.' of a node's name.
func safeFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

// editSiteLocal applies a structured change to the site-local zone.
func (a *App) editSiteLocal(author string, change func(f *config.File) error) error {
	cur := a.SiteLocal()
	if strings.TrimSpace(cur) == "" {
		cur = "$FILE revision=1\n"
	}
	f, diags := config.Parse(a.siteLocalPath(), []byte(withFileHeader(cur)))
	if config.HasErrors(diags) {
		return errors.New("this site's own configuration has errors; fix it before changing it")
	}
	if err := change(f); err != nil {
		return err
	}
	_, diags, err := a.setSiteLocal(string(f.Bytes()), author)
	if err != nil && len(diags) > 0 {
		return &InvalidError{Diags: diags}
	}
	return err
}

// siteLocalRecord is a record of the site-local zone as written.
func (a *App) siteLocalRecord(name string) (config.Record, bool) {
	text := a.SiteLocal()
	if strings.TrimSpace(text) == "" {
		return config.Record{}, false
	}
	f, diags := config.Parse(a.siteLocalPath(), []byte(withFileHeader(text)))
	if config.HasErrors(diags) {
		return config.Record{}, false
	}
	return f.Record(name)
}

// SiteLocalMonitor is a monitor of the site-local zone, nil when the
// zone has none of that name.
func (a *App) SiteLocalMonitor(name string) *config.Monitor {
	lc := a.appliedSiteLocal()
	if lc == nil {
		return nil
	}
	return lc.FindMonitor(name)
}

// EditSiteLocalRecord upserts or deletes a site-local monitor record.
func (a *App) EditSiteLocalRecord(author string, spec *config.RecordSpec, deleteName string) error {
	return a.editSiteLocal(author, func(f *config.File) error {
		if deleteName != "" {
			if err := f.DeleteRecord(deleteName); err != nil {
				return err
			}
		}
		if spec != nil {
			return f.UpsertRecord(*spec)
		}
		return nil
	})
}

// SiteLocalAfter is this site's own configuration as it would be with a
// record put in (spec, nil for none) and another taken out (deleteName),
// without saving it: what an edit is judged on before it is written.
func (a *App) SiteLocalAfter(spec *config.RecordSpec, deleteName string) (*config.Config, error) {
	cur := a.SiteLocal()
	if strings.TrimSpace(cur) == "" {
		cur = "$FILE revision=1\n"
	}
	f, diags := config.Parse(a.siteLocalPath(), []byte(withFileHeader(cur)))
	if config.HasErrors(diags) {
		return nil, errors.New("this site's own configuration has errors; fix it before changing it")
	}
	if deleteName != "" {
		if err := f.DeleteRecord(deleteName); err != nil {
			return nil, err
		}
	}
	if spec != nil {
		if err := f.UpsertRecord(*spec); err != nil {
			return nil, err
		}
	}
	_, next, diags := config.Load(a.siteLocalPath(), f.Bytes(), a.validators())
	if config.HasErrors(diags) {
		return nil, &InvalidError{Diags: diags}
	}
	return next, nil
}

// SiteLocalConfig is this site's own configuration as it runs, nil when it
// has none.
func (a *App) SiteLocalConfig() *config.Config { return a.appliedSiteLocal() }
