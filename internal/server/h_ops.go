package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/githubflyideas/unagikuma/internal/app"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// ---- overview ----

// pathView is one probe node's way out, for the overview diagram: its
// gateway, its uplink as the local network detector judges it, and the
// internet exit it pings.
type pathView struct {
	Name    string         `json:"name"`
	Title   string         `json:"title,omitempty"`
	Region  string         `json:"region,omitempty"`
	Self    bool           `json:"self,omitempty"`
	Master  bool           `json:"master,omitempty"` // of a cluster; alone, a machine is nobody's
	Online  bool           `json:"online"`
	Gateway map[string]any `json:"gateway"`
	Uplink  string         `json:"uplink"`
	Exit    map[string]any `json:"exit"`
}

func pathOf(n nodeView, h *engine.Health) pathView {
	p := pathView{Name: n.Name, Title: n.Title, Region: n.Region, Self: n.Self, Online: n.Online, Uplink: "unknown"}
	if h != nil && n.Online {
		p.Gateway = map[string]any{"addr": h.Gateway, "ok": h.GatewayOK, "state": h.GatewayState, "rtt_ms": float64(h.GatewayRTT) / 1e6, "note": h.GatewayNote}
		p.Uplink = h.Uplink
		p.Exit = exitJSON(*h)
	}
	return p
}

func exitJSON(h engine.Health) map[string]any {
	if h.Exit == "" {
		return nil
	}
	return map[string]any{"addr": h.Exit, "ok": h.ExitOK, "rtt_ms": float64(h.ExitRTT) / 1e6, "checked": tp(h.ExitAt), "idle": h.ExitIdle}
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) (any, error) {
	if ts := groupOf(r); ts != nil {
		return s.groupOverview(r), nil
	}
	ov := s.app.Engine().Overview()
	now := s.now()
	counts := map[string]int{"total": 0}
	for k, v := range ov.Counts {
		counts[k] = v
		counts["total"] += v
	}
	week, _ := s.app.Store().Counters(now.AddDate(0, 0, -7))
	h := ov.Health
	cfg := s.app.EffectiveConfig()
	layout, nodes, paths := s.overviewNodes(&h)
	out := map[string]any{
		"instance": s.app.Instance(), "serial": ov.Serial, "layout": layout, "counts": counts, "unhandled": ov.Unhandled,
		"degraded": ov.Degraded, "confirming": ov.Confirming, "value_week": week, "health": s.overviewHealth(ov), "channels": s.channelHealth24h(cfg, now), "expiring": expiringSoon(s.app.Engine().Rows()),
		"open_system": ov.OpenSystem, "pending_notifications": ov.PendingIntents, "banner": s.bannerFor(r),
		"alerting_configured": alertingConfigured(cfg), "dns": dnsInUse(), "nodes": nodes, "paths": paths, "tactical": s.tactical(r), "script_problems": s.scriptCount(),
		"superseded": s.app.SupersededBy(), "term": s.app.Term(), "contact_issues": len(s.app.ChannelIssues()),
		"people": len(s.app.Directory().People()), "status_pages": len(cfg.StatusPages), "announcements": announcementCount(s), "storage": s.app.Store().WriteHealth(),
	}
	// Over the monitor limit (an import can take an installation past
	// it): the console says so until the count is back within it or a
	// licence raises it. Nothing is switched off.
	if mc := s.app.MonitorCap(); mc.Over {
		out["monitor_over"] = mc
	}
	return out, nil
}

// overviewHealth is this machine's network health, heartbeat and last
// interruption, as the overview shows them.
func (s *Server) overviewHealth(ov engine.Overview) map[string]any {
	h := ov.Health
	hb := s.app.HeartbeatStatus()
	health := map[string]any{
		"uplink":      map[string]any{"state": h.Uplink, "since": tp(h.UplinkSince), "suspected": h.Suspected, "wan_domains": h.WANDomains, "wan_anchors": h.WANAnchors},
		"gateway":     map[string]any{"addr": h.Gateway, "ok": h.GatewayOK, "state": h.GatewayState, "rtt_ms": float64(h.GatewayRTT) / 1e6, "note": h.GatewayNote},
		"exit":        exitJSON(h),
		"dns_down":    h.DNSDown,
		"heartbeat":   map[string]any{"configured": hb.Configured, "target": hb.Target, "last_ok": tp(hb.LastOK), "last_error": notify.ScrubText(hb.LastError)},
		"anomalies":   ov.Anomalies,
		"interrupted": nil,
	}
	if in := ov.LastInterruption; in != nil {
		health["interrupted"] = map[string]any{"at": in.Start, "kind": in.Kind, "duration_s": int(in.Duration.Seconds())}
	}
	return health
}

// channelHealth is one channel's deliveries over the last 24 hours.
type channelHealth struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Sent24h     int      `json:"sent_24h"`
	Failed24h   int      `json:"failed_24h"`
	SuccessRate *float64 `json:"success_rate"`
	AvgMS       float64  `json:"avg_ms"`
	LastError   string   `json:"last_error,omitempty"`
}

// channelHealth24h is each channel's health over 24h from the
// notification log.
func (s *Server) channelHealth24h(cfg *config.Config, now time.Time) []*channelHealth {
	stats := map[string]*channelHealth{}
	chans := []*channelHealth{}
	for _, c := range cfg.Channels {
		x := &channelHealth{Name: c.Name, Kind: c.Kind}
		stats[c.Name] = x
		chans = append(chans, x)
	}
	p, err := s.app.Store().Deliveries("", 0, 1000)
	if err != nil {
		return chans
	}
	lat := map[string]float64{}
	for _, d := range p.Items {
		if now.Sub(d.At) > 24*time.Hour {
			break
		}
		for _, a := range d.Attempts {
			if x := stats[a.Channel]; x != nil {
				x.count(a.OK, a.Error)
				lat[a.Channel] += float64(a.Latency) / 1e6
			}
		}
	}
	for name, x := range stats {
		if x.Sent24h > 0 {
			r := 1 - float64(x.Failed24h)/float64(x.Sent24h)
			x.SuccessRate, x.AvgMS = &r, lat[name]/float64(x.Sent24h)
		}
	}
	return chans
}

// count adds one delivery attempt; the newest failure's error is kept.
func (x *channelHealth) count(ok bool, errText string) {
	x.Sent24h++
	if !ok {
		x.Failed24h++
		if x.LastError == "" {
			x.LastError = notify.ScrubText(errText)
		}
	}
}

// expiry is a certificate or a domain registration a check watches, and
// how many days before its end the check warns and fails (0: never).
type expiry struct {
	Monitor  string  `json:"monitor"`
	Title    string  `json:"title"`
	Days     float64 `json:"days"`
	Warn     float64 `json:"warn_days"`
	Critical float64 `json:"critical_days"`
	What     string  `json:"what"` // cert | domain
}

// expiries is what the last result of a monitor says about them.
func expiries(m engine.MonitorRow) []expiry {
	var out []expiry
	for _, what := range []string{"cert", "domain"} {
		if d, ok := m.Metrics[what+".days"]; ok {
			out = append(out, expiry{m.Name, m.Title, d, m.Metrics[what+".warn"], m.Metrics[what+".critical"], what})
		}
	}
	return out
}

// expiringSoon lists the certificates and domain registrations of the
// monitors in rows that are inside the window in which their own check
// warns, or have expired, soonest first.
func expiringSoon(rows []engine.MonitorRow) []expiry {
	expiring := []expiry{}
	for _, row := range rows {
		for _, x := range expiries(row) {
			if x.Days < max(x.Warn, x.Critical, 0) {
				expiring = append(expiring, x)
			}
		}
	}
	sort.Slice(expiring, func(i, j int) bool { return expiring[i].Days < expiring[j].Days })
	return expiring
}

// alertingConfigured says whether problems reach someone: there are
// alert channels (the default policy), system channels, or a monitor that
// names a policy of its own with channels (what an import from Uptime
// Kuma creates: one policy per set of notifications, named on each
// monitor, and no default).
func alertingConfigured(cfg *config.Config) bool {
	has := func(name string) bool {
		p := cfg.FindPolicy(name)
		return name != "" && p != nil && len(p.Chain) > 0
	}
	if has("default") || has("system") {
		return true
	}
	for _, m := range cfg.Monitors {
		if has(m.Policy) {
			return true
		}
	}
	return false
}

// overviewNodes is the layout, the node panel and each probing node's
// check path. The node panel appears only once there are remote nodes: a
// single machine shows no cluster furniture.
func (s *Server) overviewNodes(h *engine.Health) (string, []nodeView, []pathView) {
	views := s.nodeViews()
	layout, nodes := "single", []nodeView{}
	switch {
	case s.app.ReplicaStatus().Replica && len(views) <= 2:
		layout, nodes = "replica", views
	case len(views) > 1:
		layout, nodes = "cluster", views
	}
	paths := []pathView{}
	for _, v := range views {
		if !v.Probe {
			continue
		}
		p := pathOf(v, v.Health)
		if v.Self {
			p = pathOf(v, h)
		}
		p.Master = len(views) > 1 && v.Name == s.app.EffectiveConfig().MName
		paths = append(paths, p)
	}
	return layout, nodes, paths
}

// ---- incidents ----

func (s *Server) incidents(w http.ResponseWriter, r *http.Request) (any, error) {
	state := r.URL.Query().Get("state")
	switch state {
	case "unhandled", "handled":
		now := s.now()
		var out []store.IncidentRow
		for _, inc := range s.app.Engine().OpenIncidents() {
			if !inc.State.Open() || inc.State.Drill {
				continue
			}
			if !seesMonitor(r, inc.Monitor) {
				continue
			}
			if engine.Unhandled(&inc, now) == (state == "unhandled") {
				row := store.IncidentRowOf(inc)
				row.Acks, _ = s.app.Store().Acks(inc.ID)
				out = append(out, row)
			}
		}
		if out == nil {
			out = []store.IncidentRow{}
		}
		return map[string]any{"items": out, "next_cursor": nil, "machines": s.machinesOf(r, out)}, nil
	case "resolved", "all", "open":
	default:
		state = "all"
	}
	page, err := s.app.Store().IncidentsOf(state, r.URL.Query().Get("monitor"), groupOf(r).list(), qInt64(r, "before"), qInt(r, "limit", 100), s.historySite(r))
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": page.Items, "next_cursor": page.NextCursor, "machines": s.machinesOf(r, page.Items)}, nil
}

// machineView is a machine some of the listed problems are on: which of
// its monitors the caller may see, and what to call it. Total counts them.
type machineView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Total    int      `json:"total"`
	Monitors []string `json:"monitors"`
}

// machinesOf lists the machines of incidents, so that a machine that went
// away is one row and not twenty. An account limited to groups sees a
// machine as its own monitors name it: neither what another group calls it
// nor how much of it is theirs.
func (s *Server) machinesOf(r *http.Request, rows []store.IncidentRow) []machineView {
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Monitor != "" && row.System == "" {
			names = append(names, row.Monitor)
		}
	}
	out := []machineView{}
	cfg := s.app.Config().Config
	for _, m := range s.app.Engine().MachinesOf(names) {
		// Not the key itself: it holds the name.
		sum := sha256.Sum256([]byte(m.Key))
		v := machineView{ID: hex.EncodeToString(sum[:8]), Name: m.Name}
		own := ""
		for _, n := range m.Monitors {
			if !seesMonitor(r, n) {
				continue
			}
			v.Monitors = append(v.Monitors, n)
			if c := cfg.FindMonitor(n); c != nil && own == "" {
				own = c.HostKey()
			}
		}
		if len(v.Monitors) < len(m.Monitors) {
			v.Name = own
		}
		if v.Total = len(v.Monitors); v.Total > 1 {
			out = append(out, v)
		}
	}
	return out
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, notFound("incident")
	}
	return id, nil
}

func engineErr(err error) error {
	if errors.Is(err, app.ErrCommentURL) {
		return Errorf(http.StatusBadRequest, CodeInvalid, "%s", err.Error())
	}
	if errors.Is(err, app.ErrSourceUnavailable) {
		return Errorf(http.StatusServiceUnavailable, CodeConflict, "incident source unavailable")
	}
	if errors.Is(err, engine.ErrNotFound) {
		return notFound("incident")
	}
	return err
}

func (s *Server) incidentAck(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	if err := s.incidentGate(r, id); err != nil {
		return nil, err
	}
	var req struct {
		Comment  string `json:"comment"`
		ExpiresS int    `json:"expires_s"`
	}
	_ = decodeJSON(r, s.maxBody(), &req)
	if err := s.app.ActOnIncident(r.Context(), id, app.IncidentAction{Action: "ack", Actor: authOf(r).user, Comment: req.Comment, DurationS: req.ExpiresS}, incidentVia(r)); err != nil {
		return nil, engineErr(err)
	}
	return nil, nil
}

func (s *Server) incidentUnack(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	if err := s.incidentGate(r, id); err != nil {
		return nil, err
	}
	if err := s.app.ActOnIncident(r.Context(), id, app.IncidentAction{Action: "unack", Actor: authOf(r).user}, incidentVia(r)); err != nil {
		return nil, engineErr(err)
	}
	return nil, nil
}

func (s *Server) incidentSilence(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	if err := s.incidentGate(r, id); err != nil {
		return nil, err
	}
	// Flat, or wrapped in "record" like the other write endpoints.
	var req struct {
		DurationS int `json:"duration_s"`
		Record    *struct {
			DurationS int `json:"duration_s"`
		} `json:"record"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if req.Record != nil {
		if req.DurationS != 0 && req.DurationS != req.Record.DurationS {
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "duration_s is given twice with different values")
		}
		req.DurationS = req.Record.DurationS
	}
	return nil, engineErr(s.app.ActOnIncident(r.Context(), id, app.IncidentAction{Action: "silence", Actor: authOf(r).user, DurationS: req.DurationS}, incidentVia(r)))
}

func (s *Server) incidentBulk(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		IDs       []int64 `json:"ids"`
		Action    string  `json:"action"`
		Comment   string  `json:"comment"`
		DurationS int     `json:"duration_s"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if req.Action != "ack" && req.Action != "unack" && req.Action != "silence" {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "action must be ack, unack or silence")
	}
	done := 0
	failed := map[int64]string{}
	for _, id := range req.IDs {
		if err := s.incidentGate(r, id); err != nil {
			failed[id] = err.Error()
			continue
		}
		err := s.app.ActOnIncident(r.Context(), id, app.IncidentAction{Action: req.Action, Actor: authOf(r).user, Comment: req.Comment, DurationS: req.DurationS}, incidentVia(r))
		if err == nil {
			done++
		} else {
			failed[id] = engineErr(err).Error()
		}
	}
	return map[string]any{"done": done, "failed": failed}, nil
}

// ---- events and notifications ----

func (s *Server) events(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	var types []string
	if t := q.Get("type"); t != "" {
		types = strings.Split(strings.ToUpper(t), ",")
		if len(types) > maxEventTypes {
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "type lists at most %d event types", maxEventTypes)
		}
	}
	f := store.EventFilter{Site: s.historySite(r), Monitor: q.Get("monitor"), Only: groupOf(r).list(), Types: types, Severity: q.Get("severity"),
		Text: strings.TrimSpace(q.Get("q")), Before: qInt64(r, "before"), Limit: qInt(r, "limit", 100)}
	if utf8.RuneCountInString(f.Text) > maxEventSearch {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "q is longer than %d characters", maxEventSearch)
	}
	for _, p := range []struct {
		name string
		to   *time.Time
	}{{"since", &f.Since}, {"until", &f.Until}} {
		if v := q.Get(p.name); v != "" {
			at, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return nil, Errorf(http.StatusBadRequest, CodeInvalid, "%s must be a time like 2026-12-01T08:00:00Z", p.name)
			}
			*p.to = at
		}
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && f.Until.Before(f.Since) {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "until is before since")
	}
	return s.app.Store().EventsContext(r.Context(), f)
}

// maxEventTypes bounds the type list of GET /events: there are nine event
// types, and each listed one becomes a query placeholder.
const maxEventTypes = 20

// maxEventSearch bounds the event log's search text: it is matched
// against every event's name and text, so it stays a few words.
const maxEventSearch = 64

func (s *Server) notifications(w http.ResponseWriter, r *http.Request) (any, error) {
	return s.app.Store().Deliveries(r.URL.Query().Get("filter"), qInt64(r, "before"), qInt(r, "limit", 100), s.historySite(r))
}

// ---- configuration ----

func (s *Server) configGet(w http.ResponseWriter, r *http.Request) (any, error) {
	cur := s.app.EffectiveConfigState()
	mode := "ro"
	if s.app.ConfigAuthority() {
		mode = "rw"
	}
	_, diags := s.app.ValidateConfig([]byte(cur.Text))
	if diags == nil {
		diags = []config.Diagnostic{}
	}
	w.Header().Set("ETag", cur.ETag())
	// The configuration text holds the channels' addresses, request bodies
	// and other credentials in forms no pattern catches: administrators only.
	text := cur.Text
	if readOnly(r) {
		text = ""
		diags = scrubDiags(diags)
	}
	return map[string]any{"serial": cur.Serial, "etag": cur.ETag(), "path": s.configPathFor(r), "mode": mode, "text": text,
		"diagnostics": diags, "banner": s.bannerFor(r)}, nil
}

// scrubDiags cleans diagnostic messages for a caller who may not read
// the configuration text they were made from.
func scrubDiags(diags []config.Diagnostic) []config.Diagnostic {
	out := make([]config.Diagnostic, len(diags))
	for i, d := range diags {
		d.Msg = notify.ScrubText(d.Msg)
		out[i] = d
	}
	return out
}

// bannerFor is the configuration banner as this caller may read it.
func (s *Server) bannerFor(r *http.Request) *app.Banner {
	b := s.app.Banner()
	if b == nil || !readOnly(r) {
		return b
	}
	c := *b
	c.Message = notify.ScrubText(c.Message)
	c.Diags = scrubDiags(c.Diags)
	return &c
}

func (s *Server) configPut(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Text    string `json:"text"`
		Message string `json:"message"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if err := s.saveAllowed(authOf(r), []byte(req.Text)); err != nil {
		return nil, err
	}
	st, err := s.app.SaveConfigFrom([]byte(req.Text), r.Header.Get("If-Match"), authOf(r).user, req.Message, s.client(r, authOf(r)))
	if err != nil {
		return nil, s.configError(err)
	}
	return s.saved(st), nil
}

func (s *Server) configValidate(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	cfg, diags := s.app.ValidateConfig([]byte(req.Text))
	if diags == nil {
		diags = []config.Diagnostic{}
	}
	if len(diags) > 0 {
		// The JSON form of a diagnostic hides the data directory; the
		// log still carries the full path from Diagnostic.Error.
		for _, d := range diags {
			s.log.Info("config validate", "diag", d.Error())
		}
	}
	diff := config.UnifiedDiff(s.app.Config().Text, req.Text)
	if readOnly(r) {
		// The diff quotes the current configuration, whose text is
		// administrators only; diagnostics and the change list remain.
		diff = ""
		diags = scrubDiags(diags)
	}
	out := map[string]any{"diagnostics": diags, "diff": diff}
	if !config.HasErrors(diags) {
		changes := config.Diff(s.app.EffectiveConfig(), cfg)
		if changes == nil {
			changes = []config.Change{}
		}
		out["changes"] = changes
	}
	return out, nil
}

func (s *Server) configHistory(w http.ResponseWriter, r *http.Request) (any, error) {
	items, err := s.app.Store().Snapshots(qInt(r, "limit", 50))
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items}, nil
}

func (s *Server) configDiff(w http.ResponseWriter, r *http.Request) (any, error) {
	get := func(k string) (string, error) {
		v := r.URL.Query().Get(k)
		if v == "" || v == "current" {
			return s.app.Config().Text, nil
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return "", Errorf(http.StatusBadRequest, CodeInvalid, "bad serial %q", v)
		}
		sn, err := s.app.Store().SnapshotText(uint32(n))
		if err != nil {
			return "", notFound("version")
		}
		return sn.Text, nil
	}
	a, err := get("from")
	if err != nil {
		return nil, err
	}
	b, err := get("to")
	if err != nil {
		return nil, err
	}
	if readOnly(r) {
		return nil, errConfigAdmin
	}
	return map[string]any{"unified": config.UnifiedDiff(a, b)}, nil
}

func (s *Server) configRollback(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Serial uint32 `json:"serial"`
	}
	if err := decodeJSON(r, s.maxBody(), &req); err != nil {
		return nil, err
	}
	if sn, err := s.app.Store().SnapshotText(req.Serial); err == nil {
		if err := s.saveAllowed(authOf(r), []byte(sn.Text)); err != nil {
			return nil, err
		}
	}
	st, err := s.app.Rollback(req.Serial, authOf(r).user, s.client(r, authOf(r)))
	if err != nil {
		return nil, s.configError(err)
	}
	return s.saved(st), nil
}

func (s *Server) configReload(w http.ResponseWriter, r *http.Request) (any, error) {
	st, err := s.app.BumpSerial(authOf(r).user, s.client(r, authOf(r)))
	if err != nil {
		return nil, s.configError(err)
	}
	return s.saved(st), nil
}

func incidentVia(r *http.Request) string {
	if ai := authOf(r); ai != nil && ai.session {
		return "web"
	}
	return "api"
}
func (s *Server) historySite(r *http.Request) string {
	site := r.URL.Query().Get("site")
	if site == s.app.SiteName() {
		return ""
	}
	return site
}
func (s *Server) historySites(w http.ResponseWriter, r *http.Request) (any, error) {
	return s.app.Store().HistorySites()
}

// dnsInUse names the DNS servers the checks ask: the ones set with
// probe.dns-servers, or this host's own.
func dnsInUse() map[string]any {
	if set := probe.DNSServers(); len(set) > 0 {
		return map[string]any{"servers": set, "custom": true}
	}
	return map[string]any{"servers": netscope.SystemDNS(), "custom": false}
}

func announcementCount(s *Server) int {
	n, err := s.app.Store().AnnouncementCount()
	if err != nil {
		return 0
	}
	return n
}
