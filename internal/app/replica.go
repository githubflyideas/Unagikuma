package app

// Every full server keeps the shared configuration but schedules, records and
// alerts locally at all times. Shared observations never gate local checks.
// Configuration authority changes only through manual promotion.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/githubflyideas/unagikuma/internal/backup"
	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/store"
)

const (
	replicaDir    = "replica"
	replicaConfig = "master.conf" // the master's configuration, as last copied
)

// replicaState is what a replica runs while it cannot reach the master.
type replicaState struct {
	mu    sync.Mutex
	cfg   *config.Config // master configuration copy (nil: none yet)
	local bool           // checking on its own right now
	since time.Time      // when local checking started

	merging bool      // a merge push is running
	merged  time.Time // last merge push that went through
	copied  time.Time // when the copy was taken

	// aside is what this release cannot read of the copy, and refused why
	// the last copy could not be used at all ("" = it is the one in use).
	aside   []config.Aside
	refused string
}

// ReplicaStatus is shown on the node's own pages.
type ReplicaStatus struct {
	Replica  bool      `json:"replica"`
	Local    bool      `json:"local"`
	Since    time.Time `json:"since,omitzero"`
	Copied   time.Time `json:"copied,omitzero"`
	Monitors int       `json:"monitors"`
	Site     string    `json:"site,omitempty"`
	// Unreadable names what the master's configuration holds that this
	// release cannot read; Refused says why the last copy is not in use.
	Unreadable []string `json:"unreadable,omitempty"`
	Refused    string   `json:"refused,omitempty"`
}

// ReplicaStatus reports whether this server is a replica and whether it is
// checking on its own.
func (a *App) ReplicaStatus() ReplicaStatus {
	a.am.mu.Lock()
	member := a.am.member != nil
	a.am.mu.Unlock()
	site := a.site() // takes r.mu itself
	r := &a.replica
	r.mu.Lock()
	defer r.mu.Unlock()
	st := ReplicaStatus{Replica: member, Local: r.local, Since: r.since, Copied: r.copied, Site: site}
	if r.cfg != nil {
		st.Monitors = len(r.cfg.Monitors)
	}
	for _, x := range r.aside {
		st.Unreadable = append(st.Unreadable, x.String())
	}
	st.Refused = r.refused
	return st
}

// loadReplica reads the configuration copy kept from the last sync.
func (a *App) loadReplica() {
	p := a.dataPath(replicaDir, replicaConfig)
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	at := time.Time{}
	if fi, err := os.Stat(p); err == nil {
		at = fi.ModTime()
	}
	_ = a.useReplica(b, at)
}

// useReplica runs a copy of the master's configuration. The master may be
// a newer release than this one: what cannot be read is set aside and the
// rest runs. A copy without a usable part changes nothing here.
func (a *App) useReplica(text []byte, at time.Time) error {
	_, cfg, aside, diags := config.LoadUsable(a.dataPath(replicaDir, replicaConfig), text, a.validators())
	r := &a.replica
	if cfg == nil {
		why := "it cannot be read"
		for _, d := range diags {
			if d.Severity == config.SevError {
				why = d.Msg
				break
			}
		}
		a.log.Warn("the master's configuration cannot be used by this release; the last usable copy keeps running", "why", why)
		r.mu.Lock()
		r.refused = why
		r.mu.Unlock()
		return errors.New(why)
	}
	member := a.isMember()
	r.mu.Lock()
	news := !slices.Equal(r.aside, aside)
	r.cfg, r.local, r.copied, r.aside, r.refused = cfg, member, at, aside, ""
	r.mu.Unlock()
	if news && len(aside) > 0 {
		a.log.Warn("this release cannot read all of the master's configuration: upgrade Unagikuma on this machine", "count", len(aside), "left_out", firstAsides(aside, 10))
	}
	return nil
}

// firstAsides names at most n of what was set aside.
func firstAsides(aside []config.Aside, n int) []string {
	var out []string
	for _, x := range aside[:min(n, len(aside))] {
		out = append(out, x.String())
	}
	return out
}

// configLeft is what this node reports to the master: the checks it cannot
// run because its release does not know them, then the rest it left out,
// and why the last configuration is not in use at all.
func (a *App) configLeft() (left []string, refused string) {
	r := &a.replica
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, checks := range []bool{true, false} {
		for _, x := range r.aside {
			if x.Monitor == checks {
				if left = append(left, x.Label()); len(left) == cluster.MaxLeft {
					return left, r.refused
				}
			}
		}
	}
	return left, r.refused
}

// keepReplicaCopy unpacks a fresh state archive: the master's configuration
// is kept for checking on its own, its secrets are re-encrypted into this
// server's secret store so its channels and checks keep working.
func (a *App) keepReplicaCopy(archive, key string) (err error) {
	applied := false
	defer func() {
		if err != nil && !applied {
			// The configuration before goes on; the master is told why.
			a.replica.mu.Lock()
			a.replica.refused = err.Error()
			a.replica.mu.Unlock()
		}
	}()
	tmp, err := os.MkdirTemp(a.dataPath(standbyDir), ".unpack-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	cfgPath := filepath.Join(tmp, "monitors.conf")
	if _, err := backup.Restore(f, tmp, cfgPath, key, true); err != nil {
		return fmt.Errorf("unpack the master's state: %w", err)
	}
	if err := a.copySecrets(tmp, cfgPath); err != nil {
		// A check whose secret did not arrive says so by itself; the rest of
		// the configuration is not held back for it.
		a.log.Warn("could not copy the master's contacts and secrets; the next copy tries again", "err", err)
	}
	if c, err := readCarry(tmp, a.now()); err != nil {
		a.log.Warn("could not read silences and changes from the master's state", "err", err)
	} else if cb, err := json.Marshal(c); err == nil {
		_ = os.MkdirAll(a.dataPath(replicaDir), 0o700)
		_ = writeFileAtomic(a.dataPath(replicaDir, replicaCarryFile), cb, 0o600)
	}
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.dataPath(replicaDir), 0o700); err != nil {
		return err
	}
	// Only a copy that can be used replaces the one kept: after a restart
	// this server runs what it finds here.
	if err := a.useReplica(b, a.now()); err != nil {
		return err
	}
	applied = true
	dst := a.dataPath(replicaDir, replicaConfig)
	if err := os.WriteFile(dst+".tmp", b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(dst+".tmp", dst); err != nil {
		return err
	}
	a.replica.mu.Lock()
	local := a.replica.local
	a.replica.mu.Unlock()
	if local {
		a.Reapply()
	}
	return nil
}

// pushMonitors names the PUSH monitors of a configuration.
func pushMonitors(text []byte) []string {
	f, _ := config.Parse(replicaConfig, text)
	var out []string
	for _, r := range f.Records() {
		if r.Type == "PUSH" {
			out = append(out, r.Name)
		}
	}
	return out
}

func (a *App) copySecrets(dir, cfgPath string) error {
	kek, err := store.LoadOrCreateKey(dir)
	if err != nil {
		return err
	}
	st, err := store.Open(dir, store.Options{Log: a.log.With("component", "replica-copy"), Now: a.opts.Now})
	if err != nil {
		return err
	}
	defer st.Close()
	if err := a.store.CopyControlFrom(st, false); err != nil {
		return err
	}
	if text, err := os.ReadFile(cfgPath); err == nil {
		if err := a.store.CopyPushTokens(st, pushMonitors(text)); err != nil {
			return err
		}
	}
	a.followMessageLang(st)
	return copySecretStores(st.Secrets(kek), a.secrets)
}

// ownMessageLang marks a language that was chosen on this member.
const ownMessageLang = "message_lang_own"

// followMessageLang writes this member's messages in the master's language:
// the channels are shared, and one outage would otherwise be told in two. A
// language chosen on this machine after it joined stays.
func (a *App) followMessageLang(master *store.Store) {
	if own, _ := a.store.Setting(ownMessageLang); own != "" {
		return
	}
	lang, err := master.Setting("message_lang")
	if have, _ := a.store.Setting("message_lang"); err != nil || lang == "" || lang == have {
		return
	}
	if err := a.store.SetSetting("message_lang", lang); err != nil {
		a.log.Warn("could not take over the language of the messages", "err", err)
	}
}

func copySecretStores(src, dst *store.Secrets) error {
	list, err := src.List()
	if err != nil {
		return err
	}
	var errs []error
	for _, si := range list {
		v, err := src.Get(si.Name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if cur, err := dst.Get(si.Name); err == nil && cur == v {
			continue
		}
		if err := dst.Put(si.Name, v, si.Scopes); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// watchReplica keeps checking independent of the configuration master's link.
func (a *App) watchReplica() {
	a.am.mu.Lock()
	ag := a.am.agent
	a.am.mu.Unlock()
	r := &a.replica
	r.mu.Lock()
	want := ag != nil && r.cfg != nil
	change := want != r.local
	r.local = want
	if change && want {
		r.since = a.now()
	}
	r.mu.Unlock()
	if want {
		a.feedPeers()
		a.maybePushMerge(false)
	}
	if change {
		a.Reapply()
	}
}

// localEngineConfig is what a replica runs on its own: the master's
// monitors, channels and policies, judged by this node alone. Monitors
// pinned to other nodes only are left to them.
func (a *App) localEngineConfig() (engine.Config, bool) {
	r := &a.replica
	r.mu.Lock()
	cfg, local := r.cfg, r.local
	r.mu.Unlock()
	if !local || cfg == nil {
		return engine.Config{}, false
	}
	self := a.nodeName()
	ec := a.engineConfig(cfg)
	ec.SourceNode = self
	// Peer reachability is informational; each target is checked locally.
	ec.Nodes, ec.Self = nil, self
	seenMaster := false
	for _, n := range cfg.Nodes {
		seenMaster = seenMaster || n.Name == cfg.MName
		if n.Name == self {
			continue
		}
		ec.Nodes = append(ec.Nodes, engine.NodeSpec{Name: n.Name, Title: n.Description, Region: n.Region, Policy: n.Policy, Timeout: n.NodeTimeout})
	}
	if !seenMaster && cfg.MName != self {
		ec.Nodes = append(ec.Nodes, engine.NodeSpec{Name: cfg.MName})
	}
	keep := ec.Monitors[:0]
	for _, m := range ec.Monitors {
		if len(m.Nodes) > 0 && !containsStr(m.Nodes, self) {
			continue
		}
		m.Nodes = nil
		keep = append(keep, m)
	}
	ec.Monitors = keep
	// Shared maintenance applies here; ACKs and silences remain source-local.
	ec.Maints = ec.Maints[:0:0]
	for _, mt := range cfg.Maints {
		ec.Maints = append(ec.Maints, engine.MaintSpec{Name: mt.Name, Title: mt.Title, Monitors: mt.Monitors, Schedule: mt.Schedule, Notify: mt.Notify})
	}
	ec.Anchors, ec.LocalDetect = nil, true
	for _, n := range cfg.Nodes {
		if n.Name != self {
			continue
		}
		ec.LocalDetect = n.LocalDetect && !n.NoAnchors
		for _, x := range n.AnchorsLAN {
			ec.Anchors = append(ec.Anchors, engine.AnchorSpec{Kind: engine.AnchorLAN, Addr: x})
		}
		for _, x := range n.AnchorsWAN {
			ec.Anchors = append(ec.Anchors, engine.AnchorSpec{Kind: engine.AnchorWAN, Addr: x})
		}
	}
	return ec, true
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// nodeName is this server's node name in the cluster.
func (a *App) nodeName() string {
	a.am.mu.Lock()
	defer a.am.mu.Unlock()
	if a.am.member != nil {
		return a.am.member.Node
	}
	if c := a.applied.Load(); c != nil {
		return c.MName
	}
	return ""
}

// site names this server in messages by its node name, as the other sites'
// results in every message do. A single machine has no site.
func (a *App) site() string {
	self := a.nodeName()
	a.am.mu.Lock()
	member := a.am.member != nil
	a.am.mu.Unlock()
	if member {
		return self
	}
	cfg := a.applied.Load()
	if cfg == nil {
		return ""
	}
	for _, n := range cfg.Nodes {
		if n.Name != cfg.MName {
			return self // a cluster
		}
	}
	return ""
}

// runReplica runs the replica watch while ctx lives.
func (a *App) runReplica(ctx context.Context) {
	a.every(ctx, 2*time.Second, a.watchReplica)
}

// stateAge is how long ago this node last copied the master's state; false
// when it has never had a copy.
func (a *App) stateAge() (time.Duration, bool) {
	m := a.Standby()
	if m.Key == "" || m.Fetched.IsZero() {
		return 0, false
	}
	return a.now().Sub(m.Fetched), true
}

// replicaSerial is the serial of the master's configuration this server
// runs, 0 without one.
func (a *App) replicaSerial() uint32 {
	a.replica.mu.Lock()
	defer a.replica.mu.Unlock()
	if a.replica.cfg == nil {
		return 0
	}
	return a.replica.cfg.Serial
}

// replicaSynced reports whether this server has its copy of the master's
// state, without which it checks nothing.
func (a *App) replicaSynced() bool {
	a.replica.mu.Lock()
	defer a.replica.mu.Unlock()
	return a.replica.cfg != nil
}
