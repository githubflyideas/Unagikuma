package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// published returns the monitors a status page shows. Its select= is a
// configuration selector (static fields, checked when the file is
// loaded), matched against the monitors as configured — not the UI's
// search syntax, which reads live fields.
func (s *Server) published(sp *config.StatusPage) []rowJSON {
	cfg := s.app.EffectiveConfig()
	sel, err := config.ParseSelector(sp.Select)
	if err != nil {
		return nil
	}
	var out []rowJSON
	for _, m := range cfg.Monitors {
		if !sel.Match(m) {
			continue
		}
		r, ok := s.app.Engine().Row(m.Name)
		if !ok { // Configured elsewhere: preserve selector coverage without inventing a local verdict.
			r = engine.MonitorRow{Name: m.Name, Title: m.Title, Type: m.Type, Status: engine.StatusUnknown}
		}
		out = append(out, s.rowBase(r, cfg, nil))
	}
	return out
}

func (s *Server) statusPage(name string) *config.StatusPage {
	for _, sp := range s.app.EffectiveConfig().StatusPages {
		if sp.Name == name || strings.TrimPrefix(sp.Path, "/status/") == name {
			return sp
		}
	}
	if name == defaultPageName {
		return s.defaultPage()
	}
	return nil
}

const defaultPageName = "status"

// defaultPage is the public page at /status for an installation that has
// defined no status page of its own: the announcement board and nothing
// else. It shows no monitor (the on-duty wall screen is where every
// monitor is seen, and a tag the owner uses for something else must never
// publish a monitor); a STATUSPAGE record, which says which monitors it
// shows, takes its place.
func (s *Server) defaultPage() *config.StatusPage {
	if len(s.app.EffectiveConfig().StatusPages) > 0 {
		return nil
	}
	// Titled with the product's (or the registered installation's) name
	// and logo, never the instance name: that is the machine's host name
	// unless set, and a public page must not publish it. logo.png is the
	// registered logo once there is one (see serveBranded), so both follow
	// the branding.
	title := strings.TrimSpace(s.app.BrandName())
	if title == "" {
		title = "Status"
	}
	return &config.StatusPage{Name: defaultPageName, Title: title, Logo: "logo.png", Select: "", Path: "/status", Windows: []string{"24h", "7d", "30d", "90d"}}
}

// statusPageJSON is public: only titles, statuses and uptime of the
// selected monitors, never targets or reasons.
func (s *Server) statusPageJSON(w http.ResponseWriter, r *http.Request) {
	sp := s.pageFor(r)
	if sp == nil {
		writeError(w, notFound("status page"))
		return
	}
	// Public and unauthenticated: compute each page at most every
	// statusPageTTL however often it is requested.
	body := s.pageCache.get(sp.Name, s.now(), func() []byte { return s.statusPageBody(sp) })
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=30")
	_, _ = w.Write(body)
}

const statusPageTTL = 30 * time.Second

// pageCache keeps rendered public pages for statusPageTTL.
type pageCache struct {
	mu sync.Mutex
	m  map[string]cachedPage
}

type cachedPage struct {
	at   time.Time
	body []byte
}

func (c *pageCache) get(key string, now time.Time, build func() []byte) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.m[key]; ok && now.Sub(p.at) < statusPageTTL && !now.Before(p.at) {
		return p.body
	}
	if c.m == nil {
		c.m = map[string]cachedPage{}
	}
	b := build()
	c.m[key] = cachedPage{now, b}
	return b
}

func (s *Server) statusPageBody(sp *config.StatusPage) []byte {
	now := s.now()
	type mon struct {
		Title  string              `json:"title"`
		Group  string              `json:"group,omitempty"`
		Status string              `json:"status"`
		Uptime map[string]*float64 `json:"uptime"`
		Cells  []store.Cell        `json:"cells"`
	}
	var mons []mon
	// The overall status must be earned: it is "ok" only when at least
	// one monitor on the page actually holds an ok verdict and nothing
	// is worse. A page whose monitors were never judged (all unknown or
	// pending), or with no monitors at all, reports "unknown" — absence
	// of bad news is not evidence of health.
	worst := "unknown"
	seenOK := false
	for _, rj := range s.published(sp) {
		m := mon{Title: rj.Title, Group: rj.Group, Status: rj.Status, Uptime: map[string]*float64{}}
		switch m.Status {
		case "critical":
			worst = "critical"
		case "degraded":
			if worst != "critical" {
				worst = "degraded"
			}
		case "ok":
			seenOK = true
		}
		for _, wnd := range sp.Windows {
			if d, ok := ranges[wnd]; ok {
				u, _ := s.app.Store().UptimeOf(rj.Name, now.Add(-d), now)
				m.Uptime[wnd] = s.shownRatio(u)
			}
		}
		m.Cells, _ = s.app.Store().Cells(rj.Name, now.Add(-90*24*time.Hour), now, 90)
		mons = append(mons, m)
	}
	if worst == "unknown" && seenOK {
		worst = "ok"
	}
	if mons == nil {
		mons = []mon{}
	}
	anns, _ := s.app.Store().Announcements(now.Add(-s.app.EffectiveConfig().Tunables.Duration("statuspage.resolved-shown")), 20)
	for i := range anns {
		anns[i].Author = "" // public
	}
	if anns == nil {
		anns = []store.Announcement{}
	}
	// Maintenance of the page's monitors, now and within a week.
	type maint struct {
		Title    string    `json:"title"`
		Start    time.Time `json:"start"`
		End      time.Time `json:"end,omitzero"`
		Open     bool      `json:"open"`
		Monitors []string  `json:"monitors"`
	}
	titles := map[string]string{}
	for _, rj := range s.published(sp) {
		titles[rj.Name] = rj.Title
	}
	maints := []maint{}
	for _, mv := range s.app.Engine().Maintenance() {
		var on []string
		for _, n := range mv.Monitors {
			if t, ok := titles[n]; ok {
				on = append(on, t)
			}
		}
		start, end := mv.Start, mv.End
		if !mv.Open {
			start, end = mv.Next, mv.NextEnd
		}
		if len(on) == 0 || start.IsZero() || (!mv.Open && start.After(now.Add(7*24*time.Hour))) {
			continue
		}
		title := mv.Title
		if title == "" {
			title = mv.Name
		}
		maints = append(maints, maint{Title: title, Start: start, End: end, Open: mv.Open, Monitors: on})
	}
	b, _ := json.Marshal(map[string]any{"title": sp.Title, "footer": sp.Footer, "theme": sp.Theme, "logo": sp.Logo,
		"windows": sp.Windows, "status": worst, "monitors": mons, "updated_at": now,
		"announcements": anns, "maintenance": maints, "subscribe": sp.Subscribe != "", "powered": true, "support": s.supportText()})
	return b
}

func (s *Server) badge(w http.ResponseWriter, r *http.Request) {
	name, kind := r.PathValue("monitor"), strings.TrimSuffix(r.PathValue("kind"), ".svg")
	var row *rowJSON
	for _, sp := range s.app.EffectiveConfig().StatusPages {
		for _, rj := range s.published(sp) {
			if rj.Name == name {
				rj := rj
				row = &rj
			}
		}
	}
	if row == nil {
		writeError(w, notFound("badge"))
		return
	}
	label, value, color := row.Title, row.Status, BadgeColor(row.Status)
	switch kind {
	case "status":
	case "uptime":
		label += " 30d"
		u, _ := s.app.Store().UptimeOf(name, s.now().Add(-30*24*time.Hour), s.now())
		value, color = "n/a", BadgeColor("unknown")
		if r := s.shownRatio(u); r != nil {
			value = strconv.FormatFloat(*r*100, 'f', 2, 64) + "%"
			color = BadgeColor("ok")
			if *r < 0.99 {
				color = BadgeColor("degraded")
			}
			if *r < 0.95 {
				color = BadgeColor("critical")
			}
		}
	case "latency":
		// No measurement yet: say so, like the uptime badge, instead of
		// printing a measured-looking "0 ms".
		value, color = "n/a", BadgeColor("unknown")
		if row.LatencyMS != nil {
			value, color = fmt.Sprintf("%.0f ms", *row.LatencyMS), BadgeColor("ok")
		}
	default:
		writeError(w, notFound("badge"))
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=60")
	_, _ = w.Write(RenderBadge(label, value, color))
}

// pushHandler is compatible with Uptime Kuma push URLs:
// /api/push/<token>?status=up|down&msg=...&ping=..., and takes the
// optional source=, seq=, ts=, id= and monitor= (see push_guard.go).
func (s *Server) pushHandler(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	now := s.now()
	// A network that keeps making up tokens is refused before the token is
	// looked up (or given a bucket of its own): each guess costs a database
	// read, and only guesses are counted against it.
	srcNet := clientNet(s.ip(r))
	if ok, wait := s.pushMiss.Peek(srcNet, now); !ok {
		writeError(w, rateLimited(wait))
		return
	}
	if ok, wait := s.push.Allow(tok, now); !ok {
		writeError(w, rateLimited(wait))
		return
	}
	notFound := func(reason, monitor string) {
		s.pushMiss.Allow(srcNet, now)
		s.pushRej.add(pushRejectKey{reason: reason, token: pushTag(tok), addr: s.ip(r), monitor: monitor})
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "msg": "monitor not found or not active"})
	}
	name, err := s.app.Store().MonitorByPushToken(tok)
	if errors.Is(err, store.ErrNotFound) || name == "" {
		notFound("unknown_token", "")
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if !s.app.IsPushReceiver(name) {
		if r.Header.Get(app.PushRelayHeader) == "" {
			switch status, body, err := s.app.RelayPush(r.Context(), name, tok, r.URL.RawQuery); {
			case err == nil && json.Valid(body):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write(body)
				return
			case !errors.Is(err, app.ErrNoPushReceiver):
				// The job must not take this for done: it can try again.
				s.log.Warn("push not handed on", "monitor", name, "err", err)
				writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": "the machine of the cluster that receives this push cannot be reached"})
				return
			}
		}
		// A token of a monitor this server does not take pushes for (no
		// longer a push monitor, or received by another node): the same
		// answer as an unknown token, not an internal error.
		notFound("not_receiving", name)
		return
	}
	q := r.URL.Query()
	if want := q.Get("monitor"); want != "" && want != name {
		s.pushRej.add(pushRejectKey{reason: "wrong_monitor", token: pushTag(tok), addr: s.ip(r), monitor: name})
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "msg": "this push URL is not for that monitor"})
		return
	}
	ev, err := parsePushEvent(q.Get)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": err.Error()})
		return
	}
	up := q.Get("status") != "down"
	ping, err := parsePushPing(q.Get("ping"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": err.Error()})
		return
	}
	msg := pushMsg(q.Get("msg"))
	res := probe.Result{Vote: probe.VoteOK, Reason: probe.ReasonOK, Detail: msg, Latency: time.Duration(ping * float64(time.Millisecond))}
	if !up {
		res = probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonAssertFailed, Detail: msg}
	}
	if !ev.ts.IsZero() {
		var maxAge time.Duration
		if m := s.app.EffectiveConfig().FindMonitor(name); m != nil {
			maxAge = m.MaxAge
		}
		age := now.Sub(ev.ts)
		switch {
		case -age > pushFutureSkew:
			res = probe.Result{Vote: probe.VoteAbstain, Reason: probe.ReasonNoData,
				Detail: pushDetail(fmt.Sprintf("the event time is %s ahead of this clock (more than %s): not judged", (-age).Round(time.Second), pushFutureSkew), msg)}
		case maxAge > 0 && age > maxAge:
			res = probe.Result{Vote: probe.VoteFail, Reason: probe.ReasonTimeout,
				Detail: pushDetail(fmt.Sprintf("the event is %s old (max-age=%s)", age.Round(time.Second), maxAge), msg)}
		}
	}
	if s.pushResolved != nil {
		s.pushResolved()
	}
	seen := s.pushSeen.of(s.app.Store(), name)
	defer seen.mu.Unlock()
	// The token was looked up before this record was taken. If the URL
	// was rotated meanwhile, this record is the new URL's (rotation waits
	// for a record in use, then the next request starts a fresh one), so
	// the token is checked again while the record is held: a push of the
	// old URL is refused like an unknown token, and writes neither its
	// result nor its seq= and id= into the new URL's record.
	switch cur, err := s.app.Store().MonitorByPushToken(tok); {
	case errors.Is(err, store.ErrNotFound), err == nil && cur != name:
		notFound("unknown_token", "")
		return
	case err != nil:
		writeError(w, err)
		return
	}
	ignored, full := seen.check(ev)
	if full {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": fmt.Sprintf("this push URL already has %d sources with seq=", pushMaxSources)})
		return
	}
	if ignored != "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": ignored})
		return
	}
	if !s.app.Engine().PushResult(name, res, s.ip(r)) {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "msg": "monitor not found or not active"})
		return
	}
	if err := seen.save(s.app.Store(), name, seen.take(ev)); err != nil {
		s.log.Error("push: keep seq and id (tried again with the next event)", "monitor", name, "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// pushMsg is the sender's message as kept: at most 200 bytes, cut at a
// character boundary, and valid UTF-8.
func pushMsg(msg string) string {
	msg = strings.ToValidUTF8(msg, "\uFFFD")
	if len(msg) > 200 {
		i := 200
		for i > 0 && !utf8.RuneStart(msg[i]) {
			i--
		}
		msg = msg[:i]
	}
	return msg
}

// maxPushPing is the largest round trip a sender may report, in
// milliseconds: an hour, far past any check's timeout.
const maxPushPing = 3600_000

// parsePushPing reads ping=, the sender's round trip in milliseconds; none
// is 0. A value that is not a finite number from 0 to an hour is refused:
// it would become a latency no check can have.
func parsePushPing(v string) (float64, error) {
	if v == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || f < 0 || f > maxPushPing {
		return 0, fmt.Errorf("ping= is a round trip in milliseconds, from 0 to %d, not %q", maxPushPing, v)
	}
	return f, nil
}

// pushDetail puts the receiver's note before the sender's message.
func pushDetail(note, msg string) string {
	if msg == "" {
		return note
	}
	return note + ": " + msg
}
