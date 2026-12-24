package config

import "strings"

// A member of a cluster runs the master's file. When the two are not the
// same release, the file may hold a record, an option or a setting the
// member does not know. Refusing the whole file for it, as the machine the
// file is written on must, would leave the member on an old configuration
// for as long as that one record exists, or without any after a restart.
// LoadUsable sets aside what cannot be read and nothing else, and says what
// it was.

// Aside is a part of the file this release could not read.
type Aside struct {
	Name   string // the record's name, or the directive ("$SET")
	Type   string // as written: MQTT, CHANNEL, POLICY...
	Option string // the one option left out; "" when it is the whole record
	Reason string // the first thing that was wrong with it
	Code   string // the code of that error
	// Monitor: the record is a check, which this release does not run.
	Monitor bool
}

// asideReasonMax bounds a reason: it is shown and logged.
const asideReasonMax = 300

// asidePasses bounds the attempts at a usable file: each one goes a step
// further with the records that still have errors.
const asidePasses = 6

// How far a record has been set aside.
const (
	asideOption  = iota + 1 // some of its options are left out
	asideStandIn            // a stand-in with its common options takes its name
	asideBare               // a stand-in with nothing but the name
	asideGone               // only the comment is left
)

// referenceErrors are the errors about a name another record should have.
var referenceErrors = map[string]bool{"unknown_member": true, "unknown_parent": true, "unknown_channel": true, "unknown_period": true,
	"unknown_policy": true, "unknown_node": true, "unknown_ref": true, "member_loop": true, "parent_loop": true}

type asidePlan struct {
	stage  int
	drop   map[string]bool
	reason string
	code   string
}

// standInOpts are the options a stand-in keeps, so that the groups, parents,
// policies and maintenance windows that name the monitor still find it.
var standInOpts = map[string]bool{"title": true, "description": true, "tags": true, "group": true, "device": true, "was": true,
	"policy": true, "parent": true, "nodes": true, "region": true, "mute": true, "system-channel": true}

// channelStandInOpts are the same for a channel.
var channelStandInOpts = map[string]bool{"period": true, "retries": true, "rate": true, "system": true, "report": true}

// LoadUsable is Load for a file written by another release. It returns the
// usable file and what was set aside; the lines in cfg are those of src. A file whose header, sections or
// syntax cannot be read has no usable part: cfg is nil and diags say why.
func LoadUsable(path string, src []byte, opt Options) (*File, *Config, []Aside, []Diagnostic) {
	orig, diags := Parse(path, src)
	cfg, more := orig.Config(opt)
	if diags = append(diags, more...); !HasErrors(diags) {
		return orig, cfg, nil, diags
	}
	plans := map[int]*asidePlan{}
	first, written := diags, cfg
	f, owner := orig, identityOwner(orig)
	for range asidePasses {
		if !planAside(f, owner, diags, plans) {
			return orig, nil, nil, first
		}
		f, owner = renderAside(orig, plans)
		var lexed []Diagnostic
		f, lexed = Parse(path, f.src)
		cfg, more = f.Config(opt)
		if diags = append(lexed, more...); !HasErrors(diags) {
			numberAs(cfg, orig, owner)
			return f, cfg, markAside(orig, written, cfg, plans), diags
		}
	}
	return orig, nil, nil, first
}

// numberAs gives the records of a usable file the lines they have in the
// file as it was written, which is the text people are shown.
func numberAs(cfg *Config, orig *File, owner map[int]int) {
	at := func(p *Pos, lines *[2]int) {
		if i, ok := owner[p.Line]; ok {
			s := &orig.Stmts[i]
			p.Line, *lines = s.StartLine, [2]int{s.StartLine, s.EndLine}
		}
	}
	for _, x := range cfg.Monitors {
		at(&x.Pos, &x.Lines)
	}
	for _, x := range cfg.Channels {
		at(&x.Pos, &x.Lines)
	}
	for _, x := range cfg.Policies {
		at(&x.Pos, &x.Lines)
	}
	for _, x := range cfg.Nodes {
		at(&x.Pos, &x.Lines)
	}
	for _, x := range cfg.StatusPages {
		at(&x.Pos, &x.Lines)
	}
	for _, x := range cfg.Maints {
		at(&x.Pos, &x.Lines)
	}
	for _, x := range cfg.Periods {
		at(&x.Pos, &x.Lines)
	}
}

// stmtOpts views a record or a $SET line as a type and its options.
func stmtOpts(s *Stmt) (typ string, opts []Opt, r Record, ok bool) {
	if len(s.Tokens) == 0 {
		return "", nil, r, false
	}
	if s.isDirective() {
		d := s.directive()
		if d.Name != "SET" {
			return "", nil, r, false
		}
		for _, t := range d.Args {
			if k, v, isOpt := t.option(); isOpt {
				opts = append(opts, Opt{Key: k, Value: v, Pos: t.Pos})
			}
		}
		return "$SET", opts, r, true
	}
	r, bad := s.record()
	if bad != nil || r.Type == "SOA" {
		return "", nil, r, false
	}
	return r.Type, r.Opts, r, true
}

// identityOwner maps each line of the file to its statement.
func identityOwner(f *File) map[int]int {
	m := map[int]int{}
	for i, s := range f.Stmts {
		for l := s.StartLine; l <= s.EndLine; l++ {
			m[l] = i
		}
	}
	return m
}

// planAside takes the errors of one pass and decides what to leave out next.
// It reports false when an error has no answer but refusing the file.
func planAside(f *File, owner map[int]int, diags []Diagnostic, plans map[int]*asidePlan) bool {
	byLine := map[int]*Stmt{}
	for i := range f.Stmts {
		for l := f.Stmts[i].StartLine; l <= f.Stmts[i].EndLine; l++ {
			byLine[l] = &f.Stmts[i]
		}
	}
	// A record that names one this release cannot read is fine as soon as
	// that one has its stand-in: references are judged last.
	last := true
	for _, d := range diags {
		last = last && (d.Severity != SevError || referenceErrors[d.Code])
	}
	moved := map[int]bool{} // one step per statement and pass
	for _, d := range diags {
		if d.Severity != SevError || (!last && referenceErrors[d.Code]) {
			continue
		}
		i, known := owner[d.Pos.Line]
		s := byLine[d.Pos.Line]
		if !known || s == nil {
			return false
		}
		typ, opts, _, ok := stmtOpts(s)
		if !ok {
			return false
		}
		p := plans[i]
		if p == nil {
			p = &asidePlan{drop: map[string]bool{}, reason: d.Msg, code: d.Code}
			plans[i] = p
		}
		if option := failedOption(typ, opts, d); option != "" {
			p.stage = max(p.stage, asideOption)
			p.drop[option], moved[i] = true, true
			continue
		}
		if moved[i] {
			continue
		}
		moved[i] = true
		switch {
		case typ == "$SET", typ == "NODE", typ == "POLICY", p.stage >= asideGone:
			return false // nothing can stand in for these
		case d.Code == "duplicate_name", d.Code == "invalid_name", !standsIn(typ):
			p.stage = asideGone
		case p.stage < asideStandIn:
			p.stage = asideStandIn
		default:
			p.stage++
		}
	}
	return true
}

// failedOption is the single option an error is about, for the records that
// mean the same without it. A maintenance window or a status page without
// one of its options would hide or show more than was written, so those are
// left out whole.
func failedOption(typ string, opts []Opt, d Diagnostic) string {
	switch {
	case typ == "CHANNEL" && d.Code == "unknown_period":
		return "period" // its period could not be read: deliver at any time
	case typ != "$SET" && typ != "NODE" && typ != "POLICY":
		return ""
	}
	for _, o := range opts {
		if o.Pos == d.Pos {
			return o.Key
		}
	}
	return ""
}

// standsIn says whether other records may name this one, so that something
// has to keep its name. A type this release does not know is most likely a
// kind of check; the names kept for later kinds of records are not.
func standsIn(typ string) bool {
	switch typ {
	case "STATUSPAGE", "MAINT", "PERIOD", "TEAM":
		return false
	}
	return !reservedTypes[typ]
}

// renderAside writes the file with the planned records set aside. What was
// written stays in the file as a comment, so nothing is lost when this copy
// becomes the master's file. The map gives each line its statement in orig.
func renderAside(orig *File, plans map[int]*asidePlan) (*File, map[int]int) {
	var out []string
	owner := map[int]int{}
	src, eol := orig.lines(), orig.eol()
	at := map[int]int{} // start line → statement
	for i, s := range orig.Stmts {
		at[s.StartLine] = i
	}
	add := func(i int, line string) {
		out = append(out, line)
		if i >= 0 {
			owner[len(out)] = i
		}
	}
	for l := 1; l <= len(src); l++ {
		i, starts := at[l]
		if !starts {
			add(-1, src[l-1])
			continue
		}
		s := &orig.Stmts[i]
		p := plans[i]
		if p != nil {
			add(-1, ";; set aside, this release cannot read it: "+asideReason(p.reason)+eol)
		}
		for ; l <= s.EndLine; l++ {
			if p == nil {
				add(i, src[l-1])
			} else {
				add(-1, "; "+src[l-1])
			}
		}
		l--
		if p != nil {
			if line := standIn(s, p); line != "" {
				add(i, line+eol)
			}
		}
	}
	f := &File{Path: orig.Path, src: []byte(strings.Join(out, "\n"))}
	return f, owner
}

// standIn is the line written in place of a statement ("" = none).
func standIn(s *Stmt, p *asidePlan) string {
	typ, opts, r, ok := stmtOpts(s)
	if !ok || p.stage == asideGone {
		return ""
	}
	if p.stage == asideOption {
		var kept []Opt
		for _, o := range opts {
			if !p.drop[o.Key] {
				kept = append(kept, o)
			}
		}
		if typ != "$SET" {
			return RecordSpec{Name: r.Name, Interval: r.Interval, Type: r.Type, Target: r.Target, Opts: kept}.Render()
		}
		if len(kept) == 0 {
			return ""
		}
		line := "$SET"
		for _, o := range kept {
			line += " " + o.Key + "=" + quote(o.Value)
		}
		return line
	}
	keep, spec := standInOpts, RecordSpec{Name: r.Name, Interval: r.Interval, Type: "MANUAL", Opts: []Opt{{Key: "status", Value: "up"}, {Key: "disabled", Value: "yes"}}}
	if typ == "CHANNEL" {
		// Delivers nothing: whoever loads the file sees Aside first.
		keep, spec = channelStandInOpts, RecordSpec{Name: r.Name, Type: "CHANNEL", Target: "webhook", Opts: []Opt{{Key: "url", Value: "https://set-aside.invalid/"}}}
	}
	if p.stage == asideStandIn {
		for _, o := range opts {
			if keep[o.Key] && !p.drop[o.Key] {
				spec.Opts = append(spec.Opts, o)
			}
		}
	} else {
		spec.Interval = ""
	}
	return spec.Render()
}

// markAside lists what was set aside, in the order of the file, and marks
// the stand-ins in cfg so that they are not taken for checks
// somebody paused or for a channel that works. written is the model of the
// file as it was: a stand-in shows the type and target of its check, and
// has its hash, by which the other machines know what a result is about.
func markAside(orig *File, written, cfg *Config, plans map[int]*asidePlan) []Aside {
	var out []Aside
	for i := range orig.Stmts {
		p := plans[i]
		if p == nil {
			continue
		}
		typ, opts, r, _ := stmtOpts(&orig.Stmts[i])
		a := Aside{Name: r.Name, Type: typ, Reason: asideReason(p.reason), Code: p.code}
		if typ == "$SET" {
			a.Name = "$SET"
		}
		if p.stage == asideOption {
			for _, o := range opts {
				if p.drop[o.Key] {
					a.Option = o.Key
					out = append(out, a)
				}
			}
			continue
		}
		a.Monitor = typ != "CHANNEL" && standsIn(typ)
		out = append(out, a)
		if p.stage == asideGone {
			continue
		}
		if typ == "CHANNEL" {
			if c := cfg.FindChannel(r.Name); c != nil {
				c.Aside = &a
			}
		} else if m := cfg.FindMonitor(r.Name); m != nil {
			m.Aside, m.Disabled = &a, false
			if w := written.FindMonitor(r.Name); w != nil && w.Type != "PUSH" && w.Type != "COMPOSITE" {
				m.Type, m.Written, m.Target, m.Opts, m.UDP = w.Type, w.Written, w.Target, w.Opts, w.UDP
				m.DefHash, m.ParamHash, m.MetaHash = w.DefHash, w.ParamHash, w.MetaHash
			}
			for _, o := range opts {
				if o.Key == "disabled" {
					m.Disabled, _ = parseBoolOpt(o.Value)
				}
			}
		}
	}
	return out
}

// asideReason makes a reason fit one line of bounded length.
func asideReason(s string) string {
	s = strings.Map(func(c rune) rune {
		if c < 0x20 || c == 0x7f || c == 0x2028 || c == 0x2029 {
			return ' '
		}
		return c
	}, s)
	if r := []rune(s); len(r) > asideReasonMax {
		s = string(r[:asideReasonMax]) + "…"
	}
	return s
}

// Label is the short form: the record's name, with the option when only
// that was left out.
func (a Aside) Label() string {
	if a.Option != "" {
		return a.Name + " " + a.Option + "="
	}
	return a.Name
}

// Release reports whether a newer release would read the record.
func (a Aside) Release() bool { return a.Code != "env_not_allowed" && a.Code != "unknown_secret" }

// Advice says why this server leaves the record out and what helps: a
// variable or a secret that only this machine lacks is no matter of its
// release.
func (a Aside) Advice() string {
	if !a.Release() {
		return "left out on this machine: " + a.Reason
	}
	return "this release cannot read it (" + a.Reason + "): upgrade Unagikuma on this machine"
}

// String names what was set aside, for a log.
func (a Aside) String() string {
	if a.Option != "" {
		return a.Label()
	}
	return a.Name + " (" + a.Type + ")"
}
