package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/addrcheck"
	"github.com/githubflyideas/unagikuma/internal/appprofile"
	"github.com/githubflyideas/unagikuma/internal/keywords"
	"github.com/githubflyideas/unagikuma/internal/schedule"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

// Options control validation.
type Options struct {
	// AllowEnv lists ${env:X} names allowed beyond the UNAGIKUMA_ prefix.
	AllowEnv []string
	// SecretKnown reports whether a secret exists (nil = don't check).
	SecretKnown func(name string) bool
	// ValidateMonitor checks type-specific options (the probe package).
	ValidateMonitor func(m *Monitor) error
	// ValidateTargets checks what all the monitors send one host together;
	// it returns an error for each monitor that takes its host over a limit
	// (nil for the rest), index for index.
	ValidateTargets func(ms []*Monitor) []error
	// ValidateChannel checks channel options (the notify package).
	ValidateChannel func(kind string, opts map[string]string) error
	// ChannelWarnings reports what is wrong with a channel's message
	// templates; the file still loads.
	ChannelWarnings func(kind string, opts map[string]string) []string
	// Location reads the times of maintenance windows (default local).
	Location *time.Location
}

// Change classes of option keys (hot reload decides what to reset).
// Names kept free for later versions, so a file written for one of them
// says it needs a newer release instead of failing as a syntax error.
var (
	reservedTypes      = map[string]bool{"SCHEDULE": true, "ROTA": true, "ROUTE": true, "TEMPLATE": true, "CHANGE": true, "PERSON": true}
	reservedDirectives = map[string]bool{"TIMEZONE": true, "HOLIDAYS": true}
)

// was= names the monitor's previous name: written by hand when renaming
// in the file, it carries the history over (and does nothing afterwards).
var metaOpts = map[string]bool{"title": true, "description": true, "tags": true, "group": true, "device": true, "handler": true, "was": true}
var paramOpts = map[string]bool{
	"interval": true, "retry": true, "timeout": true, "attempts": true, "recover-attempts": true,
	"degraded": true, "on-filtered": true,
	"scope": true, "policy": true, "disabled": true, "grace": true,
	"parent": true, "nodes": true, "share": true, "region": true, "mute": true, "system-channel": true,
}

// CommonOptions are the options every monitor takes, whatever its type.
func CommonOptions() []string {
	out := make([]string, 0, len(metaOpts)+len(paramOpts))
	for k := range metaOpts {
		out = append(out, k)
	}
	for k := range paramOpts {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var refRe = regexp.MustCompile(`\$\{(secret|env):([A-Za-z0-9_.-]+)\}`)

// secretKeys are option keys whose values are credentials.
var secretKeys = map[string]bool{"access-key-secret": true, "secret-key": true, "auth-token": true, "client-secret": true, "refresh-token": true, "token": true, "secret": true, "password": true, "community": true, "sendkey": true, "key": true, "apikey": true, "api-key": true, "routing-key": true, "auth": true, "auth-pass": true, "priv-pass": true}

// snmpAuthNames are the values of an SNMPv3 auth= option.
var snmpAuthNames = map[string]bool{"md5": true, "sha": true, "sha1": true, "sha256": true, "sha512": true}

// webhookKinds embed a credential in their URL.
var webhookKinds = map[string]bool{"feishu": true, "dingtalk": true, "wecom": true, "slack": true, "discord": true, "teams": true, "googlechat": true, "mattermost": true}

type builder struct {
	f     *File
	opt   Options
	cfg   *Config
	diags []Diagnostic
	names map[string]Pos
}

func (b *builder) errf(p Pos, code, format string, args ...any) {
	b.diags = append(b.diags, Diagnostic{Pos: p, Severity: SevError, Code: code, Msg: fmt.Sprintf(format, args...)})
}

// errorCount is how many errors have been found so far.
func (b *builder) errorCount() int {
	n := 0
	for _, d := range b.diags {
		if d.Severity == SevError {
			n++
		}
	}
	return n
}

func (b *builder) warnf(p Pos, code, format string, args ...any) {
	b.diags = append(b.diags, Diagnostic{Pos: p, Severity: SevWarning, Code: code, Msg: fmt.Sprintf(format, args...)})
}

// Config builds and validates the semantic model. The model is returned
// even when there are errors (for editors); callers must not apply a
// configuration with error diagnostics.
func (f *File) Config(opt Options) (*Config, []Diagnostic) {
	b := &builder{f: f, opt: opt, cfg: &Config{Tags: map[string]TagMeta{}, Dialect: keywords.DialectAuto}, names: map[string]Pos{}}
	b.build()
	sort.SliceStable(b.diags, func(i, j int) bool {
		if b.diags[i].Pos.Line != b.diags[j].Pos.Line {
			return b.diags[i].Pos.Line < b.diags[j].Pos.Line
		}
		return b.diags[i].Pos.Col < b.diags[j].Pos.Col
	})
	return b.cfg, b.diags
}

// Load parses and validates in one step.
func Load(path string, src []byte, opt Options) (*File, *Config, []Diagnostic) {
	f, diags := Parse(path, src)
	cfg, d2 := f.Config(opt)
	return f, cfg, append(diags, d2...)
}

func (b *builder) build() {
	st := &buildState{globalOnce: map[string]Pos{}, setOverrides: map[string]string{}, setPos: map[string]Pos{}}
	for i := range b.f.Stmts {
		s := &b.f.Stmts[i]
		switch {
		case len(s.Tokens) == 0:
		case s.isDirective():
			b.directive(st, s)
		default:
			b.record(st, s)
		}
	}
	if !st.soaSeen {
		b.errf(Pos{File: b.f.Path, Line: 1, Col: 1}, "missing_soa", "missing file header: start the file with $FILE revision=1")
	}
	ts, err := tunables.New(st.setOverrides)
	if err != nil {
		b.errf(Pos{File: b.f.Path, Line: 1, Col: 1}, "invalid_tunable", "%v", err)
	}
	b.cfg.Tunables = ts
	if err == nil {
		if k := "cluster.node-timeout"; ts.Duration(k) < b.peerFloor() {
			p, ok := st.setPos[k]
			if !ok {
				p = st.setPos["cluster.peer-interval"]
			}
			b.tooSoon(p, k, ts.Duration(k))
		}
	}
	for _, r := range st.later {
		if r.Type == "NODE" {
			b.node(r)
		} else {
			b.policyRec(r)
		}
	}
	for _, mr := range st.monitorRecs {
		b.monitor(mr.r, mr.defaults, mr.scope)
	}
	for _, r := range st.maintRecs {
		b.maint(r)
	}
	b.implicitPolicies()
	b.crossRefs()
}

// buildState is what reading the file statement by statement carries.
type buildState struct {
	soaSeen, recordSeen bool
	globalOnce          map[string]Pos
	defaults            []Opt
	setOverrides        map[string]string
	setPos              map[string]Pos
	monitorRecs         []monitorRec
	scope               *scopeDir
	later               []Record // NODE and POLICY: built once $SET is known
	maintRecs           []Record // MAINT: built once the monitors are known
}

func (b *builder) directive(st *buildState, s *Stmt) {
	d := s.directive()
	pos := s.Tokens[0].Pos
	// $VERSION may come first: it says how to read the rest.
	if !st.soaSeen && d.Name != "VERSION" && d.Name != "FILE" {
		b.errf(pos, "soa_first", "the file header ($FILE) must come first")
	}
	switch d.Name {
	case "FILE":
		if st.soaSeen {
			b.errf(pos, "duplicate_soa", "only one file header ($FILE or SOA) is allowed")
			return
		}
		if st.recordSeen {
			b.errf(pos, "soa_first", "the file header ($FILE) must come first")
		}
		st.soaSeen = true
		b.fileHeader(d)
	case "DIALECT":
		b.onceDirective(st, d, pos)
	case "SET":
		b.setDirective(st, d)
	case "TAG":
		b.tagDirective(d)
	case "DEFAULT":
		st.defaults = nil
		for _, t := range d.Args {
			k, v, ok := t.option()
			if !ok {
				b.errf(t.Pos, "syntax", "$DEFAULT expects key=value")
				continue
			}
			st.defaults = append(st.defaults, Opt{Key: k, Value: v, Pos: t.Pos})
		}
	case "SCOPE":
		st.scope = b.scopeDirective(d)
	case "VERSION":
		// The syntax version this file is written in; files without it
		// are version 1.
		if p, dup := st.globalOnce[d.Name]; dup {
			b.errf(pos, "duplicate_directive", "$%s already set at line %d", d.Name, p.Line)
			return
		}
		st.globalOnce[d.Name] = pos
		if len(d.Args) != 1 || d.Args[0].Text != "1" {
			b.errf(pos, "unsupported_version", "this release reads monitors.conf version 1; the file needs a newer unagikuma")
		}
	case "INCLUDE":
		b.errf(pos, "unsupported", "$INCLUDE is not supported yet")
	default:
		if reservedDirectives[d.Name] {
			b.errf(pos, "needs_newer", "$%s is reserved for a later version of unagikuma", d.Name)
			return
		}
		b.errf(pos, "unknown_directive", "unknown directive $%s", d.Name)
	}
}

// onceDirective reads $DIALECT, which is set once, before the
// first record.
func (b *builder) onceDirective(st *buildState, d Directive, pos Pos) {
	if p, dup := st.globalOnce[d.Name]; dup {
		b.errf(pos, "duplicate_directive", "$%s already set at line %d", d.Name, p.Line)
		return
	}
	st.globalOnce[d.Name] = pos
	if st.recordSeen {
		b.errf(pos, "directive_order", "$%s must come before the first record", d.Name)
	}
	if len(d.Args) != 1 {
		b.errf(pos, "syntax", "$%s takes exactly one value", d.Name)
		return
	}
	v := d.Args[0].Text
	dl, err := keywords.ParseDialect(v)
	if err != nil {
		b.errf(d.Args[0].Pos, "invalid_value", "%v", err)
	}
	b.cfg.Dialect = dl
}

func (b *builder) setDirective(st *buildState, d Directive) {
	for _, t := range d.Args {
		k, v, ok := t.option()
		if !ok {
			b.errf(t.Pos, "syntax", "$SET expects key=value")
			continue
		}
		if p, dup := st.setPos[k]; dup {
			b.errf(t.Pos, "duplicate_tunable", "%s already set at line %d", k, p.Line)
			continue
		}
		if why, ok := tunables.Retired[k]; ok {
			b.warnf(t.Pos, "retired_setting", "%s is no longer a setting and does nothing: %s", k, why)
			continue
		}
		if _, err := tunables.New(map[string]string{k: v}); err != nil {
			b.errf(t.Pos, "invalid_tunable", "%v", err)
			continue
		}
		st.setOverrides[k], st.setPos[k] = v, t.Pos
	}
}

func (b *builder) record(st *buildState, s *Stmt) {
	r, diag := s.record()
	if diag != nil {
		b.diags = append(b.diags, *diag)
		return
	}
	if r.Type == "SOA" {
		if st.soaSeen {
			b.errf(r.TypePos, "duplicate_soa", "only one file header ($FILE or SOA) is allowed")
			return
		}
		if st.recordSeen {
			b.errf(r.TypePos, "soa_first", "the file header must come first")
		}
		st.soaSeen = true
		b.soa(r)
		return
	}
	if !st.soaSeen && !st.recordSeen {
		b.errf(r.NamePos, "soa_first", "the file header ($FILE) must come first")
	}
	st.recordSeen = true
	if !b.recordName(r) {
		return
	}
	if r.Interval != "" && !IsMonitorType(r.Type) {
		b.warnf(r.Stmt.Tokens[1].Pos, "interval_ignored", "only monitors have an interval; %s ignores it", r.Type)
	}
	switch {
	case IsMonitorType(r.Type):
		st.monitorRecs = append(st.monitorRecs, monitorRec{r, append([]Opt(nil), st.defaults...), st.scope})
	case r.Type == "NODE", r.Type == "POLICY":
		st.later = append(st.later, r)
	case r.Type == "MAINT":
		st.maintRecs = append(st.maintRecs, r)
	default:
		b.otherRecord(r)
	}
}

// recordName checks a record's name and options before it is built.
func (b *builder) recordName(r Record) bool {
	if !ValidName(r.Name) {
		b.errf(r.NamePos, "invalid_name", "invalid name %q: letters, digits, '_', '.', '-'; must start with a letter or digit; at most 63 characters", r.Name)
		return false
	}
	if p, dup := b.names[r.Name]; dup {
		b.errf(r.NamePos, "duplicate_name", "name %q already used at line %d (names are unique across all record types)", r.Name, p.Line)
		return false
	}
	b.names[r.Name] = r.NamePos
	if o := dupKeys(r.Opts); o != nil {
		b.errf(o.Pos, "duplicate_option", "option %s given twice", o.Key)
		return false
	}
	return true
}

func (b *builder) otherRecord(r Record) {
	switch r.Type {
	case "CHANNEL":
		b.channel(r)
	case "STATUSPAGE":
		b.statusPage(r)
	case "PERIOD":
		b.period(r)
	case "TEAM":
		b.errf(r.TypePos, "removed", "TEAM records were removed: put monitors in a group with group= and assign that group to a user, or run a second installation")
	default:
		if reservedTypes[r.Type] {
			b.errf(r.TypePos, "needs_newer", "record type %s is reserved for a later version of unagikuma", r.Type)
			return
		}
		b.errf(r.TypePos, "unknown_type", "unknown record type %s", r.Type)
	}
}

type monitorRec struct {
	r        Record
	defaults []Opt
	scope    *scopeDir
}

// scopeDir is an active $SCOPE: the nodes (or regions) that run the
// records after it, and the policy they notify by default.
type scopeDir struct {
	spec   string   // as written, e.g. "region:north" or "bj,sh"
	nodes  []string // node names and region:NAME entries
	policy string
	pos    Pos
}

// scopeDirective parses "$SCOPE <nodes|region:NAME|*> [policy=NAME]".
// "*" (or no argument) returns to records checked by every node.
func (b *builder) scopeDirective(d Directive) *scopeDir {
	pos := d.Stmt.Tokens[0].Pos
	if len(d.Args) == 0 {
		return nil
	}
	sc := &scopeDir{spec: d.Args[0].Text, pos: d.Args[0].Pos}
	for _, t := range d.Args[1:] {
		k, v, ok := t.option()
		if !ok || k != "policy" {
			b.errf(t.Pos, "syntax", "$SCOPE takes nodes or region:NAME, then optionally policy=NAME")
			continue
		}
		sc.policy = v
	}
	if sc.spec == "*" {
		if sc.policy != "" {
			b.errf(pos, "syntax", "$SCOPE * cannot set a policy; it returns to the global section")
		}
		return nil
	}
	for _, n := range strings.Split(sc.spec, ",") {
		if n = strings.TrimSpace(n); n != "" {
			sc.nodes = append(sc.nodes, n)
		}
	}
	if len(sc.nodes) == 0 {
		// Before 3.7 a $SCOPE of nothing let every node check what follows,
		// and a file written then must still load: it does, as before, with
		// a warning that names the form to write instead.
		// Its policy= still applies, as it did.
		b.warnf(sc.pos, "empty_placement", "$SCOPE names no node, so every node checks what follows as before 3.7 (write $SCOPE * for the global section)")
	}
	return sc
}

// expandNodes turns node names and region:NAME entries into node names.
func (b *builder) expandNodes(entries []string, p Pos) []string {
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, e := range entries {
		region, ok := strings.CutPrefix(e, "region:")
		if !ok {
			add(e)
			continue
		}
		found := false
		for _, n := range b.cfg.Nodes {
			if n.Region == region {
				add(n.Name)
				found = true
			}
		}
		if !found {
			b.errf(p, "unknown_region", "no node is in region %q", region)
		}
	}
	return out
}

func dupKeys(opts []Opt) *Opt {
	seen := map[string]bool{}
	for i := range opts {
		if opts[i].Key == "" {
			continue
		}
		if seen[opts[i].Key] {
			return &opts[i]
		}
		seen[opts[i].Key] = true
	}
	return nil
}

func lines(s *Stmt) [2]int { return [2]int{s.StartLine, s.EndLine} }

// Header defaults: what a $FILE line leaves out.
var headerDefaults = Defaults{Interval: time.Minute, Retry: 15 * time.Second, Timeout: 5 * time.Second, Attempts: 3}

// fileHeader reads the file header:
//
//	$FILE revision=N [master=NAME] [admin=EMAIL] [interval=D] [retry=D] [timeout=D] [attempts=N]
//
// It holds what the older SOA record holds, by name; only the revision is
// required.
func (b *builder) fileHeader(d Directive) {
	b.cfg.MName, b.cfg.Defaults = "unagikuma", headerDefaults
	seen := map[string]bool{}
	var timeoutPos Pos
	for _, t := range d.Args {
		k, v, ok := t.option()
		if !ok {
			b.errf(t.Pos, "syntax", "$FILE takes options: revision=N, and optionally master=, admin=, interval=, retry=, timeout=, attempts=")
			continue
		}
		if seen[k] {
			b.errf(t.Pos, "duplicate_option", "option %s given twice", k)
			continue
		}
		seen[k] = true
		switch k {
		case "revision":
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil || n == 0 {
				b.errf(t.Pos, "invalid_serial", "revision must be an integer between 1 and 4294967295")
			}
			b.cfg.Serial = uint32(n)
		case "master":
			if !ValidName(v) {
				b.errf(t.Pos, "invalid_name", "master: invalid node name %q", v)
				continue
			}
			b.cfg.MName = v
		case "admin":
			b.cfg.RName = v
		case "interval", "retry", "timeout":
			dur, err := tunables.ParseDuration(v)
			if err != nil || dur <= 0 {
				b.errf(t.Pos, "invalid_duration", "invalid duration %q", v)
				continue
			}
			if !b.span(t.Pos, k, dur) {
				continue
			}
			switch k {
			case "interval":
				b.cfg.Defaults.Interval = dur
			case "retry":
				b.cfg.Defaults.Retry = dur
			default:
				b.cfg.Defaults.Timeout, timeoutPos = dur, t.Pos
			}
		case "attempts":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 100 {
				b.errf(t.Pos, "invalid_value", "attempts must be an integer between 1 and 100")
				continue
			}
			b.cfg.Defaults.Attempts = n
		default:
			b.errf(t.Pos, "unknown_option", "$FILE has no option %s (revision, master, admin, interval, retry, timeout, attempts)", k)
		}
	}
	if !seen["revision"] {
		b.errf(d.Stmt.Tokens[0].Pos, "invalid_serial", "$FILE needs revision=N (increase it after editing by hand)")
	}
	if df := b.cfg.Defaults; df.Timeout >= df.Interval {
		if timeoutPos.Line == 0 {
			timeoutPos = d.Stmt.Tokens[0].Pos
		}
		b.warnf(timeoutPos, "timeout_ge_interval", "timeout %s is not shorter than the interval %s", df.Timeout, df.Interval)
	}
}

func (b *builder) soa(r Record) {
	b.cfg.MName = strings.TrimSuffix(r.Target, ".")
	vals := r.Opts
	if len(vals) != 6 {
		b.errf(r.TypePos, "syntax", "SOA needs: mname rname ( serial interval retry timeout attempts )")
		b.cfg.Defaults = Defaults{Interval: time.Minute, Retry: 15 * time.Second, Timeout: 5 * time.Second, Attempts: 3}
		return
	}
	b.cfg.RName = rnameToEmail(vals[0].Value)
	serial, err := strconv.ParseUint(vals[1].Value, 10, 32)
	if err != nil || serial == 0 {
		b.errf(vals[1].Pos, "invalid_serial", "serial must be an integer between 1 and 4294967295")
	}
	b.cfg.Serial = uint32(serial)
	durs := make([]time.Duration, 3)
	for i := 0; i < 3; i++ {
		d, err := tunables.ParseDuration(vals[2+i].Value)
		if err != nil || d <= 0 {
			b.errf(vals[2+i].Pos, "invalid_duration", "invalid duration %q", vals[2+i].Value)
			d = []time.Duration{time.Minute, 15 * time.Second, 5 * time.Second}[i]
		} else if !b.span(vals[2+i].Pos, []string{"interval", "retry", "timeout"}[i], d) {
			d = []time.Duration{time.Minute, 15 * time.Second, 5 * time.Second}[i]
		}
		durs[i] = d
	}
	att, err := strconv.Atoi(vals[5].Value)
	if err != nil || att < 1 || att > 100 {
		b.errf(vals[5].Pos, "invalid_value", "attempts must be an integer between 1 and 100")
		att = 3
	}
	b.cfg.Defaults = Defaults{Interval: durs[0], Retry: durs[1], Timeout: durs[2], Attempts: att}
	if durs[2] >= durs[0] {
		b.warnf(vals[4].Pos, "timeout_ge_interval", "timeout %s is not shorter than the interval %s", durs[2], durs[0])
	}
}

// rnameToEmail turns a BIND RNAME ("ops.example.com.") into an e-mail.
func rnameToEmail(s string) string {
	s = strings.TrimSuffix(s, ".")
	if strings.Contains(s, "@") {
		return s
	}
	// The first unescaped dot separates the local part.
	var local strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			local.WriteByte(s[i+1])
			i++
			continue
		}
		if s[i] == '.' {
			return local.String() + "@" + s[i+1:]
		}
		local.WriteByte(s[i])
	}
	return s
}

func (b *builder) tagDirective(d Directive) {
	if len(d.Args) == 0 || d.Args[0].Paren != 0 {
		b.errf(d.Stmt.Tokens[0].Pos, "syntax", "$TAG key[:value] color=#rrggbb [description=...]")
		return
	}
	key := d.Args[0].Text
	meta := TagMeta{}
	for _, t := range d.Args[1:] {
		k, v, ok := t.option()
		if !ok {
			b.errf(t.Pos, "syntax", "$TAG expects key=value options")
			continue
		}
		switch k {
		case "color":
			if !regexp.MustCompile(`^#[0-9a-fA-F]{6}$`).MatchString(v) {
				b.errf(t.Pos, "invalid_value", "color must be #rrggbb")
			}
			meta.Color = v
		case "description":
			meta.Description = v
		default:
			b.errf(t.Pos, "unknown_option", "unknown $TAG option %s", k)
		}
	}
	b.cfg.Tags[key] = meta
}

func parseTags(s string) ([]Tag, error) {
	var out []Tag
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, ":")
		if k == "" || strings.ContainsAny(k, " \t") {
			return nil, fmt.Errorf("invalid tag %q", part)
		}
		out = append(out, Tag{Key: k, Value: v})
	}
	return out, nil
}

func parseBoolOpt(v string) (bool, error) {
	switch strings.ToLower(v) {
	case "yes", "true", "on", "1":
		return true, nil
	case "no", "false", "off", "0":
		return false, nil
	}
	return false, fmt.Errorf("want yes or no, got %q", v)
}

// refs collects ${secret:} / ${env:} references and checks them.
func (b *builder) refs(p Pos, values map[string]string) []string {
	var out []string
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, m := range refRe.FindAllStringSubmatch(values[k], -1) {
			out = append(out, m[0])
			switch m[1] {
			case "env":
				if !strings.HasPrefix(m[2], "UNAGIKUMA_") && !contains(b.opt.AllowEnv, m[2]) {
					b.errf(p, "env_not_allowed", "${env:%s} is not allowed: only UNAGIKUMA_* variables or names passed with --allow-env", m[2])
				}
			case "secret":
				if b.opt.SecretKnown != nil && !b.opt.SecretKnown(m[2]) {
					b.errf(p, "unknown_secret", "secret %q does not exist (create it under Settings → Secrets)", m[2])
				}
			}
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

var userinfoRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.\-]*://[^/?#@\s]+@`)

// plaintext warns about credentials written in clear text.
func (b *builder) plaintext(p Pos, kind string, values map[string]string) {
	for k, v := range values {
		if v == "" || refRe.MatchString(v) {
			continue
		}
		if k == "auth" && snmpAuthNames[strings.ToLower(v)] {
			continue // SNMPv3 auth= names the algorithm, not a credential
		}
		// A channel's proxy= can carry a user and password; a monitor's is left as it was.
		// A monitor's basic= and bearer= are credentials; so is a user:password in an address.
		if secretKeys[k] || (kind == "" && (k == "basic" || k == "bearer")) || (k == "url" && userinfoRe.MatchString(v)) || (k == "url" && webhookKinds[kind]) || (k == "proxy" && kind != "") {
			b.warnf(p, "plaintext_secret", "%s looks like a credential written in clear text; use ${secret:NAME}", k)
		}
	}
}

func (b *builder) monitor(r Record, defaults []Opt, scope *scopeDir) {
	m := &Monitor{Name: r.Name, Written: r.Type, Type: r.Type, Pos: r.NamePos, Lines: lines(r.Stmt), Opts: map[string]string{}}
	o := &monOpts{b: b, m: m, optPos: map[string]Pos{}, namePos: r.NamePos}
	for _, x := range append(append([]Opt(nil), defaults...), r.Opts...) {
		m.Opts[x.Key], o.optPos[x.Key] = x.Value, x.Pos
	}
	d := b.cfg.Defaults
	m.Interval, m.Retry, m.Timeout, m.Attempts = d.Interval, d.Retry, d.Timeout, d.Attempts
	m.RecoverAttempts = b.cfg.Tunables.Int("engine.recover-attempts")
	m.Title, m.Scope, m.Policy = r.Name, "auto", "default"
	m.OnFiltered = "fail"

	explicitInterval := r.Interval != ""
	if explicitInterval {
		iv, err := tunables.ParseDuration(r.Interval)
		if err != nil || iv <= 0 {
			b.errf(r.NamePos, "invalid_duration", "invalid interval %q", r.Interval)
		} else {
			m.Interval = iv
		}
	}
	o.common()
	if v, ok := m.Opts["policy"]; ok {
		m.Policy = v
	} else if scope != nil && scope.policy != "" {
		m.Policy = scope.policy
	}
	if scope != nil {
		m.Area = scope.spec
	}
	o.placement(scope)
	o.flags()

	errsBefore := b.errorCount()
	b.target(m, r, explicitInterval)
	if b.errorCount() > errsBefore {
		// A target that does not parse is the whole story: checking the
		// options of a monitor with no usable type adds a second, confusing error.
		m.Refs = nil
		m.MetaHash, m.ParamHash, m.DefHash = hashes(m)
		b.cfg.Monitors = append(b.cfg.Monitors, m)
		return
	}
	b.monitorChecks(m, r)
	m.MetaHash, m.ParamHash, m.DefHash = hashes(m)
	b.cfg.Monitors = append(b.cfg.Monitors, m)
}

// monOpts reads the options of one monitor record.
type monOpts struct {
	b       *builder
	m       *Monitor
	optPos  map[string]Pos
	namePos Pos
}

func (o *monOpts) pos(k string) Pos {
	if p, ok := o.optPos[k]; ok {
		return p
	}
	return o.namePos
}

func (o *monOpts) dur(k string, dst *time.Duration, allowOff bool) {
	v, ok := o.m.Opts[k]
	if !ok {
		return
	}
	if allowOff && strings.EqualFold(v, "off") {
		*dst = 0
		return
	}
	x, err := tunables.ParseDuration(v)
	if err != nil || x < 0 {
		o.b.errf(o.pos(k), "invalid_duration", "%s: invalid duration %q", k, v)
		return
	}
	*dst = x
}

func (o *monOpts) num(k string, dst *int, lo, hi int) {
	v, ok := o.m.Opts[k]
	if !ok {
		return
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		o.b.errf(o.pos(k), "invalid_value", "%s must be an integer between %d and %d", k, lo, hi)
		return
	}
	*dst = n
}

func (o *monOpts) enum(k string, dst *string, allowed ...string) {
	v, ok := o.m.Opts[k]
	if !ok {
		return
	}
	v = strings.ToLower(v)
	if !contains(allowed, v) {
		o.b.errf(o.pos(k), "invalid_value", "%s must be one of %s", k, strings.Join(allowed, ", "))
		return
	}
	*dst = v
}

// common reads the options every monitor type has.
func (o *monOpts) common() {
	b, m := o.b, o.m
	if v, ok := m.Opts["title"]; ok {
		if v == "" || len([]rune(v)) > 64 {
			b.errf(o.pos("title"), "invalid_value", "title must be 1 to 64 characters")
		} else {
			m.Title = v
		}
	}
	m.Description, m.Group = m.Opts["description"], m.Opts["group"]
	if v, ok := m.Opts["tags"]; ok {
		tags, err := parseTags(v)
		if err != nil {
			b.errf(o.pos("tags"), "invalid_value", "%v", err)
		}
		m.Tags = tags
	}
	o.dur("retry", &m.Retry, false)
	o.dur("timeout", &m.Timeout, false)
	for _, k := range []string{"retry", "timeout"} {
		if v, ok := m.Opts[k]; ok {
			if d, err := tunables.ParseDuration(v); err == nil && d >= 0 { // else refused above
				b.span(o.pos(k), k, d)
			}
		}
	}
	o.num("attempts", &m.Attempts, 1, 100)
	o.num("recover-attempts", &m.RecoverAttempts, 1, 100)
	o.enum("on-filtered", &m.OnFiltered, "fail", "abstain")
	o.enum("scope", &m.Scope, "auto", "lan", "wan")
	o.dur("degraded", &m.Degraded, false)
	if m.Degraded > 0 {
		b.within(o.pos("degraded"), "degraded", m.Degraded, time.Millisecond, maxTimeout)
	}
	o.num("cert-days", &m.CertDays, 0, 3650)
	o.num("cert-critical-days", &m.CertCritical, 0, 3650)
}

// placement decides which nodes check the monitor: nodes=, region=, or
// the $SCOPE it is written under.
func (o *monOpts) placement(scope *scopeDir) {
	b, m := o.b, o.m
	region, hasRegion := m.Opts["region"]
	v, hasNodes := m.Opts["nodes"]
	switch {
	case hasNodes:
		if hasRegion {
			b.errf(o.pos("region"), "invalid_value", "%s: use nodes= or region=, not both", m.Name)
		}
		var entries []string
		for _, n := range strings.Split(v, ",") {
			if n = strings.TrimSpace(n); n != "" {
				entries = append(entries, n)
			}
		}
		if len(entries) == 0 {
			// Before 3.7 an empty nodes= meant every node, and a file
			// written then must still load: it does, with that meaning
			// and a warning that names the form to write instead.
			b.warnf(o.pos("nodes"), "empty_placement", "%s: nodes= names no node, so every node checks it as before 3.7 (write region=global to say so)", m.Name)
		}
		m.Nodes = b.expandNodes(entries, o.pos("nodes"))
		if len(entries) == 1 && strings.HasPrefix(entries[0], "region:") {
			m.Region = strings.TrimPrefix(entries[0], "region:")
		}
	case hasRegion:
		// region=NAME: the nodes of that region check it; region=global:
		// every node, whatever $SCOPE it is written under.
		switch region = strings.TrimSpace(region); {
		case region == "":
			// As an empty nodes=: every node, as before 3.7, with a warning.
			b.warnf(o.pos("region"), "empty_placement", "%s: region= names no region, so every node checks it as before 3.7 (write region=global to say so)", m.Name)
			m.Region = RegionGlobal
		case region == RegionGlobal:
			m.Region = RegionGlobal
		case !ValidName(region):
			b.errf(o.pos("region"), "invalid_value", "region must be a name or global")
		default:
			m.Region = region
			m.Nodes = b.expandNodes([]string{"region:" + region}, o.pos("region"))
		}
	case scope != nil:
		m.Nodes = b.expandNodes(scope.nodes, scope.pos)
		if r, ok := strings.CutPrefix(scope.spec, "region:"); ok {
			m.Region = r
		}
	}
	if m.Region == "" && len(m.Nodes) == 0 {
		m.Region = RegionGlobal
	}
}

// flags reads the yes/no options, the device and the parents.
func (o *monOpts) flags() {
	b, m := o.b, o.m
	// In the order they were always read, so diagnostics keep their order.
	for _, f := range []struct {
		key string
		dst *bool
	}{{"authorized", &m.Authorized}, {"disabled", &m.Disabled}, {"share", &m.Share}, {"mute", &m.Mute}, {"system-channel", &m.SystemChannel}} {
		v, ok := m.Opts[f.key]
		if !ok {
			continue
		}
		x, err := parseBoolOpt(v)
		if err != nil {
			b.errf(o.pos(f.key), "invalid_value", "%s: %v", f.key, err)
		}
		*f.dst = x
	}
	if v, ok := m.Opts["device"]; ok {
		m.Device = v
	}
	o.rejectRemoved()
	if v, ok := m.Opts["parent"]; ok {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				m.Parents = append(m.Parents, p)
			}
		}
		m.parentPos = o.pos("parent")
	}
	if m.CertDays > 0 && m.CertCritical > 0 && m.CertCritical >= m.CertDays {
		b.warnf(o.pos("cert-critical-days"), "invalid_value", "cert-critical-days should be lower than cert-days")
	}
}

// monitorChecks gives the warnings and checks that need the whole monitor.
func (b *builder) monitorChecks(m *Monitor, r Record) {
	if _, ok := m.Opts["timeout"]; ok && m.Timeout <= 0 {
		b.errf(r.NamePos, "invalid_duration", "timeout must be longer than 0")
	}
	// A reply slower than the timeout is a failure, not a slow reply.
	if _, ok := m.Opts["degraded"]; ok && m.Degraded > 0 && m.Timeout > 0 && m.Degraded >= m.Timeout {
		b.warnf(r.NamePos, "degraded_ge_timeout", "degraded %s can never be reached: the check gives up at timeout %s", m.Degraded, m.Timeout)
	}
	if m.Timeout >= m.Interval && m.Type != "PUSH" && m.Type != "COMPOSITE" {
		b.warnf(r.NamePos, "timeout_ge_interval", "timeout %s is not shorter than the interval %s", m.Timeout, m.Interval)
	}
	m.Refs = b.refs(r.NamePos, m.Opts)
	if m.Type != "PUSH" {
		m.Refs = append(m.Refs, b.refs(r.NamePos, map[string]string{"target": m.Target})...)
	}
	b.plaintext(r.NamePos, "", m.Opts)
	if userinfoRe.MatchString(r.Target) {
		b.warnf(r.NamePos, "plaintext_secret", "the address carries a login in clear text; write it as basic=${secret:NAME} instead")
	}
	if m.Type == "PUSH" {
		// A push carries no value yet: warn=, crit= and the other check
		// options would look set and never be judged.
		for k := range m.Opts {
			if PushRejects(k) {
				b.errf(r.NamePos, "invalid_option", "%s: a PUSH monitor takes no %s= (it is judged only by whether a push arrives within period= and grace=)", m.Name, k)
			}
		}
	} else if _, ok := m.Opts["max-age"]; ok {
		b.errf(r.NamePos, "invalid_option", "%s: max-age= applies to PUSH monitors", m.Name)
	}
	if m.Type == "COMPOSITE" {
		b.composite(m, r)
	}
	if b.opt.ValidateMonitor != nil && m.Type != "PUSH" && m.Type != "COMPOSITE" {
		if err := b.opt.ValidateMonitor(m); err != nil {
			b.errf(r.NamePos, "invalid_option", "%s: %v", m.Name, err)
		}
	}
	if m.Type == "HTTP" && m.Opts["basic"] != "" && m.Opts["bearer"] != "" {
		b.warnf(r.NamePos, "conflicting_auth", "%s sets both basic= and bearer=: a request carries one Authorization header, and bearer= is the one sent", m.Name)
	}
}

// PushRejects reports whether a PUSH monitor refuses option k (it has no
// value to judge).
func PushRejects(k string) bool {
	return !metaOpts[k] && !paramOpts[k] && k != "period" && k != "max-age"
}

// Bounds of a PUSH monitor's max-age=.
const (
	pushMinAge = time.Second
	pushMaxAge = 24 * time.Hour
)

// target parses and normalises the monitor target.
func (b *builder) target(m *Monitor, r Record, explicitInterval bool) {
	p := r.NamePos
	if r.TargetOK {
		p = r.Stmt.Tokens[0].Pos
		for _, t := range r.Stmt.Tokens {
			if t.Text == r.Target {
				p = t.Pos
			}
		}
	}
	if m.Type == "PUSH" {
		b.pushTarget(m, r, p)
		return
	}
	if m.Type == "MANUAL" || m.Type == "COMPOSITE" {
		// Nothing to reach: a status held by hand, or the members' states.
		if r.TargetOK && r.Target != "" {
			b.errf(r.TypePos, "invalid_target", "%s has no target (see members= and status=)", m.Type)
		}
		return
	}
	if !r.TargetOK || r.Target == "" {
		b.errf(r.TypePos, "missing_target", "%s needs a target", m.Type)
		return
	}
	m.Target = r.Target
	// An address form that cannot work, or that other systems read
	// differently, is named here as a warning: a file that already
	// holds one keeps loading. New input is refused at the door
	// (quick-add, the monitor form, the import of another tool's file).
	if err := addrcheck.CheckTarget(r.Type, r.Target); err != nil {
		b.warnf(p, "address_form", "%v", err)
	}
	switch m.Type {
	case "HTTP":
		u, err := url.Parse(r.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			b.errf(p, "invalid_target", "HTTP target must be an http:// or https:// URL")
		}
	case "TCP":
		host, port, err := net.SplitHostPort(r.Target)
		if n, perr := strconv.Atoi(port); err != nil || host == "" || perr != nil || n < 1 || n > 65535 {
			b.errf(p, "invalid_target", "TCP target must be host:port")
		}
	case "PING":
		if strings.Contains(strings.Trim(r.Target, "[]"), "/") || (strings.Count(r.Target, ":") == 1) {
			b.errf(p, "invalid_target", "PING target is a host name or address, without a port")
		}
	case "REDIS", "POSTGRES", "MYSQL", "GRPC", "SMTP", "WEBSOCKET", "MQTT", "AMQP", "MONGODB", "SSH", "KAFKA", "MSSQL", "ORACLE", "MINECRAFT", "SFTP":
		b.serviceTarget(m, r, p)
	case "APP":
		b.appTarget(m, r, p)
	case "DOMAIN":
		b.domainTiming(m, r, explicitInterval)
	case "DOCKER":
		// A container on each probing node: local, never a path to the internet.
		if _, ok := m.Opts["scope"]; !ok {
			m.Scope = "lan"
		}
	case "DNS", "NTP", "SNMP", "SYSLOG", "SIP", "RADIUS", "STEAM":
		b.udpServiceTarget(m, r, p, explicitInterval)
	case "UDP":
		host, word, err := net.SplitHostPort(r.Target)
		if err != nil || host == "" {
			b.errf(p, "invalid_target", "UDP target must be host:keyword or host:port")
			return
		}
		b.udp(m, p, host, word, "", explicitInterval)
	}
}

// pushTarget sets up a PUSH monitor: one receiving site, a period and a
// grace time instead of a target.
func (b *builder) pushTarget(m *Monitor, r Record, p Pos) {
	if len(m.Nodes) == 0 {
		m.Nodes = []string{b.cfg.MName}
	}
	if len(m.Nodes) != 1 {
		b.errf(r.NamePos, "invalid_option", "PUSH requires exactly one receiving site")
	}
	if r.TargetOK && r.Target != "-" {
		b.errf(p, "syntax", "PUSH takes no target")
	}
	m.Period = m.Interval
	if v, ok := m.Opts["period"]; ok {
		d, err := tunables.ParseDuration(v)
		if err != nil || d <= 0 {
			b.errf(r.NamePos, "invalid_duration", "period: invalid duration %q", v)
		} else if b.within(r.NamePos, "period", d, minEvery, maxPeriod) {
			m.Period = d
		}
	}
	m.Grace = b.cfg.Tunables.Duration("probe.push-grace")
	if v, ok := m.Opts["grace"]; ok {
		d, err := tunables.ParseDuration(v)
		if err != nil || d < 0 {
			b.errf(r.NamePos, "invalid_duration", "grace: invalid duration %q", v)
		} else if b.within(r.NamePos, "grace", d, 0, maxGrace) {
			m.Grace = d
		}
	}
	if v, ok := m.Opts["max-age"]; ok {
		d, err := tunables.ParseDuration(v)
		switch {
		case err != nil:
			b.errf(r.NamePos, "invalid_duration", "max-age: invalid duration %q", v)
		case d < pushMinAge || d > pushMaxAge:
			b.errf(r.NamePos, "invalid_option", "max-age=%s is out of range (%s to %s)", v, pushMinAge, pushMaxAge)
		default:
			m.MaxAge = d
		}
	}
	m.Interval = m.Period
}

// serviceTarget turns a service check into the TCP check that speaks the
// service's protocol.
func (b *builder) serviceTarget(m *Monitor, r Record, p Pos) {
	tls, _ := parseBoolOpt(m.Opts["tls"])
	host, port := strings.Trim(r.Target, "[]"), DefaultPort(m.Type, tls)
	if h, pt, err := net.SplitHostPort(r.Target); err == nil {
		host, port = h, pt
	}
	n, err := strconv.Atoi(port)
	if host == "" || strings.ContainsAny(host, "/@") || err != nil || n < 1 || n > 65535 {
		hint := ""
		if strings.Contains(r.Target, "://") || strings.ContainsAny(r.Target, "@/") {
			hint = ": write the host and port only, the account and database go in user=, password= and database="
		}
		b.errf(p, "invalid_target", "%s target must be host or host:port%s", m.Type, hint)
		return
	}
	m.Opts["proto"] = strings.ToLower(m.Type)
	m.Type, m.Target = "TCP", net.JoinHostPort(host, port)
}

// appTarget turns an APP monitor into the HTTP check of the application's
// status page. The target is the address of the application (a URL, or
// host or host:port); the profile named by app= says which page and which
// port when the address gives none. app=metrics is not a profile: it reads
// any Prometheus exposition page, so there is no application's port to
// guess — a bare host means port 80 and the page defaults to /metrics;
// give host:port or the full URL when the exporter lives elsewhere.
func (b *builder) appTarget(m *Monitor, r Record, p Pos) {
	id := m.Opts["app"]
	prof, ok := appprofile.App(id)
	if id == "metrics" {
		prof, ok = &appprofile.Profile{ID: "metrics", Reader: "metrics", Path: "/metrics", Port: 80}, true
	}
	if !ok {
		b.errf(r.TypePos, "invalid_option", "APP needs app=<application> (one of metrics, %s)", strings.Join(appprofile.IDs(), ", "))
		return
	}
	target := r.Target
	if !strings.Contains(target, "://") {
		host, port := strings.Trim(target, "[]"), strconv.Itoa(prof.Port)
		if h, pt, err := net.SplitHostPort(target); err == nil {
			host, port = h, pt
		}
		if host == "" || strings.ContainsAny(host, "/@") {
			b.errf(p, "invalid_target", "APP target must be a URL, host or host:port")
			return
		}
		target = "http://" + net.JoinHostPort(host, port)
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		b.errf(p, "invalid_target", "APP target must be a URL, host or host:port")
		return
	}
	if u.Path == "" || u.Path == "/" {
		// The profile's page, with its query when it has one (?auto).
		pp, q, _ := strings.Cut(prof.Path, "?")
		u.Path, u.RawQuery = pp, q
	}
	m.Type, m.Target = "HTTP", u.String()
}

// domainTiming: a registry lookup. Hours apart is plenty, and registries
// limit how often they may be asked. (The target itself is checked with
// the other check options.)
func (b *builder) domainTiming(m *Monitor, r Record, explicitInterval bool) {
	if !explicitInterval {
		m.Interval = 6 * time.Hour
	} else if m.Interval < time.Hour {
		b.errf(r.NamePos, "invalid_value", "DOMAIN checks at most hourly (interval %s)", m.Interval)
	}
	if _, ok := m.Opts["retry"]; !ok {
		m.Retry = 10 * time.Minute
	}
	if _, ok := m.Opts["timeout"]; !ok {
		m.Timeout = 20 * time.Second
	}
}

// udpServiceTarget turns DNS, NTP, SNMP and SYSLOG into the UDP check with
// that protocol's template.
func (b *builder) udpServiceTarget(m *Monitor, r Record, p Pos, explicitInterval bool) {
	kw := strings.ToLower(m.Type)
	host, port := r.Target, ""
	if h, pt, err := net.SplitHostPort(r.Target); err == nil {
		host, port = h, pt
	}
	word := kw
	if port != "" {
		word = port
	}
	// The template these types always run: the keyword's own template may be
	// the delivery check (l1), so it is set here.
	tpl := map[string]string{"sip": "sip", "radius": "radius", "steam": "a2s"}[kw]
	if tpl != "" {
		if _, ok := m.Opts["template"]; !ok {
			m.Opts["template"] = tpl
		}
	}
	m.Type = "UDP"
	b.udp(m, p, host, word, kw, explicitInterval)
	if port != "" {
		if _, ok := m.Opts["template"]; !ok && m.UDP != nil {
			m.UDP.Template, m.UDP.Keyword = kw, kw
			if tpl != "" {
				m.UDP.Template = tpl
			}
			if e, ok := keywords.Lookup(kw); ok {
				m.UDP.Entry, m.UDP.Depth = e, e.Depth
			}
		}
	}
	m.Target = net.JoinHostPort(host, strconv.Itoa(portOr(m.UDP)))
}

// protoPorts are the default ports of the service checks.
var protoPorts = map[string]string{"REDIS": "6379", "POSTGRES": "5432", "MYSQL": "3306", "GRPC": "50051",
	"SMTP": "25", "WEBSOCKET": "80", "MQTT": "1883", "AMQP": "5672", "MONGODB": "27017", "SSH": "22", "KAFKA": "9092", "MSSQL": "1433", "ORACLE": "1521", "MINECRAFT": "25565", "SFTP": "22"}

// tlsPorts are those of the services whose TLS has a port of its own.
var tlsPorts = map[string]string{"SMTP": "465", "WEBSOCKET": "443", "MQTT": "8883", "AMQP": "5671"}

// DefaultPort is the port a service check of typ asks when its target names
// none, "" for a type without one of its own.
func DefaultPort(typ string, tls bool) string {
	if p := tlsPorts[typ]; tls && p != "" {
		return p
	}
	return protoPorts[typ]
}

func portOr(u *UDPTarget) int {
	if u == nil {
		return 0
	}
	return u.Port
}

func (b *builder) udp(m *Monitor, p Pos, host, word, shorthand string, explicitInterval bool) {
	res, err := keywords.Resolve(word, b.cfg.Dialect)
	if err != nil {
		b.errf(p, "invalid_keyword", "%v", err)
		return
	}
	u := &UDPTarget{Host: host, Port: res.Port, Template: "raw", Depth: keywords.L1}
	if res.Hint != "" && shorthand == "" {
		b.warnf(p, "keyword_hint", "%s", res.Hint)
	}
	if e := res.Entry; e != nil {
		u.Entry, u.Keyword, u.Depth = e, e.Keyword, e.Depth
		if e.Template != "" {
			u.Template = e.Template
		}
		if e.Depth == keywords.L0 {
			b.warnf(p, "keyword_l0", "%s cannot be checked over UDP: %s", e.Keyword, e.Suggest)
		}
		if e.Reflective && !m.Authorized {
			b.warnf(p, "reflective_unauthorized", "%s replies can be abused for reflection; add authorized=yes if this is your own device", e.Keyword)
		}
		if e.DefaultIntervalSec > 0 && !explicitInterval {
			m.Interval = time.Duration(e.DefaultIntervalSec) * time.Second
		}
		if e.Stateful {
			min := b.cfg.Tunables.Duration("probe.stateful-min-interval")
			if m.Interval < min {
				b.warnf(p, "stateful_interval", "%s creates state on the target: interval raised to %s", e.Keyword, min)
				m.Interval = min
			}
			if m.Retry < min {
				m.Retry = min
			}
		}
	}
	if t, ok := m.Opts["template"]; ok {
		u.Template = strings.ToLower(t)
	}
	m.UDP = u
}

func (b *builder) node(r Record) {
	n := &Node{Name: r.Name, Probe: true, LocalDetect: true, Policy: "system", Opts: map[string]string{}, Pos: r.NamePos, Lines: lines(r.Stmt)}
	n.NodeTimeout = b.cfg.Tunables.Duration("cluster.node-timeout")
	if r.TargetOK {
		n.Description = r.Target
	}
	for _, o := range r.Opts {
		n.Opts[o.Key] = o.Value
		switch o.Key {
		case "probe", "local-detect":
			v, err := parseBoolOpt(o.Value)
			if err != nil {
				b.errf(o.Pos, "invalid_value", "%s: %v", o.Key, err)
			}
			if o.Key == "probe" {
				n.Probe = v
			} else {
				n.LocalDetect = v
			}
		case "anchors":
			if strings.EqualFold(o.Value, "none") {
				n.NoAnchors = true
				continue
			}
			for _, grp := range strings.Split(o.Value, ";") {
				kind, list, ok := strings.Cut(grp, ":")
				if !ok || (kind != "lan" && kind != "wan") {
					// "a,b" without a prefix means lan; IPv6 addresses
					// contain ':' so only lan:/wan: prefixes count.
					kind, list = "lan", grp
				}
				for _, a := range strings.Split(list, ",") {
					a = strings.TrimSpace(a)
					if a == "" {
						continue
					}
					if net.ParseIP(strings.Trim(a, "[]")) == nil {
						b.errf(o.Pos, "invalid_value", "anchor %q must be an IP address", a)
						continue
					}
					if kind == "lan" {
						n.AnchorsLAN = append(n.AnchorsLAN, a)
					} else {
						n.AnchorsWAN = append(n.AnchorsWAN, a)
					}
				}
			}
		case "region":
			n.Region = o.Value
		case "policy":
			n.Policy = o.Value
		case "standby":
			v := o.Value
			if !strings.Contains(v, "://") {
				// A bare host:port, as hand-written files often have it,
				// means the node's own port, which always speaks TLS.
				v = "https://" + v
				b.warnf(o.Pos, "standby_scheme_added", "standby %s has no scheme: read as %s", o.Value, v)
			}
			u, err := url.Parse(v)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.Port() == "" && strings.HasSuffix(u.Host, ":") || (u.Path != "" && u.Path != "/") {
				b.errf(o.Pos, "invalid_value", "standby must be the https://host:port this node serves on")
			}
			n.Standby = strings.TrimRight(v, "/")
		case "node-timeout":
			d, err := tunables.ParseDuration(o.Value)
			if err != nil || d <= 0 {
				b.errf(o.Pos, "invalid_duration", "node-timeout: invalid duration")
			} else if b.within(o.Pos, "node-timeout", d, 10*time.Second, 24*time.Hour) && d < b.peerFloor() {
				b.tooSoon(o.Pos, "node-timeout", d)
			}
			n.NodeTimeout = d
		default:
			b.errf(o.Pos, "unknown_option", "unknown NODE option %s", o.Key)
		}
	}
	b.cfg.Nodes = append(b.cfg.Nodes, n)
}

func (b *builder) channel(r Record) {
	c := &Channel{Name: r.Name, Opts: map[string]string{}, Pos: r.NamePos, Lines: lines(r.Stmt)}
	if !r.TargetOK || r.Target == "" {
		b.errf(r.TypePos, "missing_target", "CHANNEL needs a kind (webhook, feishu, telegram, email, ...)")
		return
	}
	c.Kind = strings.ToLower(r.Target)
	for _, o := range r.Opts {
		switch o.Key {
		case "period":
			c.Period = o.Value
		case "members":
			if c.Kind != "group" {
				b.errf(o.Pos, "unknown_option", "members applies to group channels")
			}
			for _, x := range strings.Split(o.Value, ",") {
				if x = strings.TrimSpace(x); x != "" {
					c.Members = append(c.Members, x)
				}
			}
		case "retries":
			n, err := strconv.Atoi(o.Value)
			if err != nil || n < 0 || n > 5 {
				b.errf(o.Pos, "invalid_value", "retries must be 0 to 5")
			}
			c.Retries, c.RetriesSet = n, true
		case "rate":
			if _, err := tunables.ParseRate(o.Value); err != nil {
				b.errf(o.Pos, "invalid_value", "rate: %v", err)
			}
			c.Rate = o.Value
		case "system":
			v, err := parseBoolOpt(o.Value)
			if err != nil {
				b.errf(o.Pos, "invalid_value", "system: %v", err)
			}
			c.System = v
		case "report":
			v, err := parseBoolOpt(o.Value)
			if err != nil {
				b.errf(o.Pos, "invalid_value", "report: %v", err)
			}
			c.NoReport, c.ReportSet = !v, true
		default:
			c.Opts[o.Key] = o.Value
		}
	}
	c.Refs = b.refs(r.NamePos, c.Opts)
	b.plaintext(r.NamePos, c.Kind, c.Opts)
	if c.Kind == "group" {
		// A contact group: the members are checked once all channels exist.
		if len(c.Members) == 0 {
			b.errf(r.NamePos, "missing_option", "group channel %s needs members=channel[,channel...]", c.Name)
		}
		for k := range c.Opts {
			b.errf(r.NamePos, "unknown_option", "group channel %s: option %s does not apply", c.Name, k)
		}
		b.cfg.Channels = append(b.cfg.Channels, c)
		return
	}
	if b.opt.ValidateChannel != nil {
		if err := b.opt.ValidateChannel(c.Kind, c.Opts); err != nil {
			// Some channels loaded in an earlier version and cannot
			// deliver, such as one whose service has ended. They must
			// not keep the rest of the file from loading.
			var soft interface{ WarningCode() string }
			if errors.As(err, &soft) {
				b.warnf(r.NamePos, soft.WarningCode(), "%s: %v", c.Name, err)
			} else {
				b.errf(r.NamePos, "invalid_channel", "%s: %v", c.Name, err)
			}
		}
	}
	if b.opt.ChannelWarnings != nil {
		for _, w := range b.opt.ChannelWarnings(c.Kind, c.Opts) {
			b.warnf(r.NamePos, "template_problem", "%s: %s", c.Name, w)
		}
	}
	b.cfg.Channels = append(b.cfg.Channels, c)
}

// period builds a PERIOD record: name IN PERIOD "mon-fri 09:00-18:00; ...".
func (b *builder) period(r Record) {
	if !r.TargetOK || r.Target == "" {
		b.errf(r.TypePos, "missing_target", `PERIOD needs its rules, e.g. "mon-fri 09:00-18:00; sat 10:00-14:00"`)
		return
	}
	sp, err := schedule.ParsePeriod(r.Target)
	if err != nil {
		b.errf(r.TypePos, "invalid_value", "%v", err)
		return
	}
	for _, o := range r.Opts {
		b.errf(o.Pos, "unknown_option", "unknown PERIOD option %s", o.Key)
	}
	b.cfg.Periods = append(b.cfg.Periods, &Period{Name: r.Name, Spec: sp, Pos: r.NamePos, Lines: lines(r.Stmt)})
}

func (b *builder) newPolicy(name string) *Policy {
	ts := b.cfg.Tunables
	return &Policy{
		Name: name, Mode: "fallback", Repeat: ts.Duration("notify.repeat"), Max: ts.Int("notify.max"),
		Delay: ts.Duration("notify.delay"), ReopenWindow: ts.Duration("notify.reopen-window"),
		Recovery: true, AckClearOnChange: true, RecoveryAfterAck: true, Opts: map[string]string{},
	}
}

func (b *builder) policyRec(r Record) {
	if r.TargetOK && r.Target != "-" {
		b.errf(r.TypePos, "syntax", "POLICY takes no target")
	}
	p := b.newPolicy(r.Name)
	p.Pos, p.Lines = r.NamePos, lines(r.Stmt)
	for _, o := range r.Opts {
		p.Opts[o.Key] = o.Value
		b.policyOpt(p, o)
	}
	if len(p.Chain) == 0 {
		b.errf(r.NamePos, "missing_option", "POLICY needs chain=channel[,channel...]")
	}
	b.cfg.Policies = append(b.cfg.Policies, p)
}

func splitNames(v string) []string {
	var out []string
	for _, c := range strings.Split(v, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// policyOpt reads one POLICY option.
func (b *builder) policyOpt(p *Policy, o Opt) {
	if dst := map[string]*time.Duration{"repeat": &p.Repeat, "delay": &p.Delay, "reopen-window": &p.ReopenWindow, "ack-expire": &p.AckExpire}[o.Key]; dst != nil {
		d, err := tunables.ParseDuration(o.Value)
		if err != nil || d < 0 {
			b.errf(o.Pos, "invalid_duration", "%s: invalid duration %q", o.Key, o.Value)
			return
		}
		if lim := policySpans[o.Key]; d > 0 && !b.within(o.Pos, o.Key, d, lim[0], lim[1]) {
			return
		}
		*dst = d
		return
	}
	if dst := map[string]*bool{"recovery": &p.Recovery, "notify-degraded": &p.NotifyDegraded, "ack-clear-on-change": &p.AckClearOnChange, "recovery-after-ack": &p.RecoveryAfterAck}[o.Key]; dst != nil {
		v, err := parseBoolOpt(o.Value)
		if err != nil {
			b.errf(o.Pos, "invalid_value", "%s: %v", o.Key, err)
		}
		*dst = v
		return
	}
	switch o.Key {
	case "chain":
		p.Chain = append(p.Chain, splitNames(o.Value)...)
		b.atMost(o.Pos, "chain", len(p.Chain), maxChain)
	case "network":
		p.Network = append(p.Network, splitNames(o.Value)...)
		b.atMost(o.Pos, "network", len(p.Network), maxChain)
	case "mode":
		v := strings.ToLower(o.Value)
		if v != "fallback" && v != "all" {
			b.errf(o.Pos, "invalid_value", "mode must be fallback or all")
		}
		p.Mode = v
	case "max":
		n, err := strconv.Atoi(o.Value)
		if err != nil || n < 0 || n > 1000 {
			b.errf(o.Pos, "invalid_value", "max must be 0 (unlimited) to 1000")
		}
		p.Max = n
		if n == 0 {
			b.warnf(o.Pos, "unlimited_notifications", "max=0 sends notifications without limit")
		}
	case "escalate":
		b.escalation(p, o)
	case "last-resort":
		b.errf(o.Pos, "not_allowed", "last-resort can only be set in the server configuration, not in monitors.conf")
	default:
		b.errf(o.Pos, "unknown_option", "unknown POLICY option %s", o.Key)
	}
}

// escalation reads escalate=30m:leader,2h:director+sms: after each delay,
// while the incident is open and unacknowledged.
func (b *builder) escalation(p *Policy, o Opt) {
	var last time.Duration
	steps := strings.Split(o.Value, ",")
	if !b.atMost(o.Pos, "escalate", len(steps), maxSteps) {
		return
	}
	for _, step := range steps {
		after, chans, ok := strings.Cut(strings.TrimSpace(step), ":")
		d, err := tunables.ParseDuration(after)
		if !ok || err != nil || d <= 0 || chans == "" {
			b.errf(o.Pos, "invalid_value", "escalate: %q must be DELAY:channel[+channel]", step)
			continue
		}
		if d <= last {
			b.errf(o.Pos, "invalid_value", "escalate: delays must increase")
		}
		last = d
		b.within(o.Pos, "escalate", d, time.Minute, 30*24*time.Hour)
		to := strings.Split(chans, "+")
		b.atMost(o.Pos, "escalate", len(to), maxChain)
		p.Escalate = append(p.Escalate, Escalation{After: d, Channels: to})
	}
}

func (b *builder) statusPage(r Record) {
	sp := &StatusPage{Name: r.Name, Title: r.Name, Path: "/status/" + r.Name, Windows: []string{"24h", "7d", "30d", "90d"}, Pos: r.NamePos, Lines: lines(r.Stmt)}
	if r.TargetOK {
		sp.Title = r.Target
	}
	for _, o := range r.Opts {
		switch o.Key {
		case "select":
			// The same selector as MAINT: only fields the configuration
			// decides, so a page's content never changes with the outages
			// it reports.
			sp.Select = o.Value
			if _, err := ParseSelector(o.Value); err != nil {
				b.errf(o.Pos, "invalid_select", "status page select: %v", err)
			}
		case "windows":
			sp.Windows = strings.Split(o.Value, ",")
			if !b.atMost(o.Pos, "windows", len(sp.Windows), maxWindows) {
				continue
			}
			for _, w := range sp.Windows {
				if d, err := tunables.ParseDuration(w); err != nil {
					b.errf(o.Pos, "invalid_value", "windows: invalid duration %q", w)
				} else {
					b.within(o.Pos, "windows", d, time.Hour, maxPeriod)
				}
			}
		case "path":
			if !strings.HasPrefix(o.Value, "/") {
				b.errf(o.Pos, "invalid_value", "path must start with /")
			}
			sp.Path = o.Value
		case "logo":
			sp.Logo = o.Value
		case "footer":
			sp.Footer = o.Value
		case "theme":
			sp.Theme = o.Value
		case "domain":
			// Served at the root of its own host name (behind a proxy or
			// with a certificate for it).
			d := strings.ToLower(strings.TrimSuffix(o.Value, "."))
			if !hostnameRe.MatchString(d) || !strings.Contains(d, ".") {
				b.errf(o.Pos, "invalid_value", "domain must be a host name such as status.example.com")
			}
			sp.Domain = d
		case "subscribe":
			// E-mail subscriptions, sent through this e-mail channel.
			sp.Subscribe, sp.subscribePos = o.Value, o.Pos
		default:
			b.errf(o.Pos, "unknown_option", "unknown STATUSPAGE option %s", o.Key)
		}
	}
	b.cfg.StatusPages = append(b.cfg.StatusPages, sp)
}

// implicitPolicies adds "default" and "system" when they are not written:
// they may be referenced anyway. "system" inherits from "default".
func (b *builder) implicitPolicies() {
	def := b.cfg.FindPolicy("default")
	if def == nil {
		def = b.newPolicy("default")
		def.Implicit = true
		b.cfg.Policies = append(b.cfg.Policies, def)
	}
	if b.cfg.FindPolicy("system") == nil {
		sys := *def
		sys.Name, sys.Implicit, sys.Opts = "system", true, def.Opts
		// The system channels (system=yes), in file order, when there are.
		var chain []string
		for _, c := range b.cfg.Channels {
			if c.System {
				chain = append(chain, c.Name)
			}
		}
		if len(chain) > 0 {
			sys.Chain, sys.Mode, sys.Escalate, sys.Network = chain, "fallback", nil, nil
		}
		b.cfg.Policies = append(b.cfg.Policies, &sys)
	}
	if b.cfg.FindPolicy(MutePolicy) == nil {
		m := b.newPolicy(MutePolicy)
		m.Implicit, m.Mute = true, true
		b.cfg.Policies = append(b.cfg.Policies, m)
	}
}

// MutePolicy is the policy of muted monitors (mute=yes): nothing is sent.
const MutePolicy = "mute"

var hostnameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

func (b *builder) crossRefs() {
	domains := map[string]string{}
	for _, sp := range b.cfg.StatusPages {
		if sp.Domain != "" {
			if prev, dup := domains[sp.Domain]; dup {
				b.errf(sp.Pos, "invalid_value", "domain %s is already used by status page %s", sp.Domain, prev)
			}
			domains[sp.Domain] = sp.Name
		}
		if sp.Subscribe != "" {
			if c := b.cfg.FindChannel(sp.Subscribe); c == nil || c.Kind != "email" {
				b.errf(sp.subscribePos, "unknown_ref", "subscribe=%s must name an email channel", sp.Subscribe)
			}
		}
	}
	for _, p := range b.cfg.Policies {
		for _, c := range p.Chain {
			if b.cfg.FindChannel(c) == nil {
				b.errf(p.Pos, "unknown_channel", "policy %s: channel %q is not defined", p.Name, c)
			}
		}
		for _, c := range p.Network {
			if b.cfg.FindChannel(c) == nil {
				b.errf(p.Pos, "unknown_channel", "policy %s: network channel %q is not defined", p.Name, c)
			}
		}
		for _, e := range p.Escalate {
			for _, c := range e.Channels {
				if b.cfg.FindChannel(c) == nil {
					b.errf(p.Pos, "unknown_channel", "policy %s: escalation channel %q is not defined", p.Name, c)
				}
			}
		}
	}
	for _, c := range b.cfg.Channels {
		if c.Period != "" && b.cfg.FindPeriod(strings.TrimPrefix(c.Period, "!")) == nil {
			b.errf(c.Pos, "unknown_period", "channel %s: period %q is not defined", c.Name, strings.TrimPrefix(c.Period, "!"))
		}
		for _, mem := range c.Members {
			switch m := b.cfg.FindChannel(mem); {
			case m == nil:
				b.errf(c.Pos, "unknown_channel", "group %s: channel %q is not defined", c.Name, mem)
			case m.Kind == "group":
				b.errf(c.Pos, "invalid_value", "group %s: %s is a group itself; groups do not nest", c.Name, mem)
			}
		}
	}
	nodes := map[string]bool{b.cfg.MName: true}
	for _, n := range b.cfg.Nodes {
		nodes[n.Name] = true
	}
	for _, m := range b.cfg.Monitors {
		if b.cfg.FindPolicy(m.Policy) == nil {
			b.errf(m.Pos, "unknown_policy", "%s: policy %q is not defined", m.Name, m.Policy)
		}
		for _, n := range m.Nodes {
			if !nodes[n] {
				b.errf(m.Pos, "unknown_node", "%s: node %q is not defined", m.Name, n)
			}
		}
	}
	b.checkParents()
	b.checkMembers()
	b.checkSameChecks()
	b.checkTargetLoads()
	b.applyMonitorPolicies()
	for _, n := range b.cfg.Nodes {
		if b.cfg.FindPolicy(n.Policy) == nil {
			b.errf(n.Pos, "unknown_policy", "node %s: policy %q is not defined", n.Name, n.Policy)
		}
	}
}

// checkTargetLoads refuses the monitor that takes one host past what all of
// its monitors may send it together.
func (b *builder) checkTargetLoads() {
	if b.opt.ValidateTargets == nil {
		return
	}
	errs := b.opt.ValidateTargets(b.cfg.Monitors)
	for i, err := range errs {
		if err != nil && i < len(b.cfg.Monitors) {
			m := b.cfg.Monitors[i]
			b.errf(m.Pos, "target_load", "%s: %v", m.Name, err)
		}
	}
}

// hashes computes the change-class hashes of a monitor.
func hashes(m *Monitor) (meta, param, def string) {
	hm, hp, hd := sha256.New(), sha256.New(), sha256.New()
	keys := make([]string, 0, len(m.Opts))
	for k := range m.Opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(hd, "type=%s\ntarget=%s\n", m.Type, m.Target)
	if m.UDP != nil {
		fmt.Fprintf(hd, "udp=%s:%d/%s\n", m.UDP.Host, m.UDP.Port, m.UDP.Template)
	}
	fmt.Fprintf(hp, "interval=%s\nretry=%s\ntimeout=%s\nattempts=%d\n", m.Interval, m.Retry, m.Timeout, m.Attempts)
	for _, k := range keys {
		line := k + "=" + m.Opts[k] + "\n"
		switch {
		case metaOpts[k]:
			hm.Write([]byte(line))
		case paramOpts[k]:
			hp.Write([]byte(line))
		default:
			hd.Write([]byte(line))
		}
	}
	sum := func(h interface{ Sum([]byte) []byte }) string { return hex.EncodeToString(h.Sum(nil))[:16] }
	return sum(hm), sum(hp), sum(hd)
}

// ChangeClass orders how much a monitor changed.
type ChangeClass int

const (
	ChangeNone       ChangeClass = iota
	ChangeMeta                   // title, tags...: nothing to reset
	ChangeParams                 // timing, quorum, policy: keep state, reschedule
	ChangeNodes                  // participating nodes changed
	ChangeDefinition             // the check itself changed: start over as PENDING
)

// ClassifyChange compares two versions of a monitor.
func ClassifyChange(old, new *Monitor) ChangeClass {
	switch {
	case old.DefHash != new.DefHash:
		return ChangeDefinition
	case strings.Join(old.Nodes, ",") != strings.Join(new.Nodes, ","):
		return ChangeNodes
	case old.ParamHash != new.ParamHash:
		return ChangeParams
	case old.MetaHash != new.MetaHash:
		return ChangeMeta
	}
	return ChangeNone
}

// rejectRemoved reports team= and tenant=, which are no longer accepted.
func (o *monOpts) rejectRemoved() {
	b, m := o.b, o.m
	if _, ok := m.Opts["team"]; ok {
		b.errf(o.pos("team"), "removed", "team= was removed: use group= and assign that group to a user, or run a second installation")
	}
	if _, ok := m.Opts["tenant"]; ok {
		b.errf(o.pos("tenant"), "removed", "tenant= is not supported")
	}
}

// applyMonitorPolicies sets mute and system-channel policies, and sends
// alerts to the system channels when the chosen policy has none.
func (b *builder) applyMonitorPolicies() {
	for _, m := range b.cfg.Monitors {
		switch {
		case m.Mute:
			m.Policy = MutePolicy
		case m.SystemChannel:
			m.Policy = "system"
		}
		if p := b.cfg.FindPolicy(m.Policy); p != nil && len(p.Chain) == 0 && !p.Mute {
			if sys := b.cfg.FindPolicy("system"); sys != nil && len(sys.Chain) > 0 {
				m.Policy, m.Unrouted = "system", true
			}
		}
	}
}

// CheckKey identifies what a monitor checks and from where: the type, the
// target (host names in lower case), the timeout, the options that change
// the check itself and the nodes. Two monitors with the same key send the
// same requests and judge the answers the same way; "" for push monitors.
func (m *Monitor) CheckKey() string {
	if m.Type == "PUSH" {
		return ""
	}
	target := m.Target
	switch {
	case m.UDP != nil:
		target = strings.ToLower(m.UDP.Host) + "|" + strconv.Itoa(m.UDP.Port) + "|" + m.UDP.Template
	case m.Type == "HTTP":
		if u, err := url.Parse(m.Target); err == nil {
			u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
			target = u.String()
		}
	case m.Type == "TCP":
		if h, p, err := net.SplitHostPort(m.Target); err == nil {
			target = strings.ToLower(h) + "|" + p
		}
	case m.Type == "PING":
		target = strings.ToLower(m.Target)
	}
	var opts []string
	for k, v := range m.Opts {
		if metaOpts[k] || paramOpts[k] || k == "authorized" {
			continue
		}
		opts = append(opts, k+"="+v)
	}
	sort.Strings(opts)
	nodes := append([]string(nil), m.Nodes...)
	sort.Strings(nodes)
	return strings.Join([]string{m.Type, target, m.Timeout.String(), strings.Join(opts, "\x00"), strings.Join(nodes, ",")}, "\x01")
}

// checkSameChecks points out monitors that check exactly what an earlier
// one checks: the target gets every request twice. share=yes on the later
// one uses one result for both; keeping both is fine when they are meant
// to differ only in thresholds or notifications.
func (b *builder) checkSameChecks() {
	first := map[string]*Monitor{}
	shared := map[string]bool{}
	for _, m := range b.cfg.Monitors {
		key := m.CheckKey()
		if key == "" || m.Disabled {
			continue
		}
		prev := first[key]
		if prev == nil {
			first[key] = m
			continue
		}
		shared[key] = true
		if !m.Share {
			b.warnf(m.Pos, "same_check", "%s checks exactly what %s (line %d) checks: add share=yes to use one check for both", m.Name, prev.Name, prev.Pos.Line)
		}
	}
	for _, m := range b.cfg.Monitors {
		if m.Share && !m.Disabled && !shared[m.CheckKey()] {
			b.warnf(m.Pos, "share_unused", "%s: share=yes has no effect, no other monitor checks exactly the same thing", m.Name)
		}
	}
}

// checkParents verifies parent= references: they must name other monitors
// and must not form a loop.
func (b *builder) checkParents() {
	for _, m := range b.cfg.Monitors {
		for _, p := range m.Parents {
			switch {
			case p == m.Name:
				b.errf(m.parentPos, "invalid_value", "%s cannot be its own parent", m.Name)
			case b.cfg.FindMonitor(p) == nil:
				b.errf(m.parentPos, "unknown_parent", "%s: parent %q is not a monitor", m.Name, p)
			}
		}
	}
	// Depth-first search for loops; report each loop once, at the monitor
	// where it was entered.
	const (
		unseen = iota
		active
		done
	)
	state := map[string]int{}
	var visit func(m *Monitor, path []string) bool
	visit = func(m *Monitor, path []string) bool {
		switch state[m.Name] {
		case active:
			b.errf(m.parentPos, "parent_loop", "parent loop: %s", strings.Join(append(path, m.Name), " → "))
			return true
		case done:
			return false
		}
		state[m.Name] = active
		for _, p := range m.Parents {
			if pm := b.cfg.FindMonitor(p); pm != nil && pm != m && visit(pm, append(path, m.Name)) {
				state[m.Name] = done
				return true
			}
		}
		state[m.Name] = done
		return false
	}
	for _, m := range b.cfg.Monitors {
		if state[m.Name] == unseen {
			visit(m, nil)
		}
	}
}

// maint builds a maintenance window:
//
//	name IN MAINT "title" select="tag:site:bj" every=sun start=02:00 duration=2h
//	name IN MAINT "title" select="group:core" at="2026-11-01 22:00" duration=3h
//	name IN MAINT "title" select="host:10.0.0.1" cron="30 2 * * 1-5" duration=30m
func (b *builder) maint(r Record) {
	mt := &Maint{Name: r.Name, Title: r.Name, Pos: r.NamePos, Lines: lines(r.Stmt)}
	if r.TargetOK {
		mt.Title = r.Target
	}
	loc := b.opt.Location
	if loc == nil {
		loc = time.Local
	}
	kinds := 0
	var every string
	startSet := false
	for _, o := range r.Opts {
		var err error
		switch o.Key {
		case "select":
			mt.Select, err = ParseSelector(o.Value)
		case "duration":
			mt.Schedule.Duration, err = tunables.ParseDuration(o.Value)
			if err == nil && (mt.Schedule.Duration <= 0 || mt.Schedule.Duration > schedule.MaxDuration) {
				err = fmt.Errorf("duration must be between 1m and %v", schedule.MaxDuration)
			}
		case "at":
			kinds++
			mt.Schedule.At, err = schedule.ParseAt(o.Value, loc)
		case "every":
			kinds++
			every = o.Value
			err = schedule.ParseEvery(o.Value, &mt.Schedule)
		case "start":
			startSet = true
			mt.Schedule.Start, err = schedule.ParseClock(o.Value)
		case "cron":
			kinds++
			mt.Schedule.Cron, err = schedule.ParseCron(o.Value)
		case "notify":
			mt.Notify, err = parseBoolOpt(o.Value)
		default:
			err = fmt.Errorf("unknown MAINT option %s", o.Key)
		}
		if err != nil {
			b.errf(o.Pos, "invalid_value", "%s: %v", o.Key, err)
		}
	}
	switch {
	case mt.Select.Empty():
		b.errf(r.NamePos, "missing_option", "MAINT %s needs select= (which monitors)", r.Name)
	case mt.Schedule.Duration == 0:
		b.errf(r.NamePos, "missing_option", "MAINT %s needs duration=", r.Name)
	case kinds != 1:
		b.errf(r.NamePos, "invalid_value", "MAINT %s needs exactly one of at=, every= or cron=", r.Name)
	case every != "" && !startSet:
		b.errf(r.NamePos, "missing_option", "MAINT %s: every= needs start=HH:MM", r.Name)
	}
	for _, m := range b.cfg.Monitors {
		if mt.Select.Match(m) {
			mt.Monitors = append(mt.Monitors, m.Name)
		}
	}
	if !mt.Select.Empty() && len(mt.Monitors) == 0 {
		b.warnf(r.NamePos, "empty_select", "MAINT %s selects no monitor", r.Name)
	}
	b.cfg.Maints = append(b.cfg.Maints, mt)
}

// composite reads members= and min= of a COMPOSITE monitor, which is judged
// from the states of other monitors and takes no check options.
func (b *builder) composite(m *Monitor, r Record) {
	m.membersPos = r.NamePos
	for k := range m.Opts {
		if !metaOpts[k] && !paramOpts[k] && k != "members" && k != "need" {
			b.errf(r.NamePos, "invalid_option", "%s: a COMPOSITE monitor takes no %s= (it is judged from members=, and need= says how many must be up)", m.Name, k)
		}
	}
	seen := map[string]bool{}
	for _, n := range strings.Split(m.Opts["members"], ",") {
		if n = strings.TrimSpace(n); n == "" || seen[n] {
			continue
		}
		seen[n] = true
		m.Members = append(m.Members, n)
	}
	if len(m.Members) == 0 {
		b.errf(r.NamePos, "invalid_option", "%s: a COMPOSITE monitor needs members=a,b,c", m.Name)
		return
	}
	if v, ok := m.Opts["need"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > len(m.Members) {
			b.errf(r.NamePos, "invalid_value", "%s: need must be a number from 1 to %d (the members)", m.Name, len(m.Members))
			return
		}
		m.MembersNeed = n
	}
}

// checkMembers verifies members=: they must name other monitors, and
// composites must not contain each other.
func (b *builder) checkMembers() {
	for _, m := range b.cfg.Monitors {
		for _, n := range m.Members {
			switch {
			case n == m.Name:
				b.errf(m.membersPos, "invalid_value", "%s cannot be its own member", m.Name)
			case b.cfg.FindMonitor(n) == nil:
				b.errf(m.membersPos, "unknown_member", "%s: member %q is not a monitor", m.Name, n)
			}
		}
	}
	state := map[string]int{} // 1 = on the path, 2 = done
	var visit func(m *Monitor, path []string) bool
	visit = func(m *Monitor, path []string) bool {
		switch state[m.Name] {
		case 1:
			b.errf(m.membersPos, "member_loop", "members loop: %s", strings.Join(append(path, m.Name), " → "))
			return true
		case 2:
			return false
		}
		state[m.Name] = 1
		for _, n := range m.Members {
			if mm := b.cfg.FindMonitor(n); mm != nil && mm != m && visit(mm, append(path, m.Name)) {
				state[m.Name] = 2
				return true
			}
		}
		state[m.Name] = 2
		return false
	}
	for _, m := range b.cfg.Monitors {
		if state[m.Name] == 0 && len(m.Members) > 0 {
			visit(m, nil)
		}
	}
}

// How short and how long a check's timing may be. Below the floor a check
// hammers the service it watches (or, for a timeout, fails every time);
// above the ceiling it holds a connection for hours or never runs.
const (
	minEvery   = time.Second
	maxEvery   = 30 * 24 * time.Hour
	minRetry   = 500 * time.Millisecond
	minTimeout = 100 * time.Millisecond
	maxTimeout = 10 * time.Minute
)

// Bounds of the other times and lists a record takes.
const (
	maxPeriod  = 366 * 24 * time.Hour // a job that runs once a year
	maxGrace   = 30 * 24 * time.Hour
	maxChain   = 50 // channels of one policy or one escalation step
	maxSteps   = 10 // escalation steps
	maxWindows = 10 // of a status page: each is computed for its visitors
)

// policySpans are the bounds of a policy's times; 0 turns each of them off.
var policySpans = map[string][2]time.Duration{
	"repeat":        {time.Minute, 7 * 24 * time.Hour},
	"delay":         {time.Second, 24 * time.Hour},
	"reopen-window": {time.Second, 24 * time.Hour},
	"ack-expire":    {time.Minute, 30 * 24 * time.Hour},
}

// peerFloor is the shortest time after which a node can be called
// unreachable: the nodes check each other every cluster.peer-interval, and
// one check that comes late must not raise an alert.
func (b *builder) peerFloor() time.Duration {
	return 2 * b.cfg.Tunables.Duration("cluster.peer-interval")
}

func (b *builder) tooSoon(p Pos, name string, d time.Duration) {
	b.errf(p, "out_of_range", "%s %s is too short: the nodes check each other every %s (cluster.peer-interval), so it must be at least %s", name, d,
		b.cfg.Tunables.Duration("cluster.peer-interval"), b.peerFloor())
}

// within reports a time outside its bounds, and says whether it is inside.
func (b *builder) within(pos Pos, name string, d, lo, hi time.Duration) bool {
	if d < lo || d > hi {
		b.errf(pos, "out_of_range", "%s %s is out of range: it must be between %s and %s", name, d, lo, hi)
		return false
	}
	return true
}

// atMost reports a list with too many entries.
func (b *builder) atMost(pos Pos, name string, n, limit int) bool {
	if n > limit {
		b.errf(pos, "out_of_range", "%s has %d entries: at most %d", name, n, limit)
		return false
	}
	return true
}

// span reports an interval, retry or timeout outside its bounds. It says
// whether the value is usable.
func (b *builder) span(pos Pos, name string, d time.Duration) bool {
	lo, hi := minEvery, maxEvery
	switch name {
	case "timeout":
		lo, hi = minTimeout, maxTimeout
	case "retry":
		lo = minRetry // a retry follows a failure and attempts is at most 100
	}
	if d < lo || d > hi {
		b.errf(pos, "out_of_range", "%s %s is out of range: it must be between %s and %s", name, d, lo, hi)
		return false
	}
	return true
}
