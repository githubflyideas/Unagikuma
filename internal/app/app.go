// Package app wires unagikuma together: configuration file, store, engine,
// notification sender, heartbeat and housekeeping. The HTTP server talks
// to it; cmd/unagikuma creates and runs it.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/directory"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/license"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/store"
	"github.com/githubflyideas/unagikuma/internal/tunables"
	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

// Options configure the application.
type Options struct {
	// HandoverWait is how long a master keeps serving its state after
	// handing over before it steps down (default 20s; tests).
	HandoverWait time.Duration
	// LicenseRing replaces the release's licence keys (tests).
	LicenseRing  *license.Keyring
	DataDir      string
	ConfigPath   string // default <DataDir>/monitors.conf
	Instance     string
	BaseURL      string
	AllowEnv     []string
	HeartbeatURL string // from the command line; the settings page can set one too
	// AuditRetention is how long the audit log is kept at least
	// (--audit-retention; 0: store.DefaultAuditRetention). The configuration
	// can only make it longer.
	AuditRetention time.Duration
	// Listen is the address the server listens on; peers check it.
	Listen string
	// PortFixed: the port was given (--listen or UNAGIKUMA_LISTEN), so the
	// web UI cannot change it.
	PortFixed bool
	// PortHome is the port this installation belongs on when another program
	// held it at the start and Listen is another one for now (0: Listen is
	// its own).
	PortHome int
	// CanRestart: the program comes back by itself after a restart.
	CanRestart bool
	Location   *time.Location
	Log        *slog.Logger
	Version    string
	// GatewayMonitors adds a ping monitor for the LAN gateway and the
	// internet gateway (the program sets it; tests leave it off).
	GatewayMonitors bool
	// Now and Probe are for tests.
	Now   func() time.Time
	Probe func(context.Context, probe.Spec) probe.Result
}

// App is a running unagikuma instance.
type App struct {
	reachMu   sync.Mutex     // makes the reach key once
	bgMu      sync.Mutex     // guards bgClosed and bg.Add against stopBackground
	bgClosed  bool           // the app is ending: no delayed work starts
	bgStop    chan struct{}  // closed when it ends
	bg        sync.WaitGroup // delayed work (a handover's step-down)
	rechecks  *peerRechecker // asks other sites to check a failing monitor at once
	opts      Options
	log       *slog.Logger
	store     *store.Store
	secrets   *store.Secrets
	license   *license.Checker
	engine    *engine.Engine
	sender    *notify.Sender
	cfg       *configManager
	heartbeat *engine.Heartbeat
	started   time.Time

	pki    *cluster.PKI
	master *cluster.Master
	am     agentMode // membership of a cluster this server joined
	// replica is the copy of the master this server checks with while
	// the master is out of reach.
	replica replicaState
	// gateways is the last notification outcome per channel.
	gateways map[string]engine.GatewayState
	// applied is the configuration the engine runs, readable without the
	// configuration lock (agent sessions consult it while a new one is
	// being applied).
	applied atomic.Pointer[config.Config]
	// dir is the contact directory the channels are checked against.
	dir       atomic.Pointer[directory.Directory]
	dirReload atomic.Bool
	// left out are the recipients each channel does not send to.
	leftOut atomic.Pointer[map[string][]directory.Issue]
	toldMu  sync.Mutex
	told    map[string]time.Time // channel → when the admins were last told
	// applyMu orders configuration applies with directory re-applies.
	applyMu sync.Mutex
	// sitePauseMu guards read-modify-write of site-pauses.json.
	sitePauseMu sync.Mutex
	// rejoinSeen rejects replayed CA-signed rejoin-offer requests.
	rejoinOnce sync.Once
	rejoinSeen rejoinSeen
	// promoting is the term a manual promote is waiting to take (0: none).
	promoting atomic.Uint64

	pubMu   sync.RWMutex
	publish func(typ string, v any)

	restart      chan struct{}
	restartOnce  sync.Once
	listen       atomic.Pointer[string] // the address in use, once it is another than at the start
	portHome     atomic.Int32           // see Options.PortHome
	stateCopies  latest                 // copies of the master's state (standbys)
	stateRetries atomic.Int32           // failed state copies in a row
}

// New opens the store, loads the configuration and prepares the engine.
func New(o Options) (*App, error) {
	o, err := withDefaults(o)
	if err != nil {
		return nil, err
	}
	a := &App{opts: o, log: o.Log, started: o.Now(), publish: func(string, any) {}, restart: make(chan struct{}), bgStop: make(chan struct{})}
	a.portHome.Store(int32(o.PortHome))
	var notYet *takeoverError
	if promoted, err := applyPromote(o.DataDir, o.ConfigPath, checkOptions(o)); errors.As(err, &notYet) {
		o.Log.Error("this server could not take over as master and goes on as a member", "err", err)
		defer func() {
			if a.engine != nil {
				a.engine.TakeoverFailed(err.Error())
			}
		}()
	} else if err != nil {
		return nil, fmt.Errorf("taking over as master: %w", err)
	} else if promoted {
		o.Log.Warn("this server took over as master with the state of the previous one")
	}
	for _, step := range []func() error{a.openStore, a.newMaster, a.loadState, a.reconcileImportJournalStep, a.restoreEngine} {
		if err := step(); err != nil {
			if a.store != nil {
				a.store.Close()
			}
			return nil, err
		}
	}
	a.recordVersion()
	// Every login is a person in the list; earlier versions kept them apart.
	if n, err := a.store.LinkUsers(); err != nil {
		o.Log.Warn("could not add logins to the list of people", "err", err)
	} else if n > 0 {
		o.Log.Info("logins added to the list of people", "n", n)
	}
	a.heartbeat = &engine.Heartbeat{
		Client:    &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}},
		URL:       a.heartbeatURL,
		Interval:  func() time.Duration { return a.cfg.current().Config.Tunables.Duration("heartbeat.interval") },
		Timeout:   func() time.Duration { return a.cfg.current().Config.Tunables.Duration("heartbeat.timeout") },
		Now:       o.Now,
		UserAgent: "unagikuma/" + a.instance(),
	}
	a.heartbeat.Prepare = a.prepareHeartbeat
	return a, nil
}

// withDefaults fills in the options left out.
func withDefaults(o Options) (Options, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Location == nil {
		o.Location = time.Local
	}
	if o.ConfigPath == "" {
		o.ConfigPath = filepath.Join(o.DataDir, config.FileName)
	}
	if o.Probe == nil {
		o.Probe = probe.Run
	}
	return o, nil
}

// openStore opens the databases, the secret key, the themes, the licence
// and the cluster identity.
func (a *App) openStore() error {
	o := a.opts
	st, err := store.Open(o.DataDir, store.Options{Log: o.Log, Now: o.Now})
	if err != nil {
		return err
	}
	a.store = st
	st.SetAuditRetention(o.AuditRetention)
	a.afterPromote()
	kek, err := store.LoadOrCreateKey(o.DataDir)
	if err != nil {
		return err
	}
	a.secrets = st.Secrets(kek)
	ring := license.Release()
	if o.LicenseRing != nil {
		ring = *o.LicenseRing
	}
	if a.license, err = license.OpenWith(o.DataDir, ring); err != nil {
		return err
	}
	st.UserLimit = func() int { return UserLimit(a.license.State()) }
	st.UserLimitLicensed = func() bool { return a.license.State().Registered }
	a.sender = &notify.Sender{Log: o.Log, Instance: a.instance(), Client: &http.Client{Transport: &http.Transport{Proxy: nil, ForceAttemptHTTP2: true, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	a.cfg = &configManager{app: a, path: o.ConfigPath}
	a.pki, err = loadSitePKI(o.DataDir, o.Now())
	return err
}

// newMaster creates the master end of the cluster protocol and the engine.
func (a *App) newMaster() error {
	o, st := a.opts, a.store
	a.master = cluster.NewMaster(cluster.MasterOptions{
		Auth:  func(token, addr string) (string, error) { return st.AgentNodeByToken(token, addr) },
		Known: a.isAgentNode,
		Tunables: func() tunables.Set {
			if c := a.applied.Load(); c != nil {
				return c.Tunables
			}
			ts, _ := tunables.New(nil)
			return ts
		},
		Log: o.Log.With("component", "cluster"), Now: o.Now,
		Term:    a.Term,
		OnLocal: a.onSiteLocalReport,
		Retired: func() bool { return a.isMember() || a.SupersededBy() != nil },
		Successor: func() string {
			// A replaced master that rejoined sends agents to the new one.
			a.am.mu.Lock()
			defer a.am.mu.Unlock()
			if a.am.member != nil {
				return a.am.member.Server
			}
			return ""
		},
		Superseded:      func(term uint64, node string) { a.supersede(term, node) },
		Standby:         a.isStandby,
		WriteState:      a.writeState,
		PeerFingerprint: func() string { return a.pki.PeerIdentity().Fingerprint() },
		ReachKey:        a.masterReachKey,
		Self: func() string {
			if c := a.applied.Load(); c != nil {
				return c.MName
			}
			return ""
		},
		License: func() *license.State {
			if a.license == nil {
				return nil
			}
			st := a.license.State()
			if !st.Registered {
				return nil
			}
			return &st
		},
	})
	a.rechecks = newPeerRechecker()
	a.engine = engine.New(engine.Deps{
		Clock: o.Now, Probe: o.Probe, Send: a.send, Sink: &sink{a: a, Store: st},
		InContainer: netscope.InContainer(), Remote: a.master, Log: o.Log,
		FirstFailure: a.firstFailure, Verify: a.sender.Verify, Broken: a.InRepair,
	})
	a.master.SetSink(a.engine)
	return nil
}

// loadState loads the membership, the replica copy and the configuration,
// and moves the databases to this site's records.
func (a *App) loadState() error {
	st := a.store
	a.loadMembership()
	a.loadReplica()
	if err := a.cfg.load(); err != nil {
		return err
	}
	migrationCfg := a.EffectiveConfig()
	if migrationCfg == nil {
		migrationCfg = a.cfg.current().Config
	}
	source := a.nodeName()
	if source == "" {
		source = migrationCfg.MName
	}
	_ = st.SetSetting("source_node", source)
	if _, err := os.Stat(a.dataPath(".db-epoch-reset")); err != nil {
		return nil
	}
	// The restored database is a copy of a running server, so it says that
	// server never shut down: this start follows a restore, not a crash.
	st.PrevClean = true
	if err := st.RotateDBEpoch(source); err != nil {
		return err
	}
	if err := os.Remove(a.dataPath(".db-epoch-reset")); err != nil {
		return err
	}
	return st.Audit(auditEntry("system.restore_epoch", "system", map[string]any{"site": a.nodeName()}))
}

// restoreEngine gives the engine its states and incidents back and applies
// the configuration.
func (a *App) restoreEngine() error {
	st := a.store
	states, _ := st.States()
	incidents, _ := st.OpenIncidents()
	intents, _ := st.PendingIntents()
	a.engine.Restore(states, incidents, intents)
	// The clean-up keeps as much as the rules need, so all of it is theirs.
	if v, err := st.ValueSamples(a.now().Add(-valuerule.MaxSpan - 24*time.Hour)); err == nil {
		a.engine.LoadValues(v)
	}
	a.applyConfig(a.cfg.current().Config)
	a.importContactsOnce()
	// A returning old master must learn of a higher term before it acts as
	// master or fires startup/system notices (BUG-15 / Rule 2).
	a.probeForeignMastersAtStart()
	if a.SupersededBy() == nil && !st.FirstRun {
		// A brand-new installation was not "restarted".
		a.engine.StartupNotice(st.PrevClean, st.PrevBeat)
	}
	return nil
}

// recordVersion audits an upgrade.
func (a *App) recordVersion() {
	v := a.opts.Version
	if v == "" {
		return
	}
	if prev, _ := a.store.Setting("version"); prev != v {
		if prev != "" {
			_ = a.store.Audit(store.AuditEntry{Actor: "system", Action: "system.upgrade", Detail: map[string]any{"from": prev, "to": v}})
		}
		_ = a.store.SetSetting("version", v)
	}
}

// SetPublisher installs the live-event broadcaster (the SSE hub).
func (a *App) SetPublisher(f func(typ string, v any)) {
	a.pubMu.Lock()
	a.publish = f
	a.pubMu.Unlock()
}

func (a *App) emit(typ string, v any) {
	a.pubMu.RLock()
	f := a.publish
	a.pubMu.RUnlock()
	f(typ, v)
}

// renameMonitors carries the history of renamed monitors over before the
// new configuration is applied: renames made through the API, and was=
// written in the file.
func (a *App) renameMonitors(old, cfg *config.Config, renames map[string]string) {
	all := map[string]string{}
	for o, n := range renames {
		all[o] = n
	}
	for _, m := range cfg.Monitors {
		if w := m.Opts["was"]; w != "" {
			all[w] = m.Name
		}
	}
	for o, n := range all {
		// Only a monitor that existed and is gone, under a new name that
		// did not exist: was= is a no-op once applied.
		if o == n || old.FindMonitor(o) == nil || cfg.FindMonitor(o) != nil || cfg.FindMonitor(n) == nil || old.FindMonitor(n) != nil {
			continue
		}
		if err := a.store.RenameMonitor(o, n); err != nil {
			a.log.Error("rename monitor", "from", o, "to", n, "err", err)
			continue
		}
		a.engine.RenameMonitor(o, n)
		a.log.Info("monitor renamed", "from", o, "to", n)
	}
}

func (a *App) applyConfig(cfg *config.Config) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	a.applyLocked(cfg)
}

// applyLocked is applyConfig with applyMu held.
func (a *App) applyLocked(cfg *config.Config) {
	runtimeCfg := cfg
	if a.isMember() {
		a.replica.mu.Lock()
		if a.replica.cfg != nil {
			runtimeCfg = a.replica.cfg
		}
		a.replica.mu.Unlock()
	}
	a.store.SetTunables(runtimeCfg.Tunables)
	a.loadDirectory(runtimeCfg.Tunables)
	probe.SetDNSServers(strings.Split(runtimeCfg.Tunables.Raw("probe.dns-servers"), ","))
	lec, local := a.localEngineConfig()
	defs := make([]store.MonitorDef, 0, len(cfg.Monitors))
	for _, m := range cfg.Monitors {
		defs = append(defs, store.MonitorDef{Name: m.Name, DefHash: m.DefHash})
	}
	if local {
		// A replica checking on its own keeps history for the master's
		// monitors it runs.
		defs = defs[:0]
		for _, m := range lec.Monitors {
			defs = append(defs, store.MonitorDef{Name: m.Name, DefHash: m.DefHash})
		}
	}
	siteLocal := a.loadSiteLocal()
	have := map[string]bool{}
	for _, d := range defs {
		have[d.Name] = true
	}
	for _, d := range siteLocalDefs(siteLocal) {
		if !have[d.Name] {
			defs = append(defs, d)
		}
	}
	if err := a.store.SyncMonitors(defs); err != nil {
		a.log.Error("monitor ids", "err", err)
	}
	ec := a.engineConfig(cfg)
	a.applied.Store(cfg)
	if local {
		// A replica that cannot reach its master checks on its own.
		ec = lec
	} else if a.isMember() {
		// Connected member: never judge peers from a leftover master-era
		// NODE list in the local file (BUG-9).
		ec.Nodes, ec.Self = nil, ""
	}
	_ = a.store.SetSetting("source_node", ec.SourceNode)
	agentEC := ec
	// Install only monitors assigned to this site; no remote round is scheduled.
	self := ec.Self
	if self == "" {
		self = cfg.MName
	}
	keep := ec.Monitors[:0:0]
	for _, m := range ec.Monitors {
		if len(m.Nodes) > 0 && !containsStr(m.Nodes, self) {
			continue
		}
		m.Nodes = nil
		keep = append(keep, m)
	}
	ec.Monitors = keep
	a.addSiteLocal(&ec, siteLocal)
	a.applySitePauses(&ec)
	installed := map[string]bool{}
	for _, m := range ec.Monitors {
		installed[m.Name] = true
	}
	for i := range ec.Monitors {
		parents := []string{}
		for _, p := range ec.Monitors[i].Parents {
			if installed[p] {
				parents = append(parents, p)
			}
		}
		ec.Monitors[i].Parents = parents
	}
	hashes := map[string]string{}
	sites := map[string]bool{runtimeCfg.MName: true, ec.SourceNode: true}
	for _, m := range runtimeCfg.Monitors {
		hashes[m.Name] = m.DefHash
	}
	for _, m := range ec.Monitors {
		hashes[m.Name] = m.DefHash
	}
	for _, n := range runtimeCfg.Nodes {
		sites[n.Name] = true
	}
	if err := a.store.PruneObservationConfig(hashes, sites); err != nil {
		a.log.Warn("prune observation configuration", "err", err)
	}
	a.syncLocalPauseObservations(runtimeCfg, ec.SourceNode)
	a.store.SetValueSpans(engine.ValueSpans(ec.Monitors, ec.Tunables.Duration("values.median-window")))
	a.engine.Apply(ec)
	a.master.SetConfigs(agentConfigs(cfg, agentEC))
	go a.syncStandbys()
}

// isAgentNode reports whether name is a remote node of the running
// configuration (the master's own NODE record is not one).
func (a *App) isAgentNode(name string) bool {
	c := a.applied.Load()
	if c == nil || name == c.MName {
		return false
	}
	for _, n := range c.Nodes {
		if n.Name == name {
			return true
		}
	}
	return false
}

func (a *App) now() time.Time { return a.opts.Now() }

func (a *App) heartbeatURL() string {
	if v, _ := a.store.Setting("heartbeat_url"); v != "" {
		return v
	}
	return a.opts.HeartbeatURL
}

// Run runs the engine and the background jobs until ctx ends, then closes
// the store (writing the clean-shutdown marker).
func (a *App) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	run := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	run(func() { a.engine.Run(ctx) })
	run(func() { a.heartbeat.Run(ctx) })
	run(func() { a.runAgentMode(ctx) })
	run(func() { a.runReplica(ctx) })
	run(func() { a.runSiteObservations(ctx) })
	run(func() { a.runPeerRechecks(ctx) })
	run(func() { a.runGatewayMonitors(ctx) })
	run(func() { a.runWeeklyReport(ctx) })
	run(func() { a.every(ctx, 2*time.Second, a.cfg.check) })
	run(func() {
		_ = a.store.Beat() // a crash in the first half minute has a time too
		a.every(ctx, 30*time.Second, func() { _ = a.store.Beat() })
	})
	run(func() { a.every(ctx, 15*time.Second, func() { a.watchStorage(); a.watchPort() }) })
	run(func() {
		a.every(ctx, time.Hour, func() {
			a.RecheckLicense()
		})
	})
	run(func() {
		a.every(ctx, a.Config().Config.Tunables.Duration("cluster.standby-sync"), a.syncStandbys)
	})
	run(func() {
		a.retirePrevious(ctx)
		a.every(ctx, time.Minute, func() { a.retirePrevious(ctx) })
	})
	run(func() {
		a.persistPeerListens()
		// Often, so a master lost soon after a standby joined already
		// knows the standby's identity when it comes back; the files are
		// written only when they change.
		a.every(ctx, 5*time.Second, a.persistPeerListens)
	})
	run(func() {
		// Often at first: a master that comes back after being replaced
		// must find the new one before it does much as a master itself.
		a.everyFor(ctx, 2*time.Second, 2*time.Minute, a.watchForeignMasters)
		a.every(ctx, 10*time.Second, a.watchForeignMasters)
	})
	// every blocks, so the rejoin retry needs a loop of its own: in the
	// same one as watchForeignMasters it never ran, and a replaced master
	// whose first rejoin failed stayed outside the cluster.
	run(func() { a.every(ctx, 15*time.Second, a.watchSupersededRejoin) })
	run(func() {
		a.every(ctx, time.Hour, func() {
			ts := a.cfg.current().Config.Tunables
			r := store.RetentionFrom(ts)
			if a.store.LowDisk(&r, ts) {
				free, _ := a.store.FreeRatio()
				a.log.Warn("disk almost full: keeping raw results for a shorter time", "free", fmt.Sprintf("%.1f%%", free*100), "raw_retention", r.Raw)
			}
			if err := a.store.Prune(r); err != nil {
				a.log.Warn("prune", "err", err)
			}
		})
	})
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	run(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-hup:
				a.log.Info("SIGHUP: checking the configuration file")
				a.cfg.check()
			}
		}
	})
	<-ctx.Done()
	a.stopBackground()
	a.master.Close()
	wg.Wait()
	return a.store.Close()
}

// everyFor calls f every d until total has passed (or ctx ends).
func (a *App) everyFor(ctx context.Context, d, total time.Duration, f func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	end := time.After(total)
	for {
		select {
		case <-ctx.Done():
			return
		case <-end:
			return
		case <-t.C:
			f()
		}
	}
}

func (a *App) every(ctx context.Context, d time.Duration, f func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.guard("periodic task", f)
		}
	}
}

// guard runs f and logs a panic instead of letting it end the process: a
// periodic task that fails once is tried again at its next tick.
func (a *App) guard(what string, f func()) {
	defer func() {
		if v := recover(); v != nil {
			a.log.Error(what+" crashed", "panic", v, "stack", string(debug.Stack()))
		}
	}()
	f()
}

// Accessors for the HTTP layer.

// Engine returns the engine.
func (a *App) Engine() *engine.Engine { return a.engine }

// Cluster returns the master end of the agent protocol.
func (a *App) Cluster() *cluster.Master { return a.master }

// PKI returns the cluster CA and the certificate agents connect to.
func (a *App) PKI() *cluster.PKI { return a.pki }

// Store returns the store.
func (a *App) Store() *store.Store { return a.store }

// SecretStore returns the encrypted secrets.
func (a *App) SecretStore() *store.Secrets { return a.secrets }

// Config returns the active configuration.
func (a *App) Config() ConfigState { return a.cfg.current() }

// ConfigPath is the path of the configuration file.
func (a *App) ConfigPath() string { return a.cfg.path }

// watchStorage turns writes that keep failing (a full disk, a read-only
// file system) into a system incident, so it does not go unnoticed.
func (a *App) watchStorage() {
	wh := a.store.WriteHealth()
	failing := wh.Failing && a.now().Sub(wh.Since) >= a.Config().Config.Tunables.Duration("storage.write-alert")
	a.engine.StorageFailing(failing, wh.Since, wh.Error, wh.Lost)
}

// InRepair reports repair mode: monitors.conf has errors, there is no
// earlier good version, and nothing is monitored.
func (a *App) InRepair() bool {
	a.cfg.mu.Lock()
	defer a.cfg.mu.Unlock()
	return a.cfg.inRepair
}

// Banner returns the configuration banner, if any.
func (a *App) Banner() *Banner {
	a.cfg.mu.Lock()
	defer a.cfg.mu.Unlock()
	return a.cfg.banner
}

// SaveConfig validates and applies a new text.
func (a *App) SaveConfig(text []byte, ifMatch, author, message string) (ConfigState, error) {
	return a.SaveConfigFrom(text, ifMatch, author, message, nil)
}

// SaveConfigFrom is SaveConfig for a change from the web UI or the API:
// client (the sign-in and browser) goes into the audit log's entry.
func (a *App) SaveConfigFrom(text []byte, ifMatch, author, message string, client map[string]any) (ConfigState, error) {
	if err := a.editable(); err != nil {
		return a.Config(), err
	}
	return a.cfg.save(text, ifMatch, author, message, client)
}

// ValidateConfig checks a text without applying it.
func (a *App) ValidateConfig(text []byte) (*config.Config, []config.Diagnostic) {
	_, cfg, diags := config.Load(a.cfg.path, text, a.validators())
	return cfg, diags
}

// EditConfig applies a structured change (record upsert, delete, tunables).
func (a *App) EditConfig(author, message string, change func(f *config.File) error) (ConfigState, error) {
	return a.EditConfigFrom(author, message, nil, change)
}

// EditConfigFrom is EditConfig for a change from the web UI or the API,
// with the client it came from (see SaveConfigFrom).
func (a *App) EditConfigFrom(author, message string, client map[string]any, change func(f *config.File) error) (ConfigState, error) {
	if err := a.editable(); err != nil {
		return a.Config(), err
	}
	return a.cfg.edit(author, message, client, change)
}

// editConfigCapExempt is EditConfig for a change the monitor limit
// does not govern: an import (it already held its result to the monitor
// limit) or the gateway seeding (its monitors never count, so adding
// one cannot pass the limit either).
func (a *App) editConfigCapExempt(author, message string, change func(f *config.File) error) (ConfigState, error) {
	if err := a.editable(); err != nil {
		return a.Config(), err
	}
	a.cfg.capExempt.Add(1)
	defer a.cfg.capExempt.Add(-1)
	return a.cfg.edit(author, message, nil, change)
}

// editConfigImport is EditConfig for an import: the import already held
// its result to the monitor limit.
func (a *App) editConfigImport(author, message string, change func(f *config.File) error) (ConfigState, error) {
	return a.editConfigCapExempt(author, message, change)
}

// BumpSerial applies the file on disk with an increased serial.
func (a *App) BumpSerial(author string, client map[string]any) (ConfigState, error) {
	if err := a.editable(); err != nil {
		return a.Config(), err
	}
	return a.cfg.bumpAndApply(author, client)
}

// ErrMember refuses configuration changes on a node of a cluster: it runs
// its master's configuration, so an edit here would never be checked.
var ErrMember = errors.New("this server is a node of a cluster and runs its master's configuration; change it on the master (this site's own monitors go in the site-local configuration)")

// editable says whether this server's configuration may be changed.
func (a *App) editable() error {
	if a.SupersededBy() != nil {
		return ErrSuperseded
	}
	a.am.mu.Lock()
	member := a.am.member != nil
	a.am.mu.Unlock()
	if member {
		return ErrMember
	}
	return nil
}

// Rollback re-applies a previous version.
func (a *App) Rollback(serial uint32, author string, client map[string]any) (ConfigState, error) {
	if err := a.editable(); err != nil {
		return a.Config(), err
	}
	return a.cfg.rollback(serial, author, client)
}

// Validators returns the validation hooks (for the CLI).
func (a *App) Validators() config.Options { return a.validators() }

// Sender returns the notification sender.
func (a *App) Sender() *notify.Sender { return a.sender }

// HeartbeatStatus returns the external heartbeat status.
func (a *App) HeartbeatStatus() engine.HeartbeatStatus { return a.heartbeat.Status() }

// BeatNow calls the external heartbeat once (settings page "test").
func (a *App) BeatNow(ctx context.Context) engine.HeartbeatStatus {
	a.heartbeat.Beat(ctx)
	return a.heartbeat.Status()
}

// Started is when this process started.
func (a *App) Started() time.Time { return a.started }

// DataDir is the data directory.
func (a *App) DataDir() string { return a.opts.DataDir }

// Version is the build version.
func (a *App) Version() string { return a.opts.Version }

// Instance is the instance name used in messages.
func (a *App) Instance() string { return a.instance() }

// SetSetting changes a runtime setting and re-applies what depends on it.
func (a *App) SetSetting(key, value string) error {
	switch key {
	case "message_lang", "base_url", "instance_name":
	default:
		if !isHeartbeatKey(key) {
			return fmt.Errorf("unknown setting %q", key)
		}
	}
	if err := checkHeartbeatSetting(key, value); err != nil {
		return err
	}
	if err := a.store.SetSetting(key, value); err != nil {
		return err
	}
	if key == "message_lang" {
		if a.isMember() {
			_ = a.store.SetSetting(ownMessageLang, "1")
		} else {
			_ = a.store.DeleteSetting(ownMessageLang)
			go a.syncStandbys() // the members write in it too
		}
	}
	if !strings.HasPrefix(key, "heartbeat_") {
		a.applyConfig(a.cfg.current().Config)
	}
	return nil
}

// Setting reads a runtime setting.
func (a *App) Setting(key string) string {
	v, _ := a.store.Setting(key)
	if v == "" {
		switch key {
		case "message_lang":
			return a.messageLang()
		case "instance_name":
			return a.instance()
		case "heartbeat_url":
			return a.opts.HeartbeatURL
		case "base_url":
			return a.opts.BaseURL
		}
	}
	return v
}

// IsInvalid reports whether err is a configuration validation error.
func IsInvalid(err error) (*InvalidError, bool) {
	var ie *InvalidError
	ok := errors.As(err, &ie)
	return ie, ok
}

// Reapply re-applies the active configuration (after a secret or a
// setting it depends on changed).
func (a *App) Reapply() { a.applyConfig(a.cfg.current().Config) }

// reapply applies the running configuration again (after a change of
// state kept outside monitors.conf, such as the directory).
func (a *App) reapply() {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	if c := a.applied.Load(); c != nil {
		a.applyLocked(c)
	}
}

// License is the registration of this installation.
func (a *App) License() *license.Checker { return a.license }

// RecheckLicense reads license.json again (the hourly job) and, when the
// effective licence changed, applies the new limits and tells the members,
// so replicas drop or follow the master's licence without waiting for
// another peer update.
func (a *App) RecheckLicense() {
	prev := a.license.State()
	a.license.Check(a.now())
	if a.license.State() != prev {
		a.LicenseChanged()
	}
}
