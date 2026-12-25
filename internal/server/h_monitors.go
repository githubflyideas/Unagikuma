package server

import (
	"context"
	"encoding/hex"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/githubflyideas/unagikuma/internal/addrcheck"
	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/observation"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// rowJSON is a monitor row of the API.
type rowJSON struct {
	Observations *observation.Snapshot `json:"observations,omitempty"`
	// ID is stable across renames (the name is what monitors.conf uses).
	ID int64 `json:"id"`
	// SiteLocal: the monitor is this site's own and is changed here, also on
	// a member of a cluster, where the shared ones are read-only.
	SiteLocal   bool               `json:"site_local,omitempty"`
	ETag        string             `json:"etag,omitempty"` // send back in If-Match when changing the record
	Name        string             `json:"name"`
	Title       string             `json:"title"`
	Type        string             `json:"type"`
	Written     string             `json:"written_type"`
	Target      string             `json:"target"`
	Keyword     string             `json:"keyword,omitempty"`
	Depth       string             `json:"depth"`
	Scope       string             `json:"scope"`
	Group       string             `json:"group,omitempty"`
	Tags        []tagJSON          `json:"tags"`
	Policy      string             `json:"policy"`
	IntervalS   int                `json:"interval_s"`
	RetryS      int                `json:"retry_s"`
	Status      string             `json:"status"`
	StateType   string             `json:"state_type"`
	Flags       []string           `json:"flags"`
	Reason      string             `json:"reason,omitempty"`
	Detail      string             `json:"detail,omitempty"`
	Unknown     string             `json:"unknown_reason,omitempty"`
	Attempt     int                `json:"attempt"`
	MaxAttempts int                `json:"max_attempts"`
	LatencyMS   *float64           `json:"latency_ms"` // null until the monitor has actually been measured
	Uptime24h   *float64           `json:"uptime_24h"` // null while less than uptime.min-coverage of the day was watched
	Coverage24h float64            `json:"coverage_24h"`
	LastCheck   *time.Time         `json:"last_check"`
	LastChange  *time.Time         `json:"last_change"`
	NextCheck   *time.Time         `json:"next_check"`
	Incident    *incidentBrief     `json:"incident"`
	Disabled    bool               `json:"disabled"`
	Metrics     map[string]float64 `json:"metrics,omitempty"`
	Value       *engine.ValueView  `json:"value,omitempty"`
	// TLS is what the last check's handshake negotiated, when it made one.
	TLS *probe.TLSInfo `json:"tls,omitempty"`
	// Area is the $SCOPE section; Nodes the nodes that check it (empty =
	// all).
	Area    string   `json:"area,omitempty"`
	Nodes   []string `json:"nodes,omitempty"`
	Parents []string `json:"parents,omitempty"`
	Host    string   `json:"host"` // the host it is listed under
	Region  string   `json:"region,omitempty"`
	Mute    bool     `json:"mute,omitempty"`
	SysChan bool     `json:"system_channel,omitempty"`
}

type tagJSON struct {
	K string `json:"k"`
	V string `json:"v,omitempty"`
}

type incidentBrief struct {
	ID            int64      `json:"id"`
	NotifyCount   int        `json:"notify_count"`
	NotifyMax     int        `json:"notify_max"`
	Capped        bool       `json:"capped"`
	Acked         bool       `json:"acked"`
	AckedBy       string     `json:"acked_by,omitempty"`
	SilencedUntil *time.Time `json:"silenced_until"`
	OpenedAt      time.Time  `json:"opened_at"`
}

func tp(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (s *Server) row(name string) (rowJSON, bool) {
	r, ok := s.app.Engine().Row(name)
	if !ok {
		return rowJSON{}, false
	}
	incs := map[int64]engine.Incident{} // the monitor's own: every change of a state is sent as a row
	if r.IncidentID != 0 {
		if inc, ok := s.app.Engine().OpenIncident(r.IncidentID); ok {
			incs[inc.ID] = inc
		}
	}
	return s.rowFrom(r, s.app.EffectiveConfig(), incs), true
}

func (s *Server) incidentIndex() map[int64]engine.Incident {
	idx := map[int64]engine.Incident{}
	for _, inc := range s.app.Engine().OpenIncidents() {
		idx[inc.ID] = inc
	}
	return idx
}

// rowFrom is one monitor's full row, with its uptime read exactly.
func (s *Server) rowFrom(r engine.MonitorRow, cfg *config.Config, incs map[int64]engine.Incident) rowJSON {
	out := s.rowBase(r, cfg, incs)
	out.Observations = s.app.ObservationSnapshot(r.Name)
	if u, err := s.app.Store().UptimeOf(r.Name, s.now().Add(-24*time.Hour), s.now()); err == nil {
		out.Uptime24h, out.Coverage24h = s.shownRatio(u), u.Coverage
	}
	return out
}

// listRow is a row of the monitor list: the same, with the uptime from
// the shared cache and the sites' results from one read for the whole list
// (seen, app.ObservationSnapshots).
func (s *Server) listRow(r engine.MonitorRow, cfg *config.Config, incs map[int64]engine.Incident, seen func(*config.Monitor) *observation.Snapshot) rowJSON {
	out := s.rowBase(r, cfg, incs)
	if m := cfg.FindMonitor(r.Name); m != nil {
		out.Observations = seen(m)
	}
	if u, ok := s.uptime24h(r.Name); ok {
		out.Uptime24h, out.Coverage24h = s.shownRatio(u), u.Coverage
	}
	return out
}

// uptime24h is a monitor's uptime over the last day. Every monitor's is
// read in one query and kept for uptimeCacheTTL: a list of thousands of
// monitors then costs one query, not one each, and a day's figure hardly
// moves in that time.
func (s *Server) uptime24h(name string) (store.Uptime, bool) {
	now := s.now()
	s.uptimes.mu.Lock()
	defer s.uptimes.mu.Unlock()
	if s.uptimes.m == nil || now.Sub(s.uptimes.at) > uptimeCacheTTL || now.Before(s.uptimes.at) {
		m, err := s.app.Store().UptimesOf(now.Add(-24*time.Hour), now)
		if err != nil {
			return store.Uptime{}, false
		}
		s.uptimes.m, s.uptimes.at = m, now
	}
	return s.uptimes.m[s.app.Store().MonitorID(name)], true
}

const uptimeCacheTTL = 30 * time.Second

type uptimeCache struct {
	mu sync.Mutex
	at time.Time
	m  map[int64]store.Uptime
}

// rowBase builds a row from memory only (no uptime, which needs the
// database), for filtering many rows cheaply.
func (s *Server) rowBase(r engine.MonitorRow, cfg *config.Config, incs map[int64]engine.Incident) rowJSON {
	out := rowJSON{
		ID: s.app.Store().MonitorID(r.Name), ETag: s.recordETags()[r.Name], Name: r.Name, Title: r.Title, Type: r.Type, Written: r.Type, Target: r.Target, Depth: r.Depth, Scope: r.Scope, Group: r.Group,
		Tags: []tagJSON{}, Status: r.Status, StateType: "soft", Flags: []string{}, Reason: r.Reason, Detail: r.Detail,
		Unknown: r.UnknownReason, Attempt: r.Attempt, MaxAttempts: r.Attempts,
		LastCheck: tp(r.LastCheck), LastChange: tp(r.LastChange), NextCheck: tp(r.NextCheck), Disabled: r.Paused, Metrics: r.Metrics,
		Value: r.Value, TLS: r.TLS,
	}
	out.SiteLocal = s.isSiteLocal(r.Name)
	// Latency is only claimed once a check has actually measured it; a
	// monitor that never ran has none (null), not a measured-looking 0.
	if !r.LastCheck.IsZero() {
		out.LatencyMS = &r.LatencyMS
	}
	if r.Hard {
		out.StateType = "hard"
	}
	if r.Partial {
		out.Flags = append(out.Flags, "partial")
	}
	if r.Depth == "L1" {
		out.Flags = append(out.Flags, "weak")
	}
	if r.TLS != nil && len(r.TLS.Weak) > 0 {
		out.Flags = append(out.Flags, "weak_tls")
	}
	out.Detail = notify.ScrubText(out.Detail)
	if r.Held {
		out.Flags = append(out.Flags, "held")
	}
	if m := cfg.FindMonitor(r.Name); m != nil {
		out.Policy, out.IntervalS, out.RetryS, out.Written = m.Policy, int(m.Interval.Seconds()), int(m.Retry.Seconds()), m.Written
		out.Area, out.Nodes, out.Parents, out.Host = m.Area, m.Nodes, m.Parents, m.HostKey()
		out.Region, out.Mute, out.SysChan = m.Region, m.Mute, m.SystemChannel
		out.Target = m.Target
		if m.UDP != nil && m.UDP.Keyword != "" {
			out.Keyword = m.UDP.Keyword
			if m.Written == "UDP" {
				out.Target = m.UDP.Host + ":" + m.UDP.Keyword
			}
		}
		if m.Scope != "auto" || out.Scope == "" {
			if m.Scope != "auto" {
				out.Scope = m.Scope
			}
		}
		for _, t := range m.Tags {
			out.Tags = append(out.Tags, tagJSON{t.Key, t.Value})
		}
	}
	if inc, ok := incs[r.IncidentID]; ok && r.IncidentID != 0 {
		// What reached someone, not what was planned: with no channel, or
		// when none delivered, nothing was sent.
		told := inc.State.NotifyCount
		if inc.State.Tracked {
			told = inc.State.Told
		}
		ib := &incidentBrief{ID: inc.ID, NotifyCount: told, Capped: inc.State.Capped, Acked: inc.State.Acked,
			AckedBy: inc.State.AckedBy, SilencedUntil: tp(inc.State.SilencedUntil), OpenedAt: inc.State.OpenedAt}
		if p := cfg.FindPolicy(inc.Policy); p != nil {
			ib.NotifyMax = p.Max
		}
		out.Incident = ib
	}
	out.Target = notify.ScrubText(out.Target)
	return out
}

// findMonitor is a monitor of the shared configuration or of this
// site's own zone (the seeded gateway monitors live there).
func (s *Server) findMonitor(name string) *config.Monitor {
	if m := s.app.EffectiveConfig().FindMonitor(name); m != nil {
		return m
	}
	return s.app.SiteLocalMonitor(name)
}

func (s *Server) isSiteLocal(name string) bool {
	return s.app.EffectiveConfig().FindMonitor(name) == nil && s.app.SiteLocalMonitor(name) != nil
}

// monitors lists rows filtered by a simple query: words match name, title,
// target or group; key:value terms filter status, type, tag, group, depth,
// scope, failures (or failed), attempts, retry (or retry_s); a leading
// '-' negates a term. Numeric terms accept 3, <3, <=3, >3, >=3 and =3.
func (s *Server) monitors(w http.ResponseWriter, r *http.Request) (any, error) {
	cfg := s.app.EffectiveConfig()
	incs := s.incidentIndex()
	q, seen := parseQuery(r.URL.Query().Get("q")), s.app.ObservationSnapshots()
	var out []rowJSON
	for _, row := range s.app.Engine().Rows() {
		if !seesMonitor(r, row.Name) {
			continue
		}
		rj := s.listRow(row, cfg, incs, seen)
		if q.match(rj) {
			out = append(out, rj)
		}
	}
	if out == nil {
		out = []rowJSON{}
	}
	qv := r.URL.Query()
	if qv.Get("limit") == "" && qv.Get("cursor") == "" {
		sortRows(out, qv.Get("sort"), qv.Get("order") == "desc")
		out = s.pinGatewayMonitors(out)
		return map[string]any{"items": out, "total": len(out), "next_cursor": nil}, nil
	}
	// Pages are in id order, which neither renames nor status changes
	// reshuffle: walking them with next_cursor sees every monitor that
	// existed throughout once.
	if qv.Get("sort") != "" {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "sort cannot be combined with limit or cursor; pages are in id order")
	}
	limit, err := strconv.Atoi(qv.Get("limit"))
	if qv.Get("limit") == "" {
		limit = 100
	} else if err != nil || limit < 1 {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "limit must be a positive integer")
	}
	limit = min(limit, s.app.EffectiveConfig().Tunables.Int("api.page-max"))
	var after int64
	if c := qv.Get("cursor"); c != "" {
		if after, err = strconv.ParseInt(c, 10, 64); err != nil || after < 0 {
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "invalid cursor")
		}
	}
	total := len(out)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	start := sort.Search(len(out), func(i int) bool { return out[i].ID > after })
	page := out[start:min(len(out), start+limit)]
	var next any
	if start+limit < len(out) {
		next = strconv.FormatInt(page[len(page)-1].ID, 10)
	}
	return map[string]any{"items": page, "total": total, "next_cursor": next}, nil
}

// pinGatewayMonitors moves the seeded gateway monitors to the head of
// the list, the LAN gateway before the internet gateway. Their place
// is fixed — ahead of whatever order the caller asked for — because
// the path of every other check runs through one of the two gateways:
// a sort is a way of looking at the rest of the list, not a way to
// move them. (Paged walks keep their documented id order instead:
// a cursor walk has to see every monitor exactly once.)
func (s *Server) pinGatewayMonitors(out []rowJSON) []rowJSON {
	head := make([]rowJSON, 0, 2)
	rest := make([]rowJSON, 0, len(out))
	for _, rj := range out {
		if s.app.GatewayRank(rj.Name) >= 0 {
			head = append(head, rj)
		} else {
			rest = append(rest, rj)
		}
	}
	if len(head) == 0 {
		return out
	}
	sort.SliceStable(head, func(i, j int) bool {
		return s.app.GatewayRank(head[i].Name) < s.app.GatewayRank(head[j].Name)
	})
	return append(head, rest...)
}

var statusRank = map[string]int{"critical": 0, "unknown": 1, "unreachable": 2, "degraded": 3, "pending": 4, "ok": 5, "maintenance": 6, "paused": 7}

// effectiveRank is the rank a row sorts by under status order: the
// worse of its own status and its sites' observations. A monitor that
// is fine here but failing (✗) or silent (⊘) at one or two of three
// nodes must not sort with the healthy rows — the node chips are part
// of the row's state. The second value counts the sites at that worst
// rank, so two failing nodes sort ahead of one.
func effectiveRank(r rowJSON) (int, int) {
	rank, ok := statusRank[r.Status]
	if !ok {
		rank = statusRank["unknown"]
	}
	bad := 0
	if r.Observations != nil {
		for _, o := range r.Observations.Rows {
			or := statusRank["ok"]
			switch {
			case o.Stale:
				or = statusRank["unreachable"] // ⊘ no recent word
			case o.Status == "down":
				or = statusRank["critical"] // ✗
			case o.Status == "paused":
				or = statusRank["paused"]
			case o.Status != "up":
				or = statusRank["unknown"]
			}
			if or < rank {
				rank, bad = or, 1
			} else if or == rank && or < statusRank["ok"] {
				bad++
			}
		}
	}
	return rank, bad
}

func sortRows(rows []rowJSON, by string, desc bool) {
	less := func(a, b rowJSON) bool {
		switch by {
		case "name":
			return a.Name < b.Name
		case "last_change":
			return ptime(a.LastChange).After(ptime(b.LastChange))
		case "latency":
			return lf(a.LatencyMS) > lf(b.LatencyMS)
		case "uptime":
			return pf(a.Uptime24h) < pf(b.Uptime24h)
		case "interval":
			return a.IntervalS < b.IntervalS
		}
		ra, ba := effectiveRank(a)
		rb, bb := effectiveRank(b)
		if ra != rb {
			return ra < rb
		}
		if ba != bb {
			return ba > bb
		}
		return a.Name < b.Name
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if desc {
			return less(rows[j], rows[i])
		}
		return less(rows[i], rows[j])
	})
}

func ptime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func pf(f *float64) float64 {
	if f == nil {
		return 2
	}
	return *f
}

// lf dereferences a latency for sorting: unmeasured (null) sorts as 0,
// as it did when the field was a plain number.
func lf(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}

type queryTerm struct {
	key, val string
	neg      bool
}

type query []queryTerm

func parseQuery(s string) query {
	var q query
	for _, f := range strings.Fields(strings.ToLower(s)) {
		t := queryTerm{}
		if strings.HasPrefix(f, "-") && len(f) > 1 {
			t.neg, f = true, f[1:]
		}
		if k, v, ok := strings.Cut(f, ":"); ok && v != "" {
			switch k {
			case "status", "type", "tag", "group", "depth", "scope", "policy", "name", "flag", "area", "node", "host", "region",
				"failures", "failed", "attempts", "interval", "interval_s", "retry", "retry_s":
				t.key, t.val = k, v
				q = append(q, t)
				continue
			}
		}
		t.val = f
		q = append(q, t)
	}
	return q
}

func (q query) match(r rowJSON) bool {
	for _, t := range q {
		if t.match(r) == t.neg {
			return false
		}
	}
	return true
}

func (t queryTerm) match(r rowJSON) bool {
	low := strings.ToLower
	switch t.key {
	case "status":
		return r.Status == t.val
	case "type":
		return low(r.Type) == t.val || low(r.Written) == t.val
	case "depth":
		return low(r.Depth) == t.val
	case "scope":
		return r.Scope == t.val
	case "policy":
		return low(r.Policy) == t.val
	case "name":
		return strings.Contains(low(r.Name), t.val)
	case "group":
		return strings.Contains(low(r.Group), t.val)
	case "failures", "failed":
		return cmpNum(r.Attempt, t.val)
	case "attempts":
		return cmpNum(r.MaxAttempts, t.val)
	case "interval", "interval_s":
		return cmpNum(r.IntervalS, durSeconds(t.val))
	case "retry", "retry_s":
		return cmpNum(r.RetryS, strings.TrimSuffix(t.val, "s"))
	case "flag":
		for _, f := range r.Flags {
			if f == t.val {
				return true
			}
		}
		return false
	case "area":
		return strings.Contains(low(r.Area), t.val)
	case "host":
		return low(r.Host) == t.val
	case "region":
		return low(r.Region) == t.val
	case "node":
		if len(r.Nodes) == 0 {
			return true // checked by every node
		}
		for _, n := range r.Nodes {
			if low(n) == t.val {
				return true
			}
		}
		return false
	case "tag":
		k, v, hasV := strings.Cut(t.val, ":")
		for _, tg := range r.Tags {
			if low(tg.K) == k && (!hasV || low(tg.V) == v) {
				return true
			}
		}
		return false
	}
	hay := low(r.Name + " " + r.Title + " " + r.Target + " " + r.Group + " " + r.Keyword)
	return strings.Contains(hay, t.val)
}

// cmpNum matches n against "3", "<3", "<=3", ">3", ">=3" and "=3".
func cmpNum(n int, v string) bool {
	v = strings.TrimSpace(v)
	op := ""
	for _, p := range []string{"<=", ">=", "<", ">", "="} {
		if strings.HasPrefix(v, p) {
			op, v = p, v[len(p):]
			break
		}
	}
	x, err := strconv.Atoi(v)
	if err != nil {
		return false
	}
	switch op {
	case "<":
		return n < x
	case "<=":
		return n <= x
	case ">":
		return n > x
	case ">=":
		return n >= x
	default:
		return n == x
	}
}

var ranges = map[string]time.Duration{"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour, "90d": 90 * 24 * time.Hour}

func rangeOf(r *http.Request) (string, time.Duration) {
	key := r.URL.Query().Get("range")
	if d, ok := ranges[key]; ok {
		return key, d
	}
	return "24h", 24 * time.Hour
}

func (s *Server) heartbeats(w http.ResponseWriter, r *http.Request) (any, error) {
	key, d := rangeOf(r)
	cells := min(max(qInt(r, "cells", 60), 10), 200)
	names := strings.Split(r.URL.Query().Get("names"), ",")
	if r.URL.Query().Get("names") == "" {
		names = nil
		for _, row := range s.app.Engine().Rows() {
			names = append(names, row.Name)
		}
		// The implicit all-monitors form is capped so a large
		// installation cannot force an unbounded response; callers
		// that need specific monitors name them explicitly.
		if len(names) > 500 {
			names = names[:500]
		}
	} else if len(names) > 500 {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "at most 500 explicit names per request")
	}
	now := s.now()
	items := map[string][]store.Cell{}
	for _, n := range names {
		if !seesMonitor(r, n) {
			continue
		}
		c, err := s.app.Store().Cells(n, now.Add(-d), now, cells, s.historySite(r))
		if err != nil {
			return nil, err
		}
		items[n] = c
	}
	return map[string]any{"range": key, "cells": cells, "items": items}, nil
}

func (s *Server) monitorDetail(w http.ResponseWriter, r *http.Request) (any, error) {
	name := s.monitorParam(r)
	row, ok := s.row(name)
	if !ok || !seesMonitor(r, name) {
		return nil, notFound("monitor")
	}
	cur := s.app.EffectiveConfigState()
	m := cur.Config.FindMonitor(name)
	localText := ""
	if m == nil {
		if m = s.app.SiteLocalMonitor(name); m != nil {
			localText = s.app.SiteLocal()
		}
	}
	out := map[string]any{"row": row}
	// The path from this host to the target, for the diagram: the gateway
	// unless the target is this machine or a neighbour, the internet exit
	// only for internet targets.
	h := s.app.Engine().Health()
	path := map[string]any{}
	if er, _ := s.app.Engine().Row(name); !er.OnLink {
		path["gateway"] = map[string]any{"addr": h.Gateway, "ok": h.GatewayOK, "state": h.GatewayState, "rtt_ms": float64(h.GatewayRTT) / 1e6, "note": h.GatewayNote}
	}
	if row.Scope == "wan" {
		path["exit"] = exitJSON(h)
	}
	out["path"] = path
	// The state of what it depends on, also for an account limited to groups that may not
	// open those monitors: it explains why this one is unreachable.
	type parentState struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Open   bool   `json:"open"`
	}
	ps := []parentState{}
	for _, p := range row.Parents {
		if pr, ok := s.app.Engine().Row(p); ok {
			ps = append(ps, parentState{Name: p, Status: string(pr.Status), Open: seesMonitor(r, p)})
		}
	}
	out["parent_states"] = ps
	if m != nil {
		text0 := cur.Text
		file := "monitors.conf"
		if localText != "" {
			text0, file = localText, app.SiteLocalFile
		}
		lines := strings.Split(text0, "\n")
		text := ""
		if from, to := m.Lines[0], m.Lines[1]; from >= 1 && from <= to && to <= len(lines) {
			text = strings.Join(lines[from-1:to], "\n")
		}
		opts := map[string]string{}
		for k, v := range m.Opts {
			opts[k] = v
		}
		out["opts"] = opts
		if readOnly(r) {
			// The record's text is the configuration: administrators only.
			out["opts"] = redactOpts(opts)
		} else {
			out["record"] = map[string]any{"text": text, "line": m.Lines[0], "file": file}
		}
		out["description"] = m.Description
		out["timeout_s"] = m.Timeout.Seconds()
		out["retry_s"] = m.Retry.Seconds()
		if m.Type == "PUSH" {
			out["push"] = map[string]any{"period_s": m.Period.Seconds(), "grace_s": m.Grace.Seconds()}
		}
	}
	now := s.now()
	up := map[string]*float64{}
	cov := map[string]float64{}
	partial := map[string]*float64{}
	var down float64
	for _, k := range []string{"24h", "7d", "30d", "90d"} {
		u, err := s.app.Store().UptimeOf(name, now.Add(-ranges[k]), now)
		if err != nil {
			return nil, err
		}
		up[k], cov[k] = s.shownRatio(u), u.Coverage
		if up[k] == nil && u.Ratio != nil {
			partial[k] = u.Ratio
		}
		if k == "30d" {
			down = u.DownS
		}
	}
	if site := s.historySite(r); site != "" {
		for k := range up {
			up[k] = nil
			cov[k] = 0
		}
		partial = map[string]*float64{}
		down = 0
		out["history_site"] = site
	}
	out["uptime"] = up
	out["coverage"] = cov
	out["uptime_partial"] = partial // the figure so far, for windows watched too briefly
	out["downtime_30d_s"] = down
	ev, _ := s.app.Store().EvidenceOf(name, 5, s.historySite(r))
	type evRow struct {
		Site        string          `json:"site,omitempty"`
		SourceEpoch string          `json:"source_epoch,omitempty"`
		OriginalID  int64           `json:"original_id"`
		At          time.Time       `json:"at"`
		Node        string          `json:"node"`
		Result      probeResultJSON `json:"result"`
	}
	evs := make([]evRow, 0, len(ev))
	for _, e := range ev {
		res := resultJSON(e.Result)
		if readOnly(r) {
			res.Detail = notify.ScrubText(res.Detail)
			if res.Evidence != nil {
				// The bytes a check exchanged can hold credentials in forms
				// no pattern catches (an address's query, headers, a body, a
				// reply that echoes one): administrators only. The peer is
				// usually an address, but some checks record a source URL.
				res.Evidence.Peer = notify.ScrubText(res.Evidence.Peer)
				res.Evidence.RequestHex = ""
				res.Evidence.ResponseHex = ""
				for i, f := range res.Evidence.Decoded {
					res.Evidence.Decoded[i].Value = notify.ScrubText(f.Value)
				}
			}
		}
		evs = append(evs, evRow{Site: e.Site, SourceEpoch: e.SourceEpoch, OriginalID: e.OriginalID, At: e.At, Node: e.Node, Result: res})
	}
	out["evidence"] = evs
	incs, _ := s.app.Store().Incidents("all", name, 0, 10, s.historySite(r))
	out["incidents"] = incs.Items
	return out, nil
}

func (s *Server) monitorLatency(w http.ResponseWriter, r *http.Request) (any, error) {
	if !seesMonitor(r, s.monitorParam(r)) {
		return nil, notFound("monitor")
	}
	_, d := rangeOf(r)
	to := s.now()
	from := to.Add(-d)
	pts, err := s.app.Store().Latency(s.monitorParam(r), from, to, s.historySite(r))
	if err != nil {
		return nil, err
	}
	fails, err := s.app.Store().Failures(s.monitorParam(r), from, to, s.historySite(r))
	if err != nil {
		return nil, err
	}
	return map[string]any{"points": pts, "fails": fails, "metric": "latency_ms", "from": from, "to": to}, nil
}

func (s *Server) monitorTimeline(w http.ResponseWriter, r *http.Request) (any, error) {
	if !seesMonitor(r, s.monitorParam(r)) {
		return nil, notFound("monitor")
	}
	return s.app.Store().Events(store.EventFilter{Site: s.historySite(r), Monitor: s.monitorParam(r), Before: qInt64(r, "before"), Limit: qInt(r, "limit", 50)})
}

func (s *Server) monitorPush(w http.ResponseWriter, r *http.Request) (any, error) {
	name := s.monitorParam(r)
	m := s.findMonitor(name)
	if m == nil || m.Type != "PUSH" || !seesMonitor(r, name) {
		return nil, notFound("push monitor")
	}
	// The push address is a credential: it lets its holder report this
	// monitor's state without signing in. Only a caller who may change
	// the monitor (and so could rotate the address anyway) reads it.
	ai := authOf(r)
	if ai == nil || (!ai.scopes["write"] && !ai.scopes["admin"]) {
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "only callers who may change this monitor may read its push address")
	}
	if !s.allowsMonitor(ai, name) {
		return nil, errOutsideAreas
	}
	tok, err := s.app.PushAddress(name)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("push address")
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"token": tok, "path": "/api/push/" + tok}, nil
}

func (s *Server) monitorPushRotate(w http.ResponseWriter, r *http.Request) (any, error) {
	name := s.monitorParam(r)
	if m := s.findMonitor(name); m == nil || m.Type != "PUSH" || !seesMonitor(r, name) {
		return nil, notFound("push monitor")
	}
	if !s.allowsMonitor(authOf(r), name) {
		return nil, errOutsideAreas
	}
	var tok string
	err := s.pushSeen.rotate(name, func() (err error) {
		tok, err = s.app.Store().RotatePushToken(name)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.app.SharePushTokens()
	return map[string]any{"token": tok, "path": "/api/push/" + tok}, nil
}

// recordReq is a monitor record from the UI form.
type recordReq struct {
	Record struct {
		Name     string            `json:"name"`
		Type     string            `json:"type"`
		Target   string            `json:"target"`
		Interval string            `json:"interval"`
		Opts     map[string]string `json:"opts"`
		// Area is the $SCOPE section ("" = global); nil leaves an
		// existing record in its section.
		Area *string `json:"area"`
	} `json:"record"`
	Message string `json:"message"`
	// EncryptCredentials stores the credentials written out in the record
	// as secrets and refers to them, as the console's form asks for.
	EncryptCredentials bool `json:"encrypt_credentials"`
}

func (rq recordReq) spec() config.RecordSpec {
	keys := make([]string, 0, len(rq.Record.Opts))
	for k := range rq.Record.Opts {
		keys = append(keys, k)
	}
	// title first, then alphabetical: stable, readable records.
	sort.Slice(keys, func(i, j int) bool {
		if (keys[i] == "title") != (keys[j] == "title") {
			return keys[i] == "title"
		}
		return keys[i] < keys[j]
	})
	var opts []config.Opt
	for _, k := range keys {
		if v := rq.Record.Opts[k]; v != "" {
			opts = append(opts, config.Opt{Key: strings.ToLower(k), Value: v})
		}
	}
	spec := config.RecordSpec{Name: rq.Record.Name, Interval: rq.Record.Interval, Type: strings.ToUpper(rq.Record.Type), Target: rq.Record.Target, Opts: opts}
	if rq.Record.Area != nil {
		spec.Area, spec.MoveArea = *rq.Record.Area, true
	}
	return spec
}

func (s *Server) configError(err error) error {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae
	}
	if ie, ok := app.IsInvalid(err); ok {
		ae := Errorf(http.StatusBadRequest, CodeInvalid, "%s", ie.Error())
		// Past the monitor or node limit is a quota, answered like the
		// account limit: 402 quota_exceeded, with the diagnostic kept.
		first, found := ie.First()
		if first.Code == "monitor_limit" || first.Code == "node_limit" {
			ae = Errorf(http.StatusPaymentRequired, CodeQuota, "%s", first.Msg)
		}
		ae.Extra = map[string]any{"diagnostics": ie.Diags}
		if found {
			ae.Location = &Location{File: "monitors.conf", Line: first.Pos.Line, Col: first.Pos.Col}
		}
		return ae
	}
	var pe errPrecondition
	switch {
	case errors.As(err, &pe):
		e := &APIError{Status: http.StatusPreconditionFailed, Code: CodeChanged, Message: pe.Error()}
		if pe.current != "" {
			e.Extra = map[string]any{"record_etag": pe.current}
		} else {
			e.Status, e.Code, e.Message = http.StatusNotFound, CodeNotFound, "the record no longer exists"
		}
		return e
	case errors.Is(err, app.ErrConflict):
		return &APIError{Status: http.StatusPreconditionFailed, Code: CodeChanged, Message: err.Error(), Extra: map[string]any{"etag": s.app.Config().ETag()}}
	case errors.Is(err, app.ErrSuperseded), errors.Is(err, app.ErrMember):
		return &APIError{Status: http.StatusConflict, Code: CodeConflict, Message: err.Error()}
	case errors.Is(err, config.ErrNameTaken):
		return &APIError{Status: http.StatusConflict, Code: CodeConflict, Message: err.Error()}
	case errors.Is(err, app.ErrReadonly):
		return &APIError{Status: http.StatusConflict, Code: CodeConfigReadonly, Message: err.Error()}
	}
	return Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
}

func (s *Server) saved(st app.ConfigState) map[string]any {
	return map[string]any{"serial": st.Serial, "etag": st.ETag()}
}

// addrAPIError words a refused address form through the API message
// catalog, so it reaches the user in their language.
func addrAPIError(err error) error {
	var ae *addrcheck.Error
	if errors.As(err, &ae) {
		if ae.Suggestion == "" {
			return Errorf(http.StatusBadRequest, CodeInvalid,
				"%q is not a valid IP address or host name", ae.Host)
		}
		return Errorf(http.StatusBadRequest, CodeInvalid,
			"%q can be read more than one way; write %s if that is the address you mean",
			ae.Host, ae.Suggestion)
	}
	return Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
}

func (s *Server) monitorCreate(w http.ResponseWriter, r *http.Request) (any, error) {
	var req recordReq
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	spec := req.spec()
	if spec.Name == "" {
		e := Errorf(http.StatusBadRequest, CodeInvalid, "%s is required", "name")
		e.Extra = map[string]any{"option": "name"}
		return nil, e
	}
	if ai := authOf(r); len(ai.areas) > 0 {
		if req.Record.Area == nil {
			spec.Area = ai.areas[0] // into the caller's own section
		}
		if !ai.allowsArea(spec.Area) {
			return nil, errOutsideAreas
		}
	}
	if err := groupOfNewRecord(authOf(r), &spec); err != nil {
		return nil, err
	}
	if s.app.EffectiveConfig().HasName(spec.Name) {
		return nil, Errorf(http.StatusConflict, CodeConflict, "%s already exists", spec.Name)
	}
	if !config.IsMonitorType(spec.Type) {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "unknown type %s", spec.Type)
	}
	if err := addrcheck.CheckTarget(spec.Type, spec.Target); err != nil {
		return nil, targetError(err)
	}
	if err := checkCompositeMembers(r, spec); err != nil {
		return nil, err
	}
	if strings.EqualFold(spec.Type, "EXEC") {
		// Scripts are copied to each node by hand: a new script check
		// starts paused and is enabled once they are in place.
		var opts []config.Opt
		for _, o := range spec.Opts {
			if o.Key != "disabled" {
				opts = append(opts, o)
			}
		}
		spec.Opts = append(opts, config.Opt{Key: "disabled", Value: "yes"})
	}
	var st app.ConfigState
	err := s.saveWithSecrets(r, req, spec, "", func(spec config.RecordSpec) (err error) {
		st, err = s.editConfig(r, req.Message, s.guardSave(authOf(r), func(f *config.File) error { return f.UpsertRecord(spec) }))
		return err
	})
	if err != nil {
		return nil, s.monitorError(err, spec)
	}
	a := auditOf(r).note("type", spec.Type).note("check", spec.Target)
	a.target, a.area = spec.Name, spec.Area
	out := s.savedRecord(st, spec.Name)
	out["name"] = spec.Name
	out["id"] = s.app.Store().MonitorID(spec.Name)
	return out, nil
}

func (s *Server) monitorUpdate(w http.ResponseWriter, r *http.Request) (any, error) {
	name := s.monitorParam(r)
	var req recordReq
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if s.findMonitor(name) == nil || !seesMonitor(r, name) {
		return nil, notFound("monitor")
	}
	spec := req.spec()
	if cur := s.findMonitor(name); cur != nil {
		restored := keepHidden(&spec, cur.Opts, cur.Target)
		if restored && readOnly(r) && (!sameTargetEndpoint(cur.Target, spec.Target) || specOpt(spec, "proxy") != cur.Opts["proxy"]) {
			return nil, errSecretAdmin
		}
		// A changed target is new input and is judged like one; an
		// unchanged legacy address does not block editing the rest.
		if err := addrcheck.CheckTarget(spec.Type, spec.Target); err != nil {
			newHost, _ := addrcheck.TargetHost(spec.Type, spec.Target)
			oldHost, _ := addrcheck.TargetHost(cur.Type, cur.Target)
			if newHost != oldHost {
				return nil, targetError(err)
			}
		}
	}
	if spec.Name == "" {
		spec.Name = name
	}
	if ai := authOf(r); !s.allowsMonitor(ai, name) || (spec.MoveArea && !ai.allowsArea(spec.Area)) {
		return nil, errOutsideAreas
	}
	if err := groupOfNewRecord(authOf(r), &spec); err != nil {
		return nil, err
	}
	if err := checkCompositeMembers(r, spec); err != nil {
		return nil, err
	}
	if s.isSiteLocal(name) {
		del := ""
		if spec.Name != name {
			del = name
		}
		if ai := authOf(r); ai != nil && !ai.scopes["admin"] {
			next, err := s.app.SiteLocalAfter(&spec, del)
			if err != nil {
				return nil, s.monitorError(err, spec)
			}
			if err := siteLocalAllowed(ai, s.app.SiteLocalConfig(), next); err != nil {
				return nil, err
			}
		}
		if err := s.saveWithSecrets(r, req, spec, name, func(spec config.RecordSpec) error {
			return s.app.EditSiteLocalRecord(authOf(r).user, &spec, del)
		}); err != nil {
			return nil, s.monitorError(err, spec)
		}
		return map[string]any{"name": spec.Name, "id": s.app.Store().MonitorID(spec.Name), "site_local": true}, nil
	}
	// If-Match is checked before a credential is written: it lives outside
	// the file, and a stale form must not replace it. Storing it changes
	// the record's etag, so inside the edit only the line is checked again.
	lineTag, err := s.matchedLine(r, name)
	if err != nil {
		return nil, s.configError(err)
	}
	var st app.ConfigState
	err = s.saveWithSecrets(r, req, spec, name, func(spec config.RecordSpec) (err error) {
		st, err = s.editConfig(r, req.Message, s.guardSave(authOf(r), func(f *config.File) error {
			if lineTag != "" && f.RecordETag(name) != lineTag {
				return errPrecondition{s.etagOf(f, name)}
			}
			if spec.Name != name {
				if err := f.RenameRecord(name, spec.Name); err != nil {
					return err
				}
			}
			return f.UpsertRecord(spec)
		}))
		return err
	})
	if err != nil {
		return nil, s.monitorError(err, spec)
	}
	return s.savedRecord(st, spec.Name), nil
}

func (s *Server) monitorDelete(w http.ResponseWriter, r *http.Request) (any, error) {
	name := s.monitorParam(r)
	if s.findMonitor(name) == nil || !seesMonitor(r, name) {
		return nil, notFound("monitor")
	}
	if !s.allowsMonitor(authOf(r), name) {
		return nil, errOutsideAreas
	}
	if s.isSiteLocal(name) {
		if err := s.app.EditSiteLocalRecord(authOf(r).user, nil, name); err != nil {
			return nil, s.configError(err)
		}
		return map[string]any{"name": name, "site_local": true}, nil
	}
	st, err := s.editConfig(r, "delete "+name, s.ifMatch(r, name, func(f *config.File) error { return f.DeleteRecord(name) }))
	if err != nil {
		return nil, s.configError(err)
	}
	return s.saved(st), nil
}

// monitorBulkDelete deletes several monitors in one configuration change,
// so a selection in the list costs one new serial, not one per monitor.
// With etags, a monitor someone else changed meanwhile fails the whole
// request and nothing is deleted.
func (s *Server) monitorBulkDelete(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Names []string          `json:"names"`
		ETags map[string]string `json:"etags"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if len(req.Names) == 0 {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "no monitors given")
	}
	for _, name := range req.Names {
		if s.findMonitor(name) == nil || !seesMonitor(r, name) {
			return nil, notFound("monitor")
		}
		if !s.allowsMonitor(authOf(r), name) {
			return nil, errOutsideAreas
		}
	}
	msg := "delete " + strings.Join(req.Names, ", ")
	auditOf(r).target = strings.Join(req.Names, ", ")
	var shared, local []string
	for _, name := range req.Names {
		if s.isSiteLocal(name) {
			local = append(local, name)
		} else {
			shared = append(shared, name)
		}
	}
	for _, name := range local {
		if err := s.app.EditSiteLocalRecord(authOf(r).user, nil, name); err != nil {
			return nil, s.configError(err)
		}
	}
	if len(shared) == 0 {
		return map[string]any{"site_local": true}, nil
	}
	st, err := s.editConfig(r, msg, func(f *config.File) error {
		for _, name := range shared {
			if want := req.ETags[name]; want != "" {
				if cur := s.etagOf(f, name); cur == "" || !etagListHas(want, cur) {
					return errPrecondition{cur}
				}
			}
			if err := f.DeleteRecord(name); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, s.configError(err)
	}
	return s.saved(st), nil
}

// errPausedRequired refuses a pause request that does not say which way:
// an empty body is not taken as "resume".
var errPausedRequired = Errorf(http.StatusBadRequest, CodeInvalid, "paused is required: true to pause, false to resume")

// monitorBulkPause pauses or resumes several monitors on this site only.
// Monitors already in the wanted local state are left alone; when resuming,
// a script check whose script is missing on some node is skipped unless
// force is set, and its name is returned in "skipped".
func (s *Server) monitorBulkPause(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Names  []string          `json:"names"`
		Paused *bool             `json:"paused"`
		Force  bool              `json:"force"`
		ETags  map[string]string `json:"etags"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if req.Paused == nil {
		return nil, errPausedRequired
	}
	paused := *req.Paused
	if len(req.Names) == 0 {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "no monitors given")
	}
	etags := s.recordETags()
	var names, skipped []string
	seen := map[string]bool{}
	for _, name := range req.Names {
		m := s.findMonitor(name)
		if m == nil || !seesMonitor(r, name) {
			return nil, notFound("monitor")
		}
		if !s.allowsMonitor(authOf(r), name) {
			return nil, errOutsideAreas
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		if want := req.ETags[name]; want != "" {
			cur := etags[name]
			if cur == "" || !etagListHas(want, cur) {
				return nil, &APIError{Status: http.StatusPreconditionFailed, Code: CodeChanged, Message: errPrecondition{cur}.Error(), Extra: map[string]any{"record_etag": cur}}
			}
		}
		if s.app.EffectivelyPaused(name) == paused {
			continue
		}
		if !paused && m.Type == "EXEC" && !req.Force && len(s.scriptProblems(name)) > 0 {
			skipped = append(skipped, name)
			continue
		}
		names = append(names, name)
	}
	if skipped == nil {
		skipped = []string{}
	}
	if len(names) == 0 {
		return map[string]any{"changed": 0, "skipped": skipped, "site_local": true}, nil
	}
	auditOf(r).target = strings.Join(names, ", ")
	changed, err := s.app.SetLocalPaused(names, paused, authOf(r).user)
	if err != nil {
		if errors.Is(err, engine.ErrNotFound) {
			return nil, notFound("monitor")
		}
		return nil, err
	}
	return map[string]any{"changed": changed, "skipped": skipped, "site_local": true}, nil
}

// monitorPause pauses or resumes one monitor on this site only.
func (s *Server) monitorPause(w http.ResponseWriter, r *http.Request) (any, error) {
	name := s.monitorParam(r)
	if !seesMonitor(r, name) {
		return nil, notFound("monitor")
	}
	if !s.allowsMonitor(authOf(r), name) {
		return nil, errOutsideAreas
	}
	var req struct {
		Paused *bool `json:"paused"`
		Force  bool  `json:"force"` // enable although some nodes lack the script
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if req.Paused == nil {
		return nil, errPausedRequired
	}
	paused := *req.Paused
	cfg := s.app.EffectiveConfig()
	m := cfg.FindMonitor(name)
	if m == nil {
		return nil, notFound("monitor")
	}
	if want := strings.TrimSpace(r.Header.Get("If-Match")); want != "" && want != "*" {
		cur := s.recordETags()[name]
		if cur == "" || !etagListHas(want, cur) {
			return nil, &APIError{Status: http.StatusPreconditionFailed, Code: CodeChanged, Message: errPrecondition{cur}.Error(), Extra: map[string]any{"record_etag": cur}}
		}
	}
	if m.Type == "EXEC" && !paused && !req.Force {
		if bad := s.scriptProblems(name); len(bad) > 0 {
			e := Errorf(http.StatusConflict, CodeScriptsMissing, "the script of %s is missing or not executable on %d node(s)", name, len(bad))
			e.Extra = map[string]any{"nodes": bad, "plugin": probeName(m.Target, m.Opts)}
			return nil, e
		}
	}
	auditOf(r).target = name
	changed, err := s.app.SetLocalPaused([]string{name}, paused, authOf(r).user)
	if err != nil {
		if errors.Is(err, engine.ErrNotFound) {
			return nil, notFound("monitor")
		}
		return nil, err
	}
	return map[string]any{
		"name":       name,
		"paused":     s.app.EffectivelyPaused(name),
		"changed":    changed,
		"site_local": true,
		"etag":       s.recordETags()[name],
	}, nil
}

func (s *Server) monitorCheck(w http.ResponseWriter, r *http.Request) (any, error) {
	if !seesMonitor(r, s.monitorParam(r)) {
		return nil, notFound("monitor")
	}
	// A check sends packets to the target: an account limited to sections
	// starts one only for a monitor of its own, as it pauses or changes one.
	if !s.allowsMonitor(authOf(r), s.monitorParam(r)) {
		return nil, errOutsideAreas
	}
	var before time.Time
	if row, ok := s.app.Engine().Row(s.monitorParam(r)); ok {
		before = row.LastCheck
	}
	err := s.app.Engine().CheckByHand(s.monitorParam(r))
	switch {
	case errors.Is(err, engine.ErrNotFound):
		return nil, notFound("monitor")
	case errors.Is(err, engine.ErrRateLimited):
		return nil, rateLimited(s.app.EffectiveConfig().Tunables.Duration("probe.check-now-rate"))
	case err != nil:
		return nil, err
	}
	// The check runs now; wait for its result, so the answer is the state
	// and not "queued". A check that outlasts the wait (a slow target)
	// is reported as still running and shows up in the list when done.
	name := s.monitorParam(r)
	if row, ok := s.awaitCheck(r.Context(), name, before); ok {
		return map[string]any{"queued": false, "done": true, "status": row.Status, "reason": row.Reason, "detail": row.Detail,
			"latency_ms": row.LatencyMS, "last_check": row.LastCheck}, nil
	}
	w.WriteHeader(http.StatusAccepted)
	return map[string]any{"queued": true, "done": false}, nil
}

// awaitCheck waits until the monitor has a result newer than before, for
// as long as the check itself may take (its timeout, and a little more).
func (s *Server) awaitCheck(ctx context.Context, name string, before time.Time) (engine.MonitorRow, bool) {
	wait := 8 * time.Second
	if m := s.app.EffectiveConfig().FindMonitor(name); m != nil && m.Timeout > 0 {
		wait = min(m.Timeout+3*time.Second, 30*time.Second)
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if row, ok := s.app.Engine().Row(name); ok && row.LastCheck.After(before) {
			return row, true
		}
		select {
		case <-ctx.Done():
			return engine.MonitorRow{}, false
		case <-deadline.C:
			return engine.MonitorRow{}, false
		case <-tick.C:
		}
	}
}

// probeResultJSON is a probe result as the API shows it: latency in
// milliseconds and the exchanged packets in hex, for the packet viewer.
type probeResultJSON struct {
	Vote      string             `json:"vote"`
	Reason    string             `json:"reason"`
	Detail    string             `json:"detail"`
	LatencyMS float64            `json:"latency_ms"`
	Depth     string             `json:"depth"`
	Degraded  bool               `json:"degraded"`
	Metrics   map[string]float64 `json:"metrics,omitempty"`
	Evidence  *evidenceJSON      `json:"evidence,omitempty"`
	TLS       *probe.TLSInfo     `json:"tls,omitempty"`
}

type evidenceJSON struct {
	Peer        string        `json:"peer,omitempty"`
	RequestHex  string        `json:"request_hex,omitempty"`
	ResponseHex string        `json:"response_hex,omitempty"`
	Decoded     []probe.Field `json:"decoded,omitempty"`
}

func resultJSON(res probe.Result) probeResultJSON {
	out := probeResultJSON{Vote: string(res.Vote), Reason: res.Reason, Detail: res.Detail, LatencyMS: float64(res.Latency) / 1e6,
		Depth: string(res.Depth), Degraded: res.Degraded, Metrics: res.Metrics, TLS: res.TLS}
	if e := res.Evidence; e != nil {
		out.Evidence = &evidenceJSON{Peer: e.Peer, RequestHex: hex.EncodeToString(e.Request), ResponseHex: hex.EncodeToString(e.Response), Decoded: e.Decoded}
	}
	return out
}

// probeOnce runs a check from an unsaved record ("test now").
func (s *Server) probeOnce(w http.ResponseWriter, r *http.Request) (any, error) {
	var req recordReq
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	spec := req.spec()
	if spec.Name == "" {
		spec.Name = "probe-test"
	}
	if err := addrcheck.CheckTarget(spec.Type, spec.Target); err != nil {
		return nil, targetError(err)
	}
	ai := authOf(r)
	admin := ai == nil || ai.scopes["admin"]
	if !admin {
		// A test runs from this machine with the administrator's credentials
		// and network: others may not use saved secrets, switch off the
		// metadata guard or reach the machine itself, and see no reply bytes.
		if usesSecret(spec.Target) || slices.ContainsFunc(spec.Opts, func(o config.Opt) bool { return usesSecret(o.Value) }) {
			return nil, errSecretAdmin
		}
	}
	cur := s.app.Config()
	text := strings.TrimRight(cur.Text, "\n") + "\n" + spec.Render() + "\n"
	if old := cur.Config.FindMonitor(spec.Name); old != nil {
		if !admin && !seesMonitor(r, old.Name) {
			return nil, Errorf(http.StatusForbidden, CodeForbidden, "monitor is outside your allowed groups")
		}
		f, diags := config.Parse("monitors.conf", []byte(cur.Text))
		if config.HasErrors(diags) {
			return nil, s.monitorError(&app.InvalidError{Diags: diags}, spec)
		}
		if err := f.UpsertRecord(spec); err != nil {
			return nil, s.monitorError(err, spec)
		}
		text = string(f.Bytes())
	}
	cfg, diags := s.app.ValidateConfig([]byte(text))
	if config.HasErrors(diags) {
		return nil, s.monitorError(&app.InvalidError{Diags: diags}, spec)
	}
	m := cfg.FindMonitor(spec.Name)
	if m == nil || m.Type == "PUSH" || m.Type == "COMPOSITE" {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "nothing to probe")
	}
	if ai := authOf(r); config.RunsPrograms(m.Type) && ai != nil && !ai.scopes["admin"] {
		return nil, errExecAdmin
	}
	// Judged on the effective record, so an option a $DEFAULT gives it
	// counts the same as one written on it.
	if !admin && (len(m.Refs) > 0 || usesSecret(m.Target) || monitorUsesSecretOpt(m.Opts) || monitorAdminOnly(m)) {
		return nil, errSecretAdmin
	}
	if !admin && config.LocalGuarded(m) {
		return nil, Errorf(http.StatusForbidden, CodeForbidden, "only administrators may test this machine's own address or lift the cloud-metadata guard")
	}
	ps, err := app.ProbeSpec(m, s.app.Resolver())
	if err != nil {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
	}
	app.ApplyProbeDefaults(&ps, s.app.EffectiveConfig().Tunables)
	if !admin {
		// The check above sees only the written aim: the dial refuses the
		// machine's own address whatever a name or a redirect leads to.
		ps.Opts = maps.Clone(ps.Opts)
		if ps.Opts == nil {
			ps.Opts = map[string]string{}
		}
		ps.Opts[probe.NoLocal] = "yes"
	}
	ctx, cancel := context.WithTimeout(r.Context(), ps.Timeout+5*time.Second)
	defer cancel()
	res := s.app.Engine().ProbeOnce(ctx, ps)
	redactProbeResult(&res, admin, ps.Opts)
	return resultJSON(res), nil
}

// sameCheck tells the monitor form, while a monitor is being written,
// which monitors already check exactly the same thing (they could share
// one check) and how many others watch the same host. exclude is the
// monitor being edited.
func (s *Server) sameCheck(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		recordReq
		Exclude string `json:"exclude"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	type mon struct {
		Name  string `json:"name"`
		Title string `json:"title"`
	}
	out := struct {
		Same []mon `json:"same"`
		Host int   `json:"host"`
	}{Same: []mon{}}
	cur := s.app.Config()
	spec := req.spec()
	spec.Name = "same-check-draft"
	for cur.Config.FindMonitor(spec.Name) != nil {
		spec.Name += "-"
	}
	text := strings.TrimRight(cur.Text, "\n") + "\n" + spec.Render() + "\n"
	cfg, diags := s.app.ValidateConfig([]byte(text))
	draft := cfg.FindMonitor(spec.Name)
	if draft == nil || config.HasErrors(diags) && draftHasErrors(diags, text) {
		return out, nil // still being written
	}
	key, host := draft.CheckKey(), draft.HostKey()
	for _, m := range cur.Config.Monitors {
		switch {
		case m.Name == req.Exclude || m.Disabled || !seesMonitor(r, m.Name):
		case key != "" && m.CheckKey() == key:
			out.Same = append(out.Same, mon{m.Name, m.Title})
		case host != "" && m.Type != "PUSH" && m.HostKey() == host:
			out.Host++
		}
	}
	return out, nil
}

// draftHasErrors reports errors on the record appended last.
func draftHasErrors(diags []config.Diagnostic, text string) bool {
	last := strings.Count(text, "\n")
	for _, d := range diags {
		if d.Severity == config.SevError && d.Pos.Line >= last {
			return true
		}
	}
	return false
}

// quickadd turns one-line shorthands ("udp 10.1.1.1:snmp", "https://x")
// into records.
func (s *Server) quickadd(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	type rec struct {
		Name     string            `json:"name"`
		Type     string            `json:"type"`
		Target   string            `json:"target"`
		Opts     map[string]string `json:"opts"`
		Text     string            `json:"text"`
		Warnings []string          `json:"warnings"`
	}
	type lineErr struct {
		Line int    `json:"line"`
		Msg  string `json:"msg"`
	}
	out := struct {
		Records []rec     `json:"records"`
		Errors  []lineErr `json:"errors"`
	}{Records: []rec{}, Errors: []lineErr{}}
	cur := s.app.Config()
	used := map[string]bool{}
	for _, m := range cur.Config.Monitors {
		// An account limited to groups is not told, by a name taken, that
		// a monitor of another group exists.
		if seesMonitor(r, m.Name) {
			used[m.Name] = true
		}
	}
	refuse := func(line int, err error) {
		msg := err.Error()
		var ae *APIError
		if errors.As(err, &ae) {
			msg = ae.localized(requestLang(r)).Message
		}
		out.Errors = append(out.Errors, lineErr{line, msg})
	}
	// The lines are judged together, in one pass over the configuration:
	// one pass a line would take minutes for a long list on a large one.
	type entry struct {
		line int
		spec config.RecordSpec
	}
	text := strings.TrimRight(cur.Text, "\n") + "\n"
	first := strings.Count(text, "\n") + 1
	var entries []entry
	for i, line := range strings.Split(req.Text, "\n") {
		if line = quickLine(line); line == "" {
			continue
		}
		if len(entries)+len(out.Errors) >= quickMaxLines {
			refuse(i+1, quickErr("at most %d lines at once; add the others afterwards", quickMaxLines))
			break
		}
		spec, err := quickRecord(line, used)
		if err == nil && strings.ContainsAny(spec.Render(), "\n\r") {
			err = quickErr("%s: invalid value; a valid example is %s", "target", "10.0.0.5")
		}
		if err != nil {
			refuse(i+1, err)
			continue
		}
		used[spec.Name] = true
		entries = append(entries, entry{i + 1, spec})
		text += spec.Render() + "\n"
	}
	found := map[int][]config.Diagnostic{}
	if len(entries) > 0 {
		cfg, diags := s.app.ValidateConfig([]byte(text))
		if cfg != nil { // said once and now, not by each of them as it is added
			if d := s.app.MonitorLimitDiag(cfg); d != nil {
				refuse(entries[len(entries)-1].line, errors.New(i18n.Detail(requestLang(r), d.Msg)))
			}
		}
		for _, d := range diags {
			if n := d.Pos.Line - first; n >= 0 && n < len(entries) { // the others are of the file as it is
				found[n] = append(found[n], d)
			}
		}
	}
	for n, e := range entries {
		rc := rec{Name: e.spec.Name, Type: e.spec.Type, Target: e.spec.Target, Opts: map[string]string{}, Text: e.spec.Render(), Warnings: []string{}}
		for _, o := range e.spec.Opts {
			rc.Opts[o.Key] = o.Value
		}
		bad := false
		for _, d := range found[n] {
			if d.Code == "duplicate_name" && !seesMonitor(r, e.spec.Name) {
				// A monitor of another group has the name: the answer is
				// the same as if it were free; saving it is what refuses.
				continue
			}
			if d.Severity == config.SevError {
				if !bad {
					why := strings.TrimPrefix(d.Msg, e.spec.Name+": ")
					if _, ae := explain(e.spec, d.Code, why); ae != nil {
						refuse(e.line, ae)
					} else {
						refuse(e.line, errors.New(i18n.Detail(requestLang(r), why)))
					}
				}
				bad = true
			} else if d.Code == "same_check" && groupOf(r) != nil {
				// It names a monitor the caller may not see.
				continue
			} else if d.Code == "plaintext_secret" && (rc.Opts["password"] != "" || rc.Opts["basic"] != "") && !readOnly(r) {
				continue // it is stored encrypted when the monitor is added
			} else {
				rc.Warnings = append(rc.Warnings, i18n.Detail(requestLang(r), d.Msg))
			}
		}
		if !bad {
			out.Records = append(out.Records, rc)
		}
	}
	slices.SortStableFunc(out.Errors, func(a, b lineErr) int { return a.Line - b.Line })
	return out, nil
}

// CodeScriptsMissing refuses to enable a script check some nodes cannot run.
const CodeScriptsMissing = "scripts_missing"

func probeName(target string, o map[string]string) string { return probe.PluginOf(target, o) }

// shownRatio is the uptime to show for a window: nil (shown as —) while
// the monitor was watched for less than uptime.min-coverage of it, so a
// monitor added an hour ago does not claim a 30-day figure.
func (s *Server) shownRatio(u store.Uptime) *float64 {
	if u.Coverage < s.app.EffectiveConfig().Tunables.Float("uptime.min-coverage") {
		return nil
	}
	return u.Ratio
}

// durSeconds turns "15", "15s", ">=5m" or "<1h" into the same comparison
// in whole seconds, so "interval:>5m" and "interval:>300" mean one thing.
func durSeconds(v string) string {
	v = strings.TrimSpace(v)
	op := ""
	for _, p := range []string{"<=", ">=", "<", ">", "="} {
		if strings.HasPrefix(v, p) {
			op, v = p, v[len(p):]
			break
		}
	}
	mult := 1
	switch {
	case strings.HasSuffix(v, "h"):
		mult, v = 3600, strings.TrimSuffix(v, "h")
	case strings.HasSuffix(v, "m"):
		mult, v = 60, strings.TrimSuffix(v, "m")
	case strings.HasSuffix(v, "s"):
		v = strings.TrimSuffix(v, "s")
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return "x"
	}
	return op + strconv.Itoa(n*mult)
}

func checkCompositeMembers(r *http.Request, spec config.RecordSpec) error {
	if !strings.EqualFold(spec.Type, "COMPOSITE") || !readOnly(r) {
		return nil
	}
	for _, member := range strings.Split(specOpt(spec, "members"), ",") {
		member = strings.TrimSpace(member)
		if member != "" && !seesMonitor(r, member) {
			return Errorf(http.StatusForbidden, CodeForbidden, "composite member %q is outside your allowed groups", member)
		}
	}
	return nil
}

// monitorAdminOnly reports whether a monitor runs an SQL query, reads what
// a database collection holds or writes into a broker: what only an
// administrator may save, and so may test.
func monitorAdminOnly(m *config.Monitor) bool {
	for k, v := range m.Opts {
		if v != "" && (readsDatabase(m.Written, k) || readsDatabase(m.Type, k) || readsDatabase(m.Opts["proto"], k)) {
			return true
		}
	}
	return false
}

func monitorUsesSecretOpt(opts map[string]string) bool {
	for _, v := range opts {
		if usesSecret(v) {
			return true
		}
	}
	return false
}

func redactProbeResult(res *probe.Result, admin bool, opts map[string]string) {
	if admin {
		return
	}
	res.Evidence = nil
	res.Detail = notify.ScrubText(res.Detail)
	if opts["app"] == "metrics" && res.Metrics != nil {
		wantField := opts["field"]
		for k := range res.Metrics {
			if strings.HasPrefix(k, "app.") && (wantField == "" || k != "app."+wantField) {
				delete(res.Metrics, k)
			}
		}
	}
}
