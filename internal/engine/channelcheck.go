package engine

import (
	"context"
	"sort"
	"time"

	"github.com/githubflyideas/unagikuma/internal/notify"
)

// Channels are checked now and then without sending anything: a token that
// ran out, a password that was changed or a webhook that was deleted is told
// when it happens, not when an alert needs the channel. The first failure
// and the return are notices through the system policy; a channel that
// stays broken is told again after a week.

const (
	firstChannelCheck   = 2 * time.Minute // after the start, once the engine has settled
	channelCheckTimeout = 20 * time.Second
	channelCheckRemind  = 7 * 24 * time.Hour
)

type channelCheck struct {
	ok       bool
	err      string
	notified time.Time // when the last notice about the failure went
}

type channelCheckResult struct {
	name    string
	checked bool
	err     string
}

// checkChannels starts a round of checks when it is due. The checks run off
// the engine's loop: a slow server holds nothing up.
func (e *Engine) checkChannels(now time.Time) {
	if e.deps.Verify == nil || e.chanChecking {
		return
	}
	every := e.cfg.Tunables.Duration("notify.verify-interval")
	if every <= 0 {
		return
	}
	if e.nextChannelCheck.IsZero() {
		e.nextChannelCheck = now.Add(min(firstChannelCheck, every))
	}
	if now.Before(e.nextChannelCheck) {
		return
	}
	e.nextChannelCheck = now.Add(every)
	var list []notify.Channel
	for _, name := range sortedKeys(e.cfg.Channels) {
		if c := e.cfg.Channels[name]; len(c.Members) == 0 {
			list = append(list, c.Channel)
		}
	}
	if len(list) == 0 {
		return
	}
	e.chanChecking = true
	verify := e.deps.Verify
	go func() {
		var res []channelCheckResult
		for _, ch := range list {
			ctx, cancel := context.WithTimeout(context.Background(), channelCheckTimeout)
			checked, err := verify(ctx, ch)
			cancel()
			r := channelCheckResult{name: ch.Name, checked: checked}
			if err != nil {
				r.err = err.Error()
			}
			res = append(res, r)
		}
		e.do(func() {
			e.chanChecking = false
			e.channelChecked(e.now(), res)
		})
	}()
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// channelChecked takes the results of a round: tells a channel that stopped
// working, and one that works again.
func (e *Engine) channelChecked(now time.Time, res []channelCheckResult) {
	if e.chanChecks == nil {
		e.chanChecks = map[string]*channelCheck{}
	}
	seen := map[string]bool{}
	for _, r := range res {
		if _, ok := e.cfg.Channels[r.name]; !ok || !r.checked {
			continue
		}
		seen[r.name] = true
		st := e.chanChecks[r.name]
		switch {
		case r.err != "" && (st == nil || st.ok):
			e.chanChecks[r.name] = &channelCheck{err: r.err, notified: now}
			e.event(Event{Type: EventSystem, Severity: "warning", Message: e.text("channel_check_failed", r.name, r.err),
				Data: map[string]any{"msg": "channel_check_failed", "channel": r.name, "error": r.err}})
			e.systemNotice(now, e.text("channel_check_failed", r.name, r.err))
		case r.err != "":
			st.err = r.err
			if now.Sub(st.notified) >= channelCheckRemind {
				st.notified = now
				e.systemNotice(now, e.text("channel_check_failed", r.name, r.err))
			}
		case st != nil && !st.ok:
			e.chanChecks[r.name] = &channelCheck{ok: true}
			e.event(Event{Type: EventSystem, Severity: "info", Message: e.text("channel_check_ok", r.name),
				Data: map[string]any{"msg": "channel_check_ok", "channel": r.name}})
			e.systemNotice(now, e.text("channel_check_ok", r.name))
		default:
			e.chanChecks[r.name] = &channelCheck{ok: true}
		}
	}
	for name := range e.chanChecks {
		if _, ok := e.cfg.Channels[name]; !ok {
			delete(e.chanChecks, name) // the channel is gone
		}
	}
}
