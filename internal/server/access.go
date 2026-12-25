package server

import (
	"net/http"
	"path/filepath"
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
	secrets := secretMonitors(cur)
	for name, def := range secretMonitors(next) {
		if secrets[name] != def {
			return errSecretAdmin
		}
	}
	return nil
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
	// saved. Such records are the administrators' to add and change;
	// operators may still pause, acknowledge or delete them.
	if f, err := config.Parse("", text); err == nil {
		old := map[string]string{}
		if cf := s.app.Config().File; cf != nil {
			old = secretRecords(cf)
		}
		for name, etag := range secretRecords(f) {
			if old[name] != etag {
				return errSecretAdmin
			}
		}
		etags := f.RecordETags()
		for name, etag := range old {
			if now, ok := etags[name]; ok && now != etag {
				return errSecretAdmin // the reference was taken out, the rest changed with it
			}
		}
	}
	// The same for what a monitor takes from a $DEFAULT written above it:
	// a record without a secret of its own still sends one that a $DEFAULT
	// gives it, and a $DEFAULT can change where an administrator's check
	// sends its secret (proxy=, a header) without touching the record.
	was := secretMonitors(s.app.EffectiveConfig())
	for name, def := range secretMonitors(next) {
		if was[name] != def {
			return errSecretAdmin
		}
	}
	return nil
}

// secretMonitors maps every monitor whose effective definition (its own
// options and those of the $DEFAULT it is under) uses a secret or an
// environment variable, or runs an SQL query, to that definition.
func secretMonitors(cfg *config.Config) map[string]string {
	out := map[string]string{}
	if cfg == nil {
		return out
	}
	for _, m := range cfg.Monitors {
		uses := len(m.Refs) > 0 || usesSecret(m.Target)
		for _, v := range m.Opts {
			uses = uses || usesSecret(v)
		}
		for k, v := range m.Opts {
			uses = uses || (v != "" && (readsDatabase(m.Written, k) || readsDatabase(m.Type, k) || readsDatabase(m.Opts["proto"], k)))
		}
		if uses {
			out[m.Name] = m.DefHash // what is sent and where; timing and ownership are not
		}
	}
	return out
}

var errSecretAdmin = Errorf(http.StatusForbidden, CodeForbidden, "only administrators may add or change records that use ${secret:…} or ${env:…}, run an SQL query or send a message through a broker: they act with credentials the administrator saved")

// secretRecords maps every record that uses a secret or an environment
// variable, or runs an SQL query, to its entity tag.
func secretRecords(f *config.File) map[string]string {
	out := map[string]string{}
	for i := range f.Stmts {
		r, ok := config.StmtRecord(&f.Stmts[i])
		if !ok || r.Type == "SOA" {
			continue
		}
		uses := usesSecret(r.Target)
		for _, o := range r.Opts {
			uses = uses || usesSecret(o.Value)
			// A query runs with the monitor's database account, whatever
			// its owner may otherwise do there.
			uses = uses || readsDatabase(r.Type, o.Key) || readsDatabase(protoOf(r.Opts), o.Key)
		}
		if uses {
			out[r.Name] = f.RecordETag(r.Name)
		}
	}
	return out
}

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

// protoOf is the proto= of a TCP record.
func protoOf(opts []config.Opt) string {
	for _, o := range opts {
		if o.Key == "proto" {
			return o.Value
		}
	}
	return ""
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
