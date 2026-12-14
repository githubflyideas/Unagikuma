package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/probe"
)

// A composite monitor is judged from the states of other monitors (its
// members) and is never probed: it is up while at least Need of the members
// that are being watched are up, down once too many are down for that to be
// possible, and unknown until enough of them have been checked. Paused
// members and members in maintenance are not counted. The members have
// already judged their own rounds (attempts, quorum), so the composite
// follows them at once.

// passive reports whether the monitor is judged without a probe round of
// its own: by a push, or from its members.
func (m *MonitorSpec) passive() bool { return m.Push || m.Composite }

// compositeResult turns the members' states into a verdict.
func (e *Engine) compositeResult(m *MonitorSpec) probe.Result {
	var up, down, waiting []string
	for _, name := range m.Members {
		mm, rt := e.monitors[name], e.states[name]
		if mm == nil || rt == nil || mm.Paused || e.inMaint(name) {
			continue
		}
		switch {
		case (rt.State.Avail == StatusCritical && rt.State.Hard) || rt.Unreachable:
			down = append(down, name)
		case rt.State.Avail == StatusOK:
			up = append(up, name)
		default:
			waiting = append(waiting, name)
		}
	}
	counted := len(up) + len(down) + len(waiting)
	if counted == 0 {
		return probe.Result{Vote: probe.VoteAbstain, Reason: probe.ReasonInconclusive, Detail: "none of the members is being watched"}
	}
	need := m.Need
	if need <= 0 || need > counted {
		need = counted
	}
	switch {
	case len(up) >= need:
		return probe.Result{Vote: probe.VoteOK, Reason: probe.ReasonOK, Detail: fmt.Sprintf("%d of %d members up", len(up), counted)}
	case counted-len(down) < need:
		return probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonAssertFailed,
			Detail: fmt.Sprintf("%d of %d members up, %d needed; down: %s", len(up), counted, need, nameList(down))}
	}
	return probe.Result{Vote: probe.VoteAbstain, Reason: probe.ReasonInconclusive, Detail: "waiting for the first check of " + nameList(waiting)}
}

func nameList(names []string) string {
	if len(names) > 5 {
		return strings.Join(names[:5], ", ") + fmt.Sprintf(" and %d more", len(names)-5)
	}
	return strings.Join(names, ", ")
}

// evalComposites judges every composite monitor: when the verdict changes,
// and otherwise once per interval like any other check.
func (e *Engine) evalComposites(now time.Time) {
	for _, name := range e.sortedMonitorNames() {
		m, rt := e.monitors[name], e.states[name]
		if m == nil || rt == nil || !m.Composite || m.Paused {
			continue
		}
		res := e.compositeResult(m)
		key := fmt.Sprintf("%v/%s", res.Vote, res.Detail)
		if rt.CompKey == key && !rt.LastCheck.IsZero() && now.Sub(rt.LastCheck) < m.Interval {
			continue
		}
		rt.CompKey = key
		e.onResult(roundResult{name: name, defHash: m.DefHash, start: now, end: now, due: now, res: res, push: true})
	}
}
