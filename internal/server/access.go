package server

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// Role rights: a viewer reads; an operator also acknowledges and edits
// monitors and maintenance; an admin does everything. An operator limited
// to some $SCOPE sections edits only what is written in them.
func roleScopes(role string) map[string]bool {
	switch role {
	case store.RoleViewer:
		return map[string]bool{"read": true}
	case store.RoleOperator:
		return map[string]bool{"read": true, "ack": true, "write": true}
	}
	return map[string]bool{"read": true, "ack": true, "write": true, "admin": true}
}

// restricted reports an account that may not change shared configuration:
// one limited to some sections, or one limited to some monitor groups.
func (ai *authInfo) restricted() bool { return len(ai.areas) > 0 || ai.group != nil }

// allowsArea reports whether the caller may change things in a section
// ("" is the global section).
func (ai *authInfo) allowsArea(area string) bool {
	if len(ai.areas) == 0 {
		return true
	}
	for _, a := range ai.areas {
		if a == area {
			return true
		}
	}
	return false
}

var errOutsideAreas = Errorf(http.StatusForbidden, CodeForbidden, "your account may only change monitors in its own sections")

// allowsMonitor reports whether the caller may change a monitor.
func (s *Server) allowsMonitor(ai *authInfo, name string) bool {
	if !ai.restricted() {
		return true
	}
	m := s.app.EffectiveConfig().FindMonitor(name)
	return m != nil && ai.allowsArea(m.Area) && (ai.group == nil || ai.group.writes(m.Group))
}

// allowsIncident reports whether the caller may act on an incident.
func (s *Server) allowsIncident(ai *authInfo, id int64) bool {
	if !ai.restricted() {
		return true
	}
	for _, inc := range s.app.Engine().OpenIncidents() {
		if inc.ID == id {
			return s.allowsMonitor(ai, inc.Monitor)
		}
	}
	return false
}

// global wraps handlers that change configuration shared by every
// section: section-limited accounts may not use them.
func global(f apiFunc) apiFunc {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if ai := authOf(r); ai != nil && ai.restricted() {
			return nil, Errorf(http.StatusForbidden, CodeForbidden, "your account is limited to some sections and cannot change shared configuration")
		}
		return f(w, r)
	}
}

// adminOnly wraps handlers that replace the whole configuration (channels,
// policies, maintenance, users' sections): only administrators use them. The
// text others read has passwords hidden, so it could not be saved back anyway.
func adminOnly(f apiFunc) apiFunc {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if ai := authOf(r); ai != nil && !ai.scopes["admin"] {
			return nil, Errorf(http.StatusForbidden, CodeForbidden, "only administrators may replace the whole configuration")
		}
		return f(w, r)
	}
}

// allowsMonitors reports whether the caller may change all of them.
func (s *Server) allowsMonitors(ai *authInfo, names []string) bool {
	for _, n := range names {
		if !s.allowsMonitor(ai, n) {
			return false
		}
	}
	return true
}

var errConfigAdmin = Errorf(http.StatusForbidden, CodeForbidden, "only administrators may read the configuration text: it holds passwords and tokens")

var errExecAdmin = Errorf(http.StatusForbidden, CodeForbidden, "only administrators may add or change EXEC, SERVICE and TAILSCALE checks: they run programs on the probe nodes")

var errLocalAdmin = Errorf(http.StatusForbidden, CodeForbidden, "only administrators may add or change a check aimed at this machine itself or a cloud metadata address, or lift the cloud-metadata guard")

// execDefs maps every EXEC monitor to what it runs and where.
func execDefs(cfg *config.Config) map[string]string {
	out := map[string]string{}
	for _, m := range cfg.Monitors {
		if config.RunsPrograms(m.Type) {
			out[m.Name] = strings.Join([]string{m.Type, m.Target, m.Opts["args"], m.Opts["address"], m.Opts["manager"], m.Opts["count"], m.Region, strings.Join(m.Nodes, ",")}, "\x00")
		}
		// An event handler runs a script on this server as well.
		if h := m.Opts["handler"]; h != "" {
			out[m.Name+"\x00handler"] = h
		}
	}
	return out
}

// siteLocalAllowed applies the rules of saveAllowed to an edit of this
// site's own configuration, which a monitor's form changes without the
// shared file: an operator may not make a record there run a program, aim
// at this machine itself or a cloud metadata address, use a secret, run a
// query or write into a broker, nor change one that does.
func siteLocalAllowed(ai *authInfo, cur, next *config.Config) error {
	if ai == nil || ai.scopes["admin"] {
		return nil
	}
	if cur == nil {
		cur = &config.Config{}
	}
	if next == nil {
		next = &config.Config{}
	}
	was := execDefs(cur)
	for name, def := range execDefs(next) {
		if was[name] != def {
			return errExecAdmin
		}
	}
	before := map[string]*config.Monitor{}
	for _, m := range cur.Monitors {
		before[m.Name] = m
	}
	for _, m := range next.Monitors {
		if !config.LocalGuarded(m) {
			continue
		}
		if old := before[m.Name]; old == nil || old.DefHash != m.DefHash ||
			strings.Join(old.Nodes, ",") != strings.Join(m.Nodes, ",") || old.Region != m.Region {
			return errLocalAdmin
		}
	}
	return secretsLocked(cur, next)
}

// saveAllowed lets only administrators add EXEC checks or change what
// one runs, add a check aimed at this machine itself or a cloud
// metadata address or change what such a check sends, and use records
// that act with a saved secret. Operators may still pause, acknowledge
// or delete those checks, and edit their title and timing. There is no
// per-monitor owner: a check already saved with the same definition is
// the administrator's aim, whoever edits its title; a new or changed
// definition is the saver's aim, and is judged by the saver's role.
func (s *Server) saveAllowed(ai *authInfo, text []byte) error {
	if ai == nil || ai.scopes["admin"] {
		return nil
	}
	// The same validation as saving: a text with errors is rejected there.
	next, diags := s.app.ValidateConfig(text)
	if next == nil || config.HasErrors(diags) {
		return nil
	}
	cur := execDefs(s.app.EffectiveConfig())
	for name, def := range execDefs(next) {
		if cur[name] != def {
			return errExecAdmin
		}
	}
	// A check aimed at this machine itself or at a cloud metadata
	// address, or one that lifts the metadata guard, is the
	// administrator's to add and to change: what it sends, and on which
	// nodes, is its definition. Checks aimed at the local network stay
	// the operator's work.
	before := map[string]*config.Monitor{}
	for _, m := range s.app.EffectiveConfig().Monitors {
		before[m.Name] = m
	}
	for _, m := range next.Monitors {
		if !config.LocalGuarded(m) {
			continue
		}
		if old := before[m.Name]; old == nil || old.DefHash != m.DefHash ||
			strings.Join(old.Nodes, ",") != strings.Join(m.Nodes, ",") || old.Region != m.Region {
			return errLocalAdmin
		}
	}
	// A record that uses a secret (or an environment variable) sends its
	// value wherever the record points: an operator who could add one, or
	// change where one points, could read any secret the administrator
	// saved. What such a record checks, and with what, is the
	// administrators' to add and change; its title, group, timing, limits
	// and alerts stay the operator's, as pausing and deleting do.
	if f, err := config.Parse("", text); err == nil {
		var old map[string]lockedCheck
		if cf := s.app.Config().File; cf != nil {
			old = lockedRecords(cf)
		}
		recs := lockedRecords(f)
		for _, m := range next.Monitors {
			delete(recs, m.Name) // judged below by what it does, however it is written
		}
		if err := locksHold(old, recs); err != nil {
			return err
		}
	}
	// A monitor also takes options from a $DEFAULT written above it: a
	// record without a secret of its own still sends one that a $DEFAULT
	// gives it, and a $DEFAULT can change where an administrator's check
	// sends its secret (proxy=, a header) without touching the record.
	return secretsLocked(s.app.EffectiveConfig(), next)
}

// lockedCheck is what a check does and sends, and whether that is the
// administrators' to say.
type lockedCheck struct {
	def   string
	admin bool
}

// openOpts are the options that change neither what a check sends nor to
// whom nor from where: how it is named, when it runs, how its number is
// judged and who is told.
var openOpts = map[string]bool{
	"title": true, "description": true, "tags": true, "group": true,
	"interval": true, "retry": true, "timeout": true, "attempts": true, "recover-attempts": true, "grace": true,
	"degraded": true, "warn": true, "crit": true, "for": true, "change": true, "compare": true, "min": true, "direction": true,
	"policy": true, "mute": true, "system-channel": true, "disabled": true, "parent": true,
}

// lockOf is the locked part of a check. An open option that uses a secret
// is locked as well: a title shows it.
func lockOf(typ, target, where string, opts map[string]string) lockedCheck {
	l := lockedCheck{admin: usesSecret(target)}
	parts := make([]string, 0, len(opts))
	for k, v := range opts {
		uses := usesSecret(v)
		l.admin = l.admin || uses || v != "" && (readsDatabase(typ, k) || readsDatabase(opts["proto"], k))
		if uses || !openOpts[k] {
			parts = append(parts, k+"="+v)
		}
	}
	slices.Sort(parts)
	l.def = strings.Join(append([]string{typ, target, where}, parts...), "\x00")
	return l
}

// locksHold refuses a change of a check that is the administrators', before
// the change or after it: a reference taken out changes the rest with it.
func locksHold(was, next map[string]lockedCheck) error {
	for name, n := range next {
		w, known := was[name]
		if n.admin && (!known || w.def != n.def) || known && w.admin && w.def != n.def {
			return errSecretAdmin
		}
	}
	return nil
}

// secretsLocked is locksHold for whole configurations: a monitor's own
// options and those of the $DEFAULT it is under.
func secretsLocked(cur, next *config.Config) error {
	locks := func(cfg *config.Config) map[string]lockedCheck {
		out := map[string]lockedCheck{}
		if cfg == nil {
			return out
		}
		for _, m := range cfg.Monitors {
			typ := m.Written
			if typ == "" {
				typ = m.Type
			}
			l := lockOf(typ, m.Target, m.Region+" "+strings.Join(m.Nodes, ","), m.Opts)
			l.admin = l.admin || len(m.Refs) > 0
			for k, v := range m.Opts {
				l.admin = l.admin || v != "" && readsDatabase(m.Type, k)
			}
			out[m.Name] = l
		}
		return out
	}
	return locksHold(locks(cur), locks(next))
}

// lockedRecords are the records of a file as they are written.
func lockedRecords(f *config.File) map[string]lockedCheck {
	out := map[string]lockedCheck{}
	for _, r := range f.Records() {
		if r.Type == "SOA" {
			continue
		}
		opts := map[string]string{}
		for _, o := range r.Opts {
			if v, twice := opts[o.Key]; twice {
				o.Value = v + "\x01" + o.Value
			}
			opts[o.Key] = o.Value
		}
		out[r.Name] = lockOf(r.Type, r.Target, "", opts)
	}
	return out
}

var errSecretAdmin = Errorf(http.StatusForbidden, CodeForbidden, "only administrators may add a record that uses ${secret:…} or ${env:…}, runs an SQL query or sends a message through a broker, or change what it checks and with what: it acts with credentials the administrator saved. Its title, group, timing, limits and alerts can be changed")

// readsDatabase reports whether an option makes a check read what a
// database holds (an SQL query, a count of a MongoDB collection), or write
// into a broker: what only an administrator may set.
func readsDatabase(typ, key string) bool {
	switch strings.ToUpper(typ) {
	case "POSTGRES", "MYSQL", "MSSQL", "ORACLE":
		return key == "query"
	case "MONGODB":
		return key == "collection" || key == "filter" || key == "command"
	case "AMQP", "KAFKA", "MQTT": // it writes a message into the service
		return key == "roundtrip" || key == "message"
	}
	return false
}

func usesSecret(s string) bool {
	return strings.Contains(s, "${secret:") || strings.Contains(s, "${env:")
}

// guardSave applies saveAllowed to a structured edit.
func (s *Server) guardSave(ai *authInfo, change func(*config.File) error) func(*config.File) error {
	return func(f *config.File) error {
		if err := change(f); err != nil {
			return err
		}
		return s.saveAllowed(ai, f.Bytes())
	}
}

// configPathFor is the configuration file as the caller may see it: the
// full path (which names the data directory) for an administrator, the
// file's base name for everyone else.
func (s *Server) configPathFor(r *http.Request) string {
	path := s.app.ConfigPath()
	if ai := authOf(r); ai != nil && ai.scopes["admin"] {
		return path
	}
	return filepath.Base(path)
}
