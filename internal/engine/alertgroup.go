package engine

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/observation"
)

// One cause, one message. The services of a machine that fail together
// are told in one message that lists them all, and so are machines that
// fail in the same moment; the reminders, escalations and the end of such
// a group are one message each as well.
//
// Every notice is still planned, counted and stored for its own incident
// (see plan.go). Before it is sent it is held for as long as there is an
// open question about its machine: a service that was just asked, or one
// whose failure is still being confirmed. A service that fails alone has
// none and is told at once. When the questions are answered, or after
// notify.group-wait, the held notices of the machine become one.
//
// The incidents told together keep the group's id (IncidentState.Group).
// It is the incident id receivers such as PagerDuty see, from the first
// message to the last, so the end closes what the beginning opened, and
// only the last service that is back sends it.

func (e *Engine) groupWait() time.Duration { return e.cfg.Tunables.Duration("notify.group-wait") }

// noticeClass says which notices may become one.
type noticeClass int

const (
	classProblem noticeClass = iota // PROBLEM, REOPEN
	classAgain                      // REPEAT
	classEscalate
	classBack // RECOVERY
)

func classOfNotice(kind string) noticeClass {
	switch NoticeKind(kind) {
	case NoticeRepeat:
		return classAgain
	case NoticeEscalate:
		return classEscalate
	case NoticeRecovery:
		return classBack
	}
	return classProblem
}

// groupFor is who receives a message: notices merge only within it.
type groupFor struct {
	policy, chain string
	low           bool
}

// unit is a set of held notices that may become one message: those of one
// machine, or of one group already told.
type unit struct {
	groupFor
	class   noticeClass
	group   string // the group it belongs to, "" for a new one
	machine string
	ins     []*Intent
}

func (u *unit) oldest() time.Time {
	t := u.ins[0].held
	for _, in := range u.ins[1:] {
		if in.held.Before(t) {
			t = in.held
		}
	}
	return t
}

// toldGroup is what the last message about a group said.
type toldGroup struct {
	at    time.Time
	part  time.Time       // the last message about a part of it being back
	named map[string]bool // monitors it named as not confirmed yet
}

// hold keeps a new notice back until its machine is judged.
func (e *Engine) hold(in *Intent, inc *Incident, now time.Time) {
	if e.groupWait() <= 0 || in.System || in.Message.DryRun || inc.State.Drill || inc.Kind != IncidentNormal && inc.Kind != IncidentLow {
		return
	}
	in.held, e.holding = now, true
}

// holdRestored holds the notices a restart interrupted before they were
// told.
func (e *Engine) holdRestored(now time.Time) {
	for _, in := range e.intents {
		inc := e.incidents[in.IncidentID]
		if inc == nil || in.Message.Group != nil || in.Kind == "DIGEST" || len(in.Delivery.Steps) == 0 || in.Delivery.Pos() > 0 || !untouched(in) {
			continue
		}
		e.hold(in, inc, now)
	}
}

// about lists the incidents a notice tells of.
func (in *Intent) about() []int64 {
	if in.IncidentID == 0 {
		return in.Covers
	}
	return append([]int64{in.IncidentID}, in.Covers...)
}

// monitors names the monitors a notice tells of.
func (in *Intent) monitors() []string {
	if in.Message.Group != nil {
		return in.Message.Group.Monitors()
	}
	if in.Message.Monitor == "" {
		return nil
	}
	return []string{in.Message.Monitor}
}

// groupView is the incidents of each group told, and which of the groups a
// machine belongs to.
type groupView struct {
	members map[string][]*Incident
	live    map[string]bool                // someone was told and it is not over
	at      map[groupFor]map[string]string // machine → its live group
}

func (e *Engine) groupsNow() *groupView {
	v := &groupView{members: map[string][]*Incident{}, live: map[string]bool{}, at: map[groupFor]map[string]string{}}
	for _, inc := range e.incidents {
		if inc.State.Group != "" {
			v.members[inc.State.Group] = append(v.members[inc.State.Group], inc)
		}
	}
	h := e.machines()
	for g, incs := range v.members {
		slices.SortFunc(incs, func(a, b *Incident) int { return cmp.Compare(a.ID, b.ID) })
		for _, inc := range incs {
			if !inc.State.Open() || !inc.State.told() {
				continue
			}
			v.live[g] = true
			k := groupFor{policy: inc.Policy, low: inc.State.Low}
			if v.at[k] == nil {
				v.at[k] = map[string]string{}
			}
			if key := h.of[inc.Monitor]; key != "" {
				v.at[k][key] = g
			}
		}
	}
	for g := range e.told {
		if len(v.members[g]) == 0 {
			delete(e.told, g)
		}
	}
	return v
}

// releaseInTurn is releaseGroups for the loop, which comes by after every
// result: with thousands of notices held, going through them takes a while,
// and then the loop does other work for four times as long, though never
// for more than the tenth of a second after which it looks at them anyway.
func (e *Engine) releaseInTurn(now time.Time) {
	begun := time.Now()
	if begun.Before(e.releaseAgain) {
		return
	}
	e.releaseGroups(now)
	took := time.Since(begun)
	e.releaseAgain = begun.Add(took + min(4*took, 100*time.Millisecond))
}

// releaseGroups turns held notices into messages once nothing is open
// about their machines.
func (e *Engine) releaseGroups(now time.Time) {
	if !e.holding {
		return
	}
	v := e.groupsNow()
	units := e.heldUnits(v)
	fresh := map[groupFor][]*unit{}
	var order []groupFor
	var over []string
	for _, u := range units {
		switch {
		case u.group == "" && u.class != classProblem:
			letGo(u.ins) // told on its own, it ends on its own
		case u.group == "":
			if now.Sub(u.oldest()) >= e.groupWait() || !e.openQuestions(u, now) {
				if fresh[u.groupFor] == nil {
					order = append(order, u.groupFor)
				}
				fresh[u.groupFor] = append(fresh[u.groupFor], u)
			}
		case u.class == classProblem:
			e.joinGroup(u, v, now)
		case u.class == classBack:
			if e.groupBack(u, v.members[u.group], now) {
				over = append(over, u.group)
			}
		default:
			if now.Sub(u.oldest()) >= e.groupWait() || !e.othersDue(u, v.members[u.group], now) {
				e.tellGroup(u, nil, now)
			}
		}
	}
	for _, k := range order {
		e.releaseFresh(k, fresh[k], now)
	}
	for _, g := range over {
		for _, inc := range v.members[g] {
			inc.State.Group = ""
			e.saveIncident(inc)
		}
		delete(e.told, g)
	}
	e.holding = false
	for _, in := range e.intents {
		if !in.held.IsZero() {
			e.holding = true
			return
		}
	}
}

func letGo(ins []*Intent) {
	for _, in := range ins {
		in.held = time.Time{}
	}
}

// heldUnits sorts the held notices by what may become one message, oldest
// first.
func (e *Engine) heldUnits(v *groupView) []*unit {
	type key struct {
		groupFor
		class          noticeClass
		group, machine string
	}
	byKey := map[key]*unit{}
	var out []*unit
	for _, in := range e.pendingIntents() {
		if in.held.IsZero() {
			continue
		}
		inc := e.incidents[in.IncidentID]
		if inc == nil {
			in.held = time.Time{}
			continue
		}
		k := key{groupFor: groupFor{in.Policy, strings.Join(in.Chain, "\x00"), inc.State.Low}, class: classOfNotice(in.Kind)}
		k.group = inc.State.Group
		if k.class == classProblem {
			k.group = e.groupToJoin(inc, v)
		}
		if k.group == "" {
			k.machine = cmp.Or(e.machines().of[inc.Monitor], "monitor:"+inc.Monitor)
		}
		u := byKey[k]
		if u == nil {
			u = &unit{groupFor: k.groupFor, class: k.class, group: k.group, machine: k.machine}
			byKey[k] = u
			out = append(out, u)
		}
		u.ins = append(u.ins, in)
	}
	return out
}

// groupToJoin is the group a new failure belongs to, "" when it is news of
// its own: one the group's message already named, one that failed before
// in it, or one more service of a machine nothing of which is left.
func (e *Engine) groupToJoin(inc *Incident, v *groupView) string {
	if g := inc.State.Group; v.live[g] {
		return g
	}
	g := v.at[groupFor{policy: inc.Policy, low: inc.State.Low}][e.machines().of[inc.Monitor]]
	if g == "" {
		return ""
	}
	if t := e.told[g]; t != nil && t.named[inc.Monitor] || e.nothingLeft(inc.Monitor) {
		return g
	}
	return ""
}

// nothingLeft reports whether every other service of a monitor's machine
// is down.
func (e *Engine) nothingLeft(name string) bool {
	m := e.monitors[name]
	if m == nil {
		return false
	}
	others := e.othersOn(m)
	for _, n := range others {
		if rt := e.states[n]; rt == nil || rt.State.Avail != StatusCritical {
			return false
		}
	}
	return len(others) > 1
}

// openQuestions reports whether another service of a new unit's machine
// may still turn out to have failed with it.
func (e *Engine) openQuestions(u *unit, now time.Time) bool {
	first := e.incidents[u.ins[0].IncidentID]
	m := e.monitors[first.Monitor]
	if m == nil || u.low {
		return false
	}
	since := now
	if rt := e.states[m.Name]; rt != nil && !rt.FailSince.IsZero() {
		since = rt.FailSince
	}
	wait := e.groupWait()
	pol := e.policy(u.policy)
	for _, n := range e.othersOn(m) {
		o, rt := e.monitors[n], e.states[n]
		if rt == nil || !samePolicy(o.Policy, u.policy) || e.inMaint(n) {
			continue
		}
		inc := e.byMonitor[n]
		switch {
		case !rt.asking.IsZero(): // asked, no answer yet
			return true
		case rt.State.Avail != StatusCritical:
		case !rt.State.Hard || rt.Dep != nil && !rt.Unreachable: // not confirmed, or waiting for its parent
			if !rt.FailSince.Before(since.Add(-wait)) {
				return true
			}
		case inc != nil && inc.State.Open() && inc.State.NotifyCount == 0 && !inc.State.quiet(now) &&
			!now.Add(wait).Before(inc.State.HardAt.Add(pol.Notify.Delay)): // its own notice is due any moment (delay=)
			return true
		}
	}
	return false
}

func samePolicy(a, b string) bool { return cmp.Or(a, "default") == cmp.Or(b, "default") }

// releaseFresh tells new failures. The first is told at once; those that
// follow within notify.group-wait are gathered for the rest of it, so that
// a switch that takes ten machines with it is two messages and not ten.
func (e *Engine) releaseFresh(k groupFor, units []*unit, now time.Time) {
	wait := e.groupWait()
	oldest, all := now, &unit{groupFor: k}
	for _, u := range units {
		if t := u.oldest(); t.Before(oldest) {
			oldest = t
		}
		all.ins = append(all.ins, u.ins...)
	}
	if now.Sub(e.lastFresh[k]) < wait && now.Sub(oldest) < wait {
		return
	}
	e.lastFresh[k] = now
	e.tellGroup(all, nil, now)
}

// joinGroup tells of a failure that belongs to a group already told.
func (e *Engine) joinGroup(u *unit, v *groupView, now time.Time) {
	t := e.told[u.group]
	rest := u.ins[:0:0]
	for _, in := range u.ins {
		inc := e.incidents[in.IncidentID]
		if t == nil || !t.named[inc.Monitor] || !e.addToTold(u.group, inc, v.members[u.group], now) {
			rest = append(rest, in)
			continue
		}
		delete(t.named, inc.Monitor)
		e.replaced(in, now, "the message about the machine named it")
	}
	if u.ins = rest; len(rest) == 0 {
		return
	}
	if t != nil && e.nothingLeft(e.incidents[rest[0].IncidentID].Monitor) {
		// The machine is known to be gone: what else is missing because of
		// that is worth a line, not an alarm.
		if now.Sub(t.at) < e.cfg.Tunables.Duration("notify.group-interval") {
			return
		}
	} else if now.Sub(u.oldest()) < e.groupWait() && e.openQuestions(u, now) {
		return
	}
	e.tellGroup(u, nil, now)
}

// addToTold counts an incident as told by a message that named it. It
// reports false when that message reached nobody.
func (e *Engine) addToTold(group string, inc *Incident, members []*Incident, now time.Time) bool {
	for _, in := range e.intents {
		if g := in.Message.Group; g != nil && in.Message.GlobalIncidentID == group && classOfNotice(in.Kind) == classProblem {
			in.Covers = append(in.Covers, inc.ID)
			_ = e.deps.Sink.SaveIntent(in)
			inc.State.Group, inc.State.LastNotifyAt = group, now
			e.saveIncident(inc)
			return true
		}
	}
	if !slices.ContainsFunc(members, func(m *Incident) bool { return m.State.told() }) {
		return false
	}
	inc.State.Group, inc.State.LastNotifyAt = group, now
	inc.State.Delivered()
	e.saveIncident(inc)
	return true
}

// othersDue reports whether the same notice of another incident of the
// group is due within notify.group-wait.
func (e *Engine) othersDue(u *unit, members []*Incident, now time.Time) bool {
	soon, pol := now.Add(e.groupWait()), e.policy(u.policy)
	have, step := map[int64]bool{}, 0
	for _, in := range u.ins {
		have[in.IncidentID] = true
		step = max(step, e.incidents[in.IncidentID].State.Escalated)
	}
	for _, inc := range members {
		s := &inc.State
		if have[inc.ID] || !s.Open() || s.Acked || now.Before(s.SilencedUntil) || e.maintenanceIncident(inc) || e.pausedIncident(inc) {
			continue
		}
		if u.class == classEscalate {
			if s.Escalated < step && s.Escalated < len(pol.Escalate) && !soon.Before(s.OpenedAt.Add(pol.Escalate[s.Escalated].After)) {
				return true
			}
			continue
		}
		if m := pol.Notify.max(s.Low); (m == 0 || s.NotifyCount < m) && pol.Notify.Repeat > 0 && !soon.Before(s.LastNotifyAt.Add(pol.Notify.Repeat)) {
			return true
		}
	}
	return false
}

// groupBack tells that services of a group are back. All of them: at once,
// and the group is over (true). A part: after a while, for a machine that
// starts brings its services back one by one, and as news about a problem
// that goes on.
func (e *Engine) groupBack(u *unit, members []*Incident, now time.Time) bool {
	var down []*Incident
	for _, inc := range members {
		if inc.State.Open() || !inc.State.SummaryDue.IsZero() {
			down = append(down, inc)
		}
	}
	if len(down) == 0 {
		e.tellGroup(u, nil, now)
		return true
	}
	t := e.told[u.group]
	if now.Sub(u.oldest()) < 2*e.groupWait() || t != nil && now.Sub(t.part) < e.cfg.Tunables.Duration("notify.group-interval") {
		return false
	}
	e.tellGroup(u, down, now)
	return false
}

// tellGroup replaces held notices by one message about all of them. down
// are the services still down when u's are back.
func (e *Engine) tellGroup(u *unit, down []*Incident, now time.Time) {
	kind := u.ins[0].Kind
	in := &Intent{Seq: u.ins[0].Seq, Kind: kind, Policy: u.policy, Chain: u.ins[0].Chain, Evidence: u.ins[0].Evidence,
		CreatedAt: u.ins[0].CreatedAt, DueAt: now, obs: u.ins[0].obs}
	incs := make([]*Incident, 0, len(u.ins))
	for _, o := range u.ins {
		incs = append(incs, e.incidents[o.IncidentID])
		in.Seq = max(in.Seq, o.Seq)
		if o.CreatedAt.Before(in.CreatedAt) {
			in.CreatedAt = o.CreatedAt
		}
	}
	group := u.group
	var before *Incident
	if group == "" {
		if u.class == classProblem && !u.low {
			before = e.toldBefore(incs, u.policy)
		}
		if before != nil {
			// The message goes on with the problem that was told: a service
			// that keeps alerts by their id gets one, and one end for it.
			group = before.GlobalID
		}
		group = cmp.Or(group, incs[0].GlobalID, "group-"+newID())
	}
	tell := incs
	if down != nil {
		in.Kind, tell = string(NoticeRepeat), down
	}
	in.IncidentID, in.Covers = tell[0].ID, nil
	for _, inc := range tell[1:] {
		in.Covers = append(in.Covers, inc.ID)
	}
	in.Message = u.ins[0].Message
	in.Message.Kind, in.Message.IncidentID, in.Message.GlobalIncidentID, in.Message.Count = in.Kind, in.IncidentID, group, in.Seq
	alone := e.describe(in, incs, down, now)
	if alone && u.group == "" {
		// One service, and nothing else of its machine: its own message.
		letGo(u.ins)
		return
	}
	t := e.told[group]
	if t == nil {
		t = &toldGroup{named: map[string]bool{}}
		e.told[group] = t
	}
	if down != nil {
		t.part = now
	} else if class := classOfNotice(kind); class != classBack {
		t.at = now
		if g := in.Message.Group; g != nil && class == classProblem {
			for _, h := range g.Hosts {
				for _, p := range h.Pending {
					t.named[p.Monitor] = true
				}
			}
		}
		for _, inc := range incs {
			// They were told together: the next reminder is one again.
			inc.State.Group = group
			if class != classEscalate {
				inc.State.LastNotifyAt = now
			}
			e.saveIncident(inc)
		}
		if before != nil {
			before.State.Group, before.State.LastNotifyAt = group, now
			e.saveIncident(before)
		}
	}
	for i, o := range u.ins {
		if i > 0 {
			e.saved(CounterOutageMerged, o.Message.Monitor, 1)
		}
		e.replaced(o, now, "told in one message with the other services that failed together")
	}
	if e.enqueue(in) {
		e.decideIntent(in, LedQueued, "")
	}
}

// toldBefore is a failure told on its own before the rest of its machine
// failed. The message about the machine names it again, so its end belongs
// to the end of the machine's. One at most: each was a message with an id
// of its own, and the machine's can go on with only one of them.
func (e *Engine) toldBefore(incs []*Incident, policy string) *Incident {
	h := e.machines()
	var first *Incident
	for _, inc := range incs {
		for _, n := range h.on[h.of[inc.Monitor]] {
			o := e.byMonitor[n]
			if o == nil || slices.Contains(incs, o) || o.State.Group != "" || !o.State.Open() || !o.State.told() || o.State.QuietFlaps > 0 || !samePolicy(o.Policy, policy) {
				continue
			}
			if first == nil || o.State.HardAt.Before(first.State.HardAt) {
				first = o
			}
		}
	}
	return first
}

// replaced ends a held notice that another message tells.
func (e *Engine) replaced(in *Intent, now time.Time, note string) {
	in.State, in.UpdatedAt, in.held = IntentMerged, now, time.Time{}
	_ = e.deps.Sink.SaveIntent(in)
	delete(e.intents, in.ID)
	e.decideIntent(in, LedMerged, note)
}

// describe writes the message of a group: incs are the incidents it is
// about (those that are back, for a recovery), down the ones still down
// when only a part is back. It reports whether there is only one service
// to speak of; the message is then the one of that service.
func (e *Engine) describe(in *Intent, incs, down []*Incident, now time.Time) (alone bool) {
	h := e.machines()
	back := classOfNotice(in.Kind) == classBack
	hosts := map[string]*notify.GroupHost{}
	var order []string
	at := func(monitor string) *notify.GroupHost {
		key := h.of[monitor]
		name := key
		if key == "" {
			name = "monitor:" + monitor
		}
		g := hosts[name]
		if g == nil {
			g = &notify.GroupHost{Name: monitor}
			if key != "" {
				g.Name = e.hostName(key)
			}
			hosts[name] = g
			order = append(order, name)
		}
		return g
	}
	item := func(inc *Incident) notify.GroupItem {
		title := inc.Title
		if m := e.monitors[inc.Monitor]; m != nil {
			title = cmp.Or(title, m.Title)
		}
		return notify.GroupItem{Monitor: inc.Monitor, Title: cmp.Or(title, inc.Monitor), Reason: inc.Reason}
	}
	seen := map[string]bool{}
	since := now
	for _, inc := range incs {
		g := at(inc.Monitor)
		if back || down != nil {
			it := item(inc)
			it.Reason = ""
			g.Back = append(g.Back, it)
		} else {
			g.Down = append(g.Down, item(inc))
		}
		seen[inc.Monitor] = true
		since = earlier(since, inc.State.OpenedAt)
	}
	for _, inc := range down {
		at(inc.Monitor).Down = append(at(inc.Monitor).Down, item(inc))
		seen[inc.Monitor] = true
		since = earlier(since, inc.State.OpenedAt)
	}
	low := incs[0].State.Low
	for _, key := range slices.Clone(order) {
		g := hosts[key]
		for _, n := range h.on[key] {
			m, rt := e.monitors[n], e.states[n]
			if m == nil || rt == nil || m.Paused || !samePolicy(m.Policy, in.Policy) || !e.participates(m) {
				continue
			}
			failing := rt.State.Avail == StatusCritical
			if m.passive() && !failing && !seen[n] {
				continue
			}
			g.Total++
			if seen[n] || !failing || back || low || down != nil {
				continue
			}
			it := notify.GroupItem{Monitor: n, Title: cmp.Or(m.Title, n), Reason: rt.LastReason}
			if inc := e.byMonitor[n]; rt.State.Hard && inc != nil && inc.State.Open() && !e.inMaint(n) {
				g.Down = append(g.Down, it) // it was down before
				since = earlier(since, inc.State.OpenedAt)
			} else if !e.inMaint(n) {
				g.Pending = append(g.Pending, it)
			}
		}
	}
	msg := &in.Message
	if len(order) == 1 && len(incs) == 1 && len(down) == 0 && len(hosts[order[0]].Pending) == 0 {
		return true
	}
	group := &notify.Group{}
	for _, key := range order {
		for _, l := range [][]notify.GroupItem{hosts[key].Down, hosts[key].Pending, hosts[key].Back} {
			slices.SortFunc(l, func(a, b notify.GroupItem) int {
				return cmp.Or(byNumber(a.Title, b.Title), strings.Compare(a.Monitor, b.Monitor))
			})
		}
		group.Hosts = append(group.Hosts, *hosts[key])
	}
	names := make([]string, 0, len(order))
	for _, g := range group.Hosts {
		names = append(names, g.Name)
	}
	msg.Group = group
	msg.Monitor, msg.Type, msg.Depth, msg.Description, msg.Detail = incs[0].Monitor, "", "", "", ""
	msg.Target = clipTo(strings.Join(names, ", "), 200)
	msg.Time, msg.Duration = now, now.Sub(since)
	msg.Tags = nil
	msg.Status = StatusCritical
	switch {
	case back:
		msg.Status = StatusOK
	case low:
		msg.Status = StatusDegraded
	}
	msg.Reason = commonReason(group)
	if msg.Reason == "" || down != nil {
		msg.Body, msg.Class = "", "" // it explains one of the causes only
	}
	if u := strings.TrimRight(e.cfg.BaseURL, "/"); u != "" {
		msg.DetailURL = u + "/#/problems"
	}
	group.Trim(maxNamed)
	msg.Title = notify.GroupTitle(msg)
	in.obs = e.groupFetch(in.monitors(), incs, back)
	in.obs.prefetch()
	return false
}

// byNumber orders names as people do: "web 2" before "web 10".
func byNumber(a, b string) int {
	digits := func(s string) string {
		return s[:len(s)-len(strings.TrimLeft(s, "0123456789"))]
	}
	for a != "" && b != "" {
		if x, y := digits(a), digits(b); x != "" && y != "" {
			n, m := strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			if c := cmp.Or(cmp.Compare(len(n), len(m)), strings.Compare(n, m)); c != 0 {
				return c
			}
			a, b = a[len(x):], b[len(y):]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

func earlier(a, b time.Time) time.Time {
	if !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

func clipTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// commonReason is the reason all of a group's services fail for, "" when
// they differ.
func commonReason(g *notify.Group) string {
	reason := ""
	for _, h := range g.Hosts {
		for _, it := range h.Down {
			if reason != "" && it.Reason != reason {
				return ""
			}
			reason = it.Reason
		}
	}
	return reason
}

// withdraw takes an incident that is over or gone out of the messages that
// were not sent yet. A message about nothing else is dropped.
func (e *Engine) withdraw(inc *Incident, state string, sent bool, now time.Time) {
	for id, in := range e.intents {
		ids := in.about()
		if in.Kind == "DIGEST" || classOfNotice(in.Kind) == classBack || !slices.Contains(ids, inc.ID) ||
			!sent && (in.Delivery.Pos() > 0 || in.Delivery.Steps[0].Attempts > 0) {
			continue
		}
		in.UpdatedAt = now
		if ids = slices.DeleteFunc(slices.Clone(ids), func(i int64) bool { return i == inc.ID }); len(ids) == 0 {
			in.State = state
			delete(e.intents, id)
		} else {
			in.IncidentID, in.Covers, in.redo = ids[0], ids[1:], true
		}
		_ = e.deps.Sink.SaveIntent(in)
	}
}

// retell writes a waiting message again after some of its services came
// back before it was sent.
func (e *Engine) retell(in *Intent, now time.Time) {
	in.redo = false
	var incs []*Incident
	for _, id := range in.about() {
		if inc := e.incidents[id]; inc != nil {
			incs = append(incs, inc)
		}
	}
	if len(incs) == 0 {
		return
	}
	group, count := in.Message.GlobalIncidentID, in.Message.Count
	in.Message = e.message(incs[0], PlannedNotice{Kind: NoticeKind(in.Kind), Seq: in.Seq, Max: in.Message.Max}, now)
	in.Message.GlobalIncidentID, in.Message.Count, in.Message.DeliveryID = group, count, in.ID
	if e.describe(in, incs, nil, now) {
		e.observe(in, incs[0].Monitor)
	}
	_ = e.deps.Sink.SaveIntent(in)
}

// maxNamed is how many services one message names; it counts the others.
const maxNamed = 500

// maxGroupObs is how many monitors' sites a group's message sums up.
const maxGroupObs = 50

// groupFetch sums up, for each site, how many of a group's services it
// sees failing. Each service has its own moment of change; the group's is
// when the first one failed or the last one was back.
func (e *Engine) groupFetch(names []string, incs []*Incident, back bool) *obsFetch {
	came := map[string]time.Time{}
	if back {
		for _, inc := range incs {
			came[inc.Monitor] = inc.State.ResolvedAt
		}
	}
	var parts []*obsFetch
	var since time.Time
	for _, n := range names[:min(len(names), maxGroupObs)] {
		f := e.observationFetch(n)
		if f == nil {
			continue
		}
		if at := came[n]; !at.IsZero() {
			f.since = at
		}
		if !f.since.IsZero() && (since.IsZero() || f.since.After(since) == back) {
			since = f.since
		}
		parts = append(parts, f)
	}
	if len(parts) == 0 {
		return nil
	}
	f := &obsFetch{since: since, back: back, self: parts[0].self, marked: true, gateway: parts[0].gateway, uplink: parts[0].uplink, wait: observationReadWait, done: make(chan struct{}), log: parts[0].log}
	f.read = func() (*observation.Snapshot, error) {
		var snaps []*observation.Snapshot
		for _, p := range parts {
			s, err := p.read()
			if err != nil {
				return nil, err
			}
			if s != nil {
				s.Since = p.since
				s.Mark(p.self)
				snaps = append(snaps, s)
			}
		}
		return observation.Sum(snaps), nil
	}
	return f
}
