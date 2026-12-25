package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/githubflyideas/unagikuma/internal/hostclock"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/ratelimit"
	"github.com/githubflyideas/unagikuma/internal/schedule"
	"github.com/githubflyideas/unagikuma/internal/tunables"
	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

// MonitorSpec is the engine's view of one monitor, built from the
// configuration by the wiring layer.
type MonitorSpec struct {
	Name  string
	Title string
	// Description is the monitor's own, free text, for messages that carry it.
	Description string
	Group       string
	Tags        []string
	Probe       probe.Spec
	// Handler is an event handler script run on state changes.
	Handler string
	Depth   string // L0..L3 as advertised
	Policy  string // notification policy ("" = default)

	Interval        time.Duration
	Retry           time.Duration // interval while SOFT failing
	Attempts        int
	RecoverAttempts int
	// DegradedAttempts: consecutive slow rounds before DEGRADED (0 = Attempts).
	DegradedAttempts int
	// SlowAfter marks a round slow when its latency exceeds it (0 = off).
	SlowAfter time.Duration

	// Scope is lan or wan; "" or "auto" derives it from the probed address.
	Scope  netscope.Scope
	Paused bool

	// Push monitors are not probed: they expect a call to Push within
	// PushPeriod + PushGrace.
	Push bool
	// Composite: judged from the states of Members, not probed (see
	// composite.go). Need is how many of them must be up.
	Composite  bool
	Members    []string
	Need       int
	PushPeriod time.Duration
	PushGrace  time.Duration

	// Nodes are the participants of a cluster monitor (this node included
	// when it probes); empty means this node judges alone.
	Nodes []string
	// TimeSensitive checks (time servers, certificate expiry) abstain on
	// nodes whose clock is off.
	TimeSensitive bool
	// Parents are the monitors this one depends on: while one of them is
	// down, this monitor's failure is not notified (UNREACHABLE).
	Parents []string

	// Host groups monitors checking one device (device= or the probed
	// host); a Ping monitor decides the host state. Area is the
	// configuration section. They only shape reports.
	Host    string
	Address string
	// Device is device=, "" when the monitor names none.
	Device string
	Area   string
	Ping   bool

	// DefHash changes when the check itself changes: the monitor starts
	// over as PENDING and its incident is closed.
	DefHash string
	// SecretError is set when a referenced secret cannot be resolved: the
	// monitor abstains (secret_unavailable) instead of probing.
	SecretError string
	// LeftOut says why this server cannot read the check at all, such as an
	// option of a newer release: the monitor abstains for LeftOutReason
	// instead of running a check that means something else.
	LeftOut, LeftOutReason string
}

// ChannelSpec is a notification channel with secrets resolved.
type ChannelSpec struct {
	notify.Channel
	// Retries replaces notify.channel-retries when RetriesSet (0 = none).
	Retries    int
	RetriesSet bool
	// Rate replaces notify.channel-rate (messages a second; 0 = not set).
	Rate float64
	// Period limits the channel to a weekly period (nil = always);
	// Outside inverts it.
	Period  *schedule.Period
	Outside bool
	// Members makes a contact group: every member is notified at once.
	Members []string
	// Reachability of the channel's endpoint, for pausing it during a local
	// network outage instead of failing it.
	Scope  netscope.Scope
	Family Family
	OnLink bool
	ByName bool
	// NoRecipients explains why nobody is left to send to (all of them
	// left or keep bouncing): each attempt fails at once with it, so the
	// policy moves on to its next channel.
	NoRecipients string
	// NoReport: the channel does not take the daily status report
	// (report=no). ReportOpts, when set, are its options for the report:
	// the recipients who switched it off are left out.
	NoReport   bool
	ReportOpts map[string]string
	// Recipients name the people the channel reaches, for the per-person
	// alert limit: a person in the contact directory, or an address the
	// directory does not know. Empty: the channel reaches one inbox (a
	// chat room, a webhook) and counts as one recipient itself.
	Recipients []string
}

// PolicySpec is a resolved POLICY record.
type PolicySpec struct {
	Name   string
	Chain  []string
	Mode   string // fallback | all
	Notify NotifyPolicy
	// Network receives the summaries of network-class failures (all at
	// once); empty: they go to Chain with the rest.
	Network []string
	// Escalate notifies more channels while an incident stays open and
	// unacknowledged.
	Escalate []EscalationStep
	// Mute: nothing is sent (mute=yes on a monitor).
	Mute bool
	// OnFail are chains each sent the notice on their own when it could not
	// be delivered through the policy's chain: usually the system
	// channels and the administrators.
	OnFail [][]string
}

// EscalationStep sends to Channels once an incident is After old.
type EscalationStep struct {
	After    time.Duration
	Channels []string
}

// Config is everything the engine runs with; Apply swaps it atomically.
type Config struct {
	SourceNode       string
	ObservationSites map[string][]string
	SiteTitles       map[string]string // node name -> display title, for alert site lines
	Serial           uint32
	Instance         string
	Lang             string // message language: zh | en
	BaseURL          string // for links in messages ("" = none)
	Location         *time.Location
	Monitors         []MonitorSpec
	Policies         map[string]PolicySpec
	Channels         map[string]ChannelSpec
	Tunables         tunables.Set
	// LocalDetect enables local network anomaly detection on this node.
	LocalDetect bool
	// Anchors are explicit lan/wan anchors of this node.
	Anchors []AnchorSpec
	// Self is this node's name in a cluster ("" = single node).
	Self string
	// Nodes are the agents of the cluster.
	Nodes []NodeSpec
	// Maints are the maintenance windows.
	Maints []MaintSpec
}

// AnchorSpec is an explicit anchor address.
type AnchorSpec struct {
	Kind AnchorKind // lan | wan
	Addr string     // IP literal
}

// Deps are the engine's collaborators. Probe and Send perform network I/O
// and are called from worker goroutines; Sink is called from the engine
// loop only.
type Deps struct {
	Clock     func() time.Time
	Probe     func(ctx context.Context, s probe.Spec) probe.Result
	Send      func(ctx context.Context, ch notify.Channel, m *notify.Message) notify.Attempt
	Sink      Sink
	HostClock func() (hostclock.Reading, bool)
	Gateways  func() ([]netscope.Gateway, error)
	// InContainer reports whether the default gateway is a container bridge.
	InContainer bool
	// Remote sends probe requests to agents (nil without a cluster).
	Remote Remote
	// FirstFailure, when set, is told the moment a monitor that other sites
	// check too fails for the first time (before it is confirmed), with the
	// sites that check it, so they can be asked to check it at once. It is
	// called from the engine loop and must not block.
	FirstFailure func(monitor, defHash string, sites []string)
	// Verify asks a channel whether it can still sign in, without sending a
	// message (nil: channels are not checked). checked is false for a kind
	// that cannot be asked.
	Verify func(ctx context.Context, ch notify.Channel) (checked bool, err error)
	// Broken reports that the configuration could not be loaded and
	// nothing is monitored (nil: never).
	Broken func() bool
	Log    *slog.Logger
}

// Engine runs rounds, judges them and drives incidents and notifications.
// All state is owned by the loop goroutine; other goroutines interact
// through do().
type Engine struct {
	deps Deps
	log  *slog.Logger
	self string // this node's name

	cfg      Config
	monitors map[string]*MonitorSpec
	states   map[string]*monRuntime

	sched    *Scheduler
	localnet *LocalNet
	watchdog *Watchdog

	incidents map[int64]*Incident  // open or reopenable incidents
	byMonitor map[string]*Incident // current real incident per monitor (normal kind)
	lowByMon  map[string]*Incident // DEGRADED low-priority incident per monitor
	system    map[string]*Incident // system incidents by key
	regional  map[string]*Incident // regional (lasting partial) incident per monitor
	children  map[string][]string  // dependents of each monitor
	maintOf   map[string]string    // monitor → open maintenance window
	maintOpen map[string]time.Time // open windows → their end
	intents   map[string]*Intent   // undelivered intents
	// tempIncident numbers incidents the store could not save yet (< 0).
	tempIncident int64
	unsavedIncs  map[*Incident]time.Time // not written yet, since when
	unsavedNext  time.Time
	chanRate     map[string]*ratelimit.Bucket
	// chanWindow counts each channel's sends of the last minute against
	// its service's limit; chanHold keeps a channel quiet until the time a
	// rate-limiting service asked for.
	chanWindow map[string]*ratelimit.Window
	chanHold   map[string]time.Time
	sentAt     map[string][]time.Time  // per channel: sends in the backstop window
	unsent     []unsentNote            // system notices that could not be sent (told after a local outage)
	folded     map[string]*backstopBuf // per policy: alerts the backstop held back

	// inFlight counts running checks; only the loop goroutine starts one
	// (and adds), so a check starts only while inFlight is below
	// maxInFlight (probe.max-concurrency, loop goroutine only). A lowered
	// limit lets the running checks end and starts no new one until
	// fewer than the new limit run.
	inFlight    atomic.Int32
	maxInFlight int
	stats       selfStats
	pps         *ratelimit.Bucket
	// nextStart is when the next ping-like round to an address may start
	// (probe.same-target-gap); loop goroutine only.
	nextStart map[string]time.Time
	// share holds recent probe executions for share=yes monitors;
	// shareWindow is probe.share-window, readable from any goroutine.
	share       sharing
	shareWindow atomic.Int64
	results     chan roundResult

	nodes    map[string]*nodeRuntime // agents by name
	agentRT  map[string]*monRuntime  // agent mode: per-monitor network caches
	attempts chan attemptResult
	// runCtx ends with Run; background work (event handlers) uses it.
	runCtx context.Context
	// handling marks monitors whose event handler is running.
	handling map[string]bool
	cmds     chan func()

	gate gateCache
	// outage is the local outage that just ended, until the monitors it
	// hid have been re-checked and its summary is sent.
	outage *outageEnd
	// outageDNS: the running local outage is only the resolver's.
	outageDNS bool
	// outageSeen are the monitors a running local outage has held.
	outageSeen map[string]bool

	// hosts knows which monitors check one machine; told is what the last
	// message about each group of incidents said (see alertgroup.go),
	// lastFresh when each policy was last told of a new failure, and
	// holding whether a notice waits to be merged.
	hosts     hostIndex
	told      map[string]*toldGroup
	lastFresh map[groupFor]time.Time
	holding   bool
	// releaseAgain is when the loop goes through the held notices again.
	releaseAgain time.Time

	nextReminder time.Time
	// Channel checks: when the next round is due, whether one is running, the last result of each.
	nextChannelCheck time.Time
	chanChecking     bool
	chanChecks       map[string]*channelCheck
	nextReport       time.Time
	booted           time.Time
	started          atomic.Bool
	startMu          sync.Mutex // held while started is set, and by doOrInline before it is
	applied          bool
	anchors          map[string]AnchorSpec
	exit             exitState // last ping of localnet.exit-target
	ifCache          []netscope.Iface
	ifCacheAt        time.Time
	lastInterruption Interruption
	stopped          chan struct{}
	// values: what each monitor's value rules keep between rounds.
	values map[string]*valueState
	// preload: values kept before a restart, until the monitor's tracker
	// takes them.
	preload map[string]map[string][]valuerule.Sample
}

// monRuntime is the live state of one monitor.
type monRuntime struct {
	State       MonState
	DefHash     string
	LastReason  string
	LastDetail  string
	Running     bool // a round is in flight
	Due         time.Time
	LastCheck   time.Time
	LastChange  time.Time
	LastResult  probe.Result
	LastVerdict Verdict
	CompKey     string // the last composite verdict written (see composite.go)
	// PartialKey/PartialSince: the failing nodes of a running partial
	// failure and since when (for the regional escalation).
	PartialKey   string
	PartialSince time.Time
	Scope        netscope.Scope // effective (auto resolved)
	Family       Family
	Domain       string
	OnLink       bool
	ByName       bool
	LastPush     time.Time
	// Since is when this definition started being watched (created,
	// redefined or resumed): a PUSH monitor gets a full period from then.
	Since      time.Time
	PushScope  netscope.Scope
	CheckNowAt time.Time
	// Dependencies: a held HARD failure and whether a parent explains it.
	Dep         *depHold
	Unreachable bool
	// FailSince is when the current failure was first seen (its first
	// failing check, before it was confirmed); zero while not failing.
	FailSince time.Time
	// asking is when this monitor was asked because another service of its
	// machine changed, until it answers; askedAt when it last was, and
	// askedFailed whether the other one had failed or come back.
	asking, askedAt time.Time
	askedFailed     bool
}

// NodeName is the name this node votes under in single-node mode.
const NodeName = "local"

// New creates an engine. Call Restore (optional) and Apply before Run.
func New(d Deps) *Engine {
	if d.Clock == nil {
		d.Clock = time.Now
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.HostClock == nil {
		d.HostClock = hostclock.Read
	}
	if d.Gateways == nil {
		d.Gateways = netscope.DefaultGateways
	}
	now := d.Clock()
	ts := tunables.Set{}
	e := &Engine{
		deps:       d,
		log:        d.Log,
		self:       NodeName,
		monitors:   map[string]*MonitorSpec{},
		states:     map[string]*monRuntime{},
		sched:      NewScheduler(),
		localnet:   NewLocalNet(LocalNetConfigFrom(ts), now),
		watchdog:   NewWatchdog(SuspendConfigFrom(ts)),
		incidents:  map[int64]*Incident{},
		byMonitor:  map[string]*Incident{},
		lowByMon:   map[string]*Incident{},
		system:     map[string]*Incident{},
		regional:   map[string]*Incident{},
		nodes:      map[string]*nodeRuntime{},
		agentRT:    map[string]*monRuntime{},
		intents:    map[string]*Intent{},
		chanRate:   map[string]*ratelimit.Bucket{},
		chanWindow: map[string]*ratelimit.Window{},
		chanHold:   map[string]time.Time{},
		sentAt:     map[string][]time.Time{},
		folded:     map[string]*backstopBuf{},
		hosts:      newHostIndex(),
		told:       map[string]*toldGroup{},
		lastFresh:  map[groupFor]time.Time{},
		results:    make(chan roundResult, 256),
		attempts:   make(chan attemptResult, 64),
		handling:   map[string]bool{},
		cmds:       make(chan func(), 64),
		booted:     now,
		stopped:    make(chan struct{}),
	}
	e.applyTunables(ts)
	return e
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (e *Engine) now() time.Time { return e.deps.Clock() }

func (e *Engine) applyTunables(ts tunables.Set) {
	lc := LocalNetConfigFrom(ts)
	lc.Enabled = lc.Enabled && e.cfg.LocalDetect
	e.localnet.SetConfig(lc)
	e.watchdog.SetConfig(SuspendConfigFrom(ts))
	probe.SetExecLimit(ts.Int("probe.exec-concurrency"))
	probe.SetLoginRetry(ts.Duration("probe.login-retry"))
	n := ts.Int("probe.max-concurrency")
	e.maxInFlight = max(1, n)
	e.shareWindow.Store(int64(ts.Duration("probe.share-window")))
	pps := float64(ts.Int("probe.max-pps"))
	if e.pps == nil {
		e.pps = ratelimit.New(pps, int(pps))
	} else {
		e.pps.SetRate(pps, int(pps))
	}
	for name, b := range e.chanRate {
		r := e.channelRate(name)
		b.SetRate(r, max(1, int(r*60)))
	}
	for name, w := range e.chanWindow {
		// The limits or the channel's kind may have changed; what was
		// sent in the last minute still counts.
		w.Max = e.serviceLimit(e.cfg.Channels[name].Kind)
	}
}

// do runs f on the loop goroutine and waits for it.
func (e *Engine) do(f func()) bool {
	done := make(chan struct{})
	select {
	case e.cmds <- func() { f(); close(done) }:
	case <-e.stopped:
		return false
	}
	select {
	case <-done:
		return true
	case <-e.stopped:
		return false
	}
}

// doOrInline runs f through the loop once Run has started, and here
// before that; Run cannot start while f runs here, so f never runs at
// the same time as the loop.
func (e *Engine) doOrInline(f func()) {
	e.startMu.Lock()
	if !e.started.Load() {
		defer e.startMu.Unlock()
		f()
		return
	}
	e.startMu.Unlock()
	e.do(f)
}

// Running reports whether the engine loop has started. Before it has,
// calls that go through the loop would wait for it.
func (e *Engine) Running() bool { return e.started.Load() }

// Run is the engine loop; it returns when ctx is done.
func (e *Engine) Run(ctx context.Context) {
	e.startMu.Lock()
	e.started.Store(true)
	e.startMu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	e.runCtx = ctx
	var wg sync.WaitGroup
	defer func() {
		cancel()
		// Release goroutines blocked in do() before waiting for them: a
		// worker that reports through do() during shutdown must not keep
		// Run from returning.
		close(e.stopped)
		wg.Wait()
	}()

	tick := e.cfg.Tunables.Duration("suspend.tick")
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	anchorEvery := e.cfg.Tunables.Duration("localnet.anchor-interval")
	anchors := time.NewTicker(anchorEvery)
	defer anchors.Stop()
	wg.Add(1)
	go func() { defer wg.Done(); e.checkAnchors(ctx) }()

	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		e.dispatchDue(ctx, &wg)
		e.dispatchIntents(ctx, &wg)
		wait := time.Hour
		if next, ok := e.sched.Next(); ok {
			wait = max(0, next.Sub(e.now()))
		}
		if e.holding {
			wait = min(wait, 100*time.Millisecond)
		}
		timer.Reset(wait)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-ticker.C:
			e.onTick()
			if d := e.cfg.Tunables.Duration("suspend.tick"); d != tick {
				tick = d
				ticker.Reset(d)
			}
		case <-anchors.C:
			wg.Add(1)
			go func() { defer wg.Done(); e.checkAnchors(ctx) }()
			if d := e.cfg.Tunables.Duration("localnet.anchor-interval"); d != anchorEvery {
				anchorEvery = d
				anchors.Reset(d)
			}
		case r := <-e.results:
			e.onResult(r)
			e.moreResults()
		case a := <-e.attempts:
			e.onAttempt(a)
		case f := <-e.cmds:
			f()
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}
}

// moreResults judges the results that are waiting as well, before the loop
// looks through all that is due again. When thousands of checks fail in the
// same moment, a look after each of them would take most of the time there
// is, and the checks would fall behind. It does so for a twentieth of a
// second at most: each may have to be written, and the console waits.
func (e *Engine) moreResults() {
	for end := time.Now().Add(50 * time.Millisecond); time.Now().Before(end); {
		select {
		case r := <-e.results:
			e.onResult(r)
		default:
			return
		}
	}
}

// onTick runs the periodic work: clock watchdog, local network evaluation,
// incident timers, overload, push deadlines, daily reminder.
func (e *Engine) onTick() {
	e.finishOutage(e.now())
	now := e.now()
	hc, ok := e.deps.HostClock()
	if in, jump := e.watchdog.Tick(ClockSample{At: now, Host: hc, HostOK: ok}); in != nil {
		e.onInterruption(*in, now)
	} else if jump != nil {
		e.event(Event{Type: EventSystem, Severity: "info", Message: "wall clock changed", Data: map[string]any{"msg": "clock_changed", "delta_s": int(jump.Delta.Seconds())}})
	}
	for _, ev := range e.localnet.Evaluate(now) {
		e.onLocalNet(ev, now)
	}
	if since, ok := e.localnet.Release(now); ok {
		e.releaseHold(since, now)
	}
	if ev := e.watchdog.EvaluateOverload(now); ev != nil {
		e.onOverload(*ev, now)
	}
	e.checkPushDeadlines(now)
	e.evalComposites(now)
	e.expireDeps(now)
	e.checkMaint(now)
	e.checkNodes(now)
	e.advanceIncidents(now)
	e.saveUnsaved(now)
	e.escalate(now)
	e.dailyReminder(now)
	e.dailyReport(now)
	e.checkChannels(now)
}

// sortedMonitorNames returns monitor names in a stable order.
func (e *Engine) sortedMonitorNames() []string {
	names := make([]string, 0, len(e.monitors))
	for n := range e.monitors {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
