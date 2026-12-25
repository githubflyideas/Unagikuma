package engine

import (
	"sync"
	"time"

	"github.com/githubflyideas/unagikuma/internal/observation"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

type observationSink interface {
	RecordSiteObservation(observation.Row) error
	SiteObservationSnapshot(string, string, []string, time.Time) (*observation.Snapshot, error)
}

func (e *Engine) recordSiteObservation(m *MonitorSpec, rt *monRuntime, nv NodeVote, res probe.Result, at time.Time) {
	s, ok := e.deps.Sink.(observationSink)
	if !ok || e.cfg.SourceNode == "" {
		return
	}
	status := "unknown"
	v := LocalVerdict(nv)
	switch v.Kind {
	case VerdictOK:
		status = "up"
	case VerdictCritical:
		status = "down"
	}
	interval := e.intervalFor(m, rt)
	if m.Push {
		interval = m.PushPeriod + m.PushGrace
	}
	if interval <= 0 {
		interval = time.Minute
	}
	err := s.RecordSiteObservation(observation.Row{MonitorID: m.Name, NodeID: e.cfg.SourceNode, Status: status, CheckedAt: at, LatencyMS: ms(res.Latency), Error: nv.Reason, IntervalMS: interval.Milliseconds(), DefHash: m.DefHash})
	if err != nil {
		e.log.Error("persist local observation", "monitor", m.Name, "err", err)
	}
}

// observationReadWait is the longest one alert waits for the sites'
// observations of its monitor. The read is made where the alert is sent,
// not in the engine loop, so the wait holds back that one alert only —
// never the checks or other alerts — and a normal read takes far less.
const observationReadWait = 3 * time.Second

// obsFetch is the sites' observations an alert should carry, read once
// where the alert is sent (and shared by every channel it goes to).
type obsFetch struct {
	read    func() (*observation.Snapshot, error)
	since   time.Time
	back    bool   // since is when it recovered, not when it failed
	self    string // this site's name in the rows
	marked  bool   // read marks the rows itself: several monitors, each with its own moment
	gateway string
	uplink  string
	wait    time.Duration
	log     func(msg string, args ...any)
	once    sync.Once
	snap    *observation.Snapshot

	// start reads ahead, off the engine loop, so that a digest built in
	// the loop can include the observations without waiting for them.
	startOnce sync.Once
	done      chan struct{}
	mu        sync.Mutex
	finished  bool
	result    *observation.Snapshot
}

// begin starts the one read in the background, once.
func (f *obsFetch) begin() {
	f.startOnce.Do(func() {
		f.mu.Lock()
		if f.done == nil {
			f.done = make(chan struct{})
		}
		f.mu.Unlock()
		go func() {
			snap := f.readOnce()
			f.mu.Lock()
			f.result, f.finished = snap, true
			f.mu.Unlock()
			close(f.done)
		}()
	})
}

// readOnce reads the snapshot once.
func (f *obsFetch) readOnce() *observation.Snapshot {
	snap, err := f.read()
	if err != nil {
		f.log("observation snapshot unavailable", "err", err)
		return nil
	}
	if snap != nil {
		snap.Since, snap.Recovery, snap.Gateway, snap.Uplink = f.since, f.back, f.gateway, f.uplink
		if !f.marked {
			snap.Mark(f.self)
		}
	}
	return snap
}

// get reads the observations, waiting at most f.wait; nil when they are
// not there in time (the alert then goes without them).
func (f *obsFetch) get() *observation.Snapshot {
	f.once.Do(func() {
		f.begin()
		f.mu.Lock()
		done := f.done
		f.mu.Unlock()
		select {
		case <-done:
			f.snap = f.ready()
		case <-time.After(f.wait):
			f.log("observation snapshot too slow: alert sent without it")
		}
	})
	return f.snap
}

// prefetch starts the read ahead, once, without waiting.
func (f *obsFetch) prefetch() {
	if f != nil {
		f.begin()
	}
}

// ready returns the observations if the read ahead has finished, without
// waiting; nil otherwise (the digest line then goes without them).
func (f *obsFetch) ready() *observation.Snapshot {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.finished {
		return nil
	}
	return f.result
}

// observe prepares the sites' observations for a notice about one monitor.
func (e *Engine) observe(in *Intent, monitor string) {
	in.obs = e.observationFetch(monitor)
	if in.obs != nil && classOfNotice(in.Kind) == classBack {
		in.obs.back = true
		if inc := e.incidents[in.IncidentID]; inc != nil && !inc.State.Open() {
			in.obs.since = inc.State.ResolvedAt
		}
	}
	in.obs.prefetch()
}

// changed is when a monitor last failed or came back, which is what the
// sites' observations are held against: one from before it says nothing of
// what holds now. A problem that opened again counts from then on.
func (e *Engine) changed(name string) time.Time {
	if rt := e.states[name]; rt != nil && !rt.FailSince.IsZero() {
		return rt.FailSince
	}
	inc := e.byMonitor[name]
	if inc == nil {
		inc = e.lowByMon[name]
	}
	switch {
	case inc == nil:
		return time.Time{}
	case inc.State.Open():
		return inc.State.HardAt
	}
	return inc.State.ResolvedAt
}

// observationFetch prepares, in the engine loop, what an alert about a
// monitor needs to read its sites' observations later (nil outside a
// cluster). Nothing is read here.
func (e *Engine) observationFetch(name string) *obsFetch {
	m := e.monitors[name]
	if m == nil {
		return nil
	}
	s, ok := e.deps.Sink.(observationSink)
	if !ok {
		return nil
	}
	sites, def, now := e.cfg.ObservationSites[name], m.DefHash, e.now()
	if len(sites) < 2 {
		// A connected member runs with no peer list of its own, and a
		// monitor pinned to one site still alerts in a cluster: name
		// every site there is, so the alert says who sees what.
		seen := map[string]bool{}
		var all []string
		for _, n := range append([]string{e.cfg.SourceNode, e.cfg.Self}, nodeNames(e.cfg.Nodes)...) {
			if n != "" && !seen[n] {
				seen[n] = true
				all = append(all, n)
			}
		}
		if len(all) > len(sites) {
			sites = all
		}
	}
	if len(sites) < 2 {
		return nil // a single machine has no other site to report
	}
	titles := map[string]string{}
	for _, n := range e.cfg.Nodes {
		titles[n.Name] = n.Title
	}
	for name, title := range e.cfg.SiteTitles {
		if titles[name] == "" {
			titles[name] = title
		}
	}
	f := &obsFetch{
		read: func() (*observation.Snapshot, error) {
			snap, err := s.SiteObservationSnapshot(name, def, sites, now)
			if snap != nil {
				for i := range snap.Rows {
					if snap.Rows[i].Title == "" {
						snap.Rows[i].Title = titles[snap.Rows[i].NodeID]
					}
				}
			}
			return snap, err
		},
		self: e.cfg.SourceNode,
		wait: observationReadWait,
		done: make(chan struct{}),
		log:  func(msg string, args ...any) { e.log.Warn(msg, append([]any{"monitor", name}, args...)...) },
	}
	f.since = e.changed(name)
	h := e.localnet.Health(now)
	f.gateway, f.uplink = h.GatewayState, h.Uplink
	if f.gateway == "" {
		f.gateway = "unknown"
	}
	return f
}

func nodeNames(nodes []NodeSpec) []string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.Name)
	}
	return out
}
