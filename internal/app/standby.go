package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/backup"
	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/license"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// Handing the master role to another server without an election: the
// master keeps standbys (NODE standby=https://…) supplied with a copy of
// its state — databases, monitors.conf, the secret key and the cluster CA
// — so a standby can take over by restoring it. Every handover raises the
// term; agents follow the highest term they have seen, and a master that
// learns of a higher term steps down, so two masters never run at once
// for long. Promotion is always somebody's decision (a button or
// `unagikuma promote`), never automatic: without a quorum protocol an
// automatic takeover could split the cluster when the network does.
const (
	termFile       = "cluster-term"
	supersededFile = "cluster-superseded.json"
	standbyDir     = "standby"
	stateFile      = "state.nkb"
	stateMetaFile  = "state.json"
	promoteFile    = "promote.json"
	previousFile   = "cluster-previous.json"
)

// StandbyState is the copy of the master's state a standby holds.
type StandbyState struct {
	Term    uint64    `json:"term"` // the master's term when it was taken
	Fetched time.Time `json:"fetched"`
	Size    int64     `json:"size"`
	Key     string    `json:"key"`
	Error   string    `json:"error,omitempty"` // last failed fetch
}

// Superseded records that this master was replaced.
type Superseded struct {
	Term uint64    `json:"term"`
	At   time.Time `json:"at"`
	By   string    `json:"by,omitempty"` // the node it was handed to, or that reported the newer master
}

func (a *App) dataPath(name ...string) string {
	return filepath.Join(append([]string{a.opts.DataDir}, name...)...)
}

// Term is this master's term: 0 until the first handover.
func (a *App) Term() uint64 {
	b, err := os.ReadFile(a.dataPath(termFile))
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return n
}

// SupersededBy reports whether this master was replaced.
func (a *App) SupersededBy() *Superseded {
	b, err := os.ReadFile(a.dataPath(supersededFile))
	if err != nil {
		return nil
	}
	var s Superseded
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

// supersede retires configuration authority and refuses agents; local target
// checking continues. The authority handover survives restarts.
func (a *App) supersede(term uint64, by string) {
	if s := a.SupersededBy(); s != nil && s.Term >= term {
		return
	}
	s := Superseded{Term: term, At: a.now(), By: by}
	b, _ := json.Marshal(s)
	if err := writeFileAtomic(a.dataPath(supersededFile), b, 0o600); err != nil {
		a.log.Error("cannot record the handover", "err", err)
	}
	a.log.Warn("configuration authority was transferred; local checks continue", "term", term, "by", by)
	_ = a.store.Audit(auditEntry("cluster.superseded", by, map[string]any{"term": term}))
	if c := a.applied.Load(); c != nil {
		a.applyConfig(c)
	}
	a.engine.ClearClusterRoleIncidents()
	a.master.Retire(fmt.Sprintf("this master was replaced (term %d)", term))
	a.emit("banner", nil)
}

// isStandby reports whether a node may hold the master's state.
func (a *App) isStandby(node string) bool {
	if c := a.applied.Load(); c != nil {
		if n := c.FindNode(node); n != nil {
			// A declared standby, or any server that joined (a replica).
			return n.Standby != "" || a.master.HasCap(node, cluster.CapReplica)
		}
	}
	return false
}

// writeState streams an encrypted state archive for a standby. The
// passphrase is new for each download and travels in a header over the
// pinned TLS session only.
func (a *App) writeState(w http.ResponseWriter) error {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	// The configuration that runs here, not the file: a hand edit that was
	// refused, or waits for a higher revision, is not for the others either.
	var text []byte
	if !a.InRepair() {
		text = []byte(a.Config().Text)
	}
	key := hex.EncodeToString(b[:])
	w.Header().Set(cluster.StateKeyHeader, key)
	w.Header().Set("Content-Type", "application/octet-stream")
	_, err := backup.Write(context.Background(), w, a.store.BackupDB, backup.Options{
		DataDir: a.opts.DataDir, ConfigPath: a.opts.ConfigPath, Config: text, Passphrase: key,
		Instance: a.instance(), Version: a.opts.Version, Now: a.now(),
	})
	return err
}

// syncStandbys asks connected standbys to fetch the state.
func (a *App) syncStandbys() {
	c := a.applied.Load()
	if c == nil || a.SupersededBy() != nil {
		return
	}
	for _, n := range c.Nodes {
		if n.Name != c.MName && a.isStandby(n.Name) {
			a.master.NotifyState(n.Name)
		}
	}
}

// ErrNotStandby means a handover target is not a connected standby.
var ErrNotStandby = errors.New("the node is not a connected standby (NODE standby=https://…)")

// HandOver makes a standby the master: it fetches the current state and
// restarts as master with the next term, while this server steps down.
func (a *App) HandOver(node, author string) (uint64, error) {
	if !a.isStandby(node) {
		return 0, ErrNotStandby
	}
	connected := false
	for _, n := range a.master.Connected() {
		connected = connected || n == node
	}
	if !connected {
		return 0, ErrNotStandby
	}
	term := a.Term() + 1
	if !a.master.Promote(node, term) {
		return 0, ErrNotStandby
	}
	_ = a.store.Audit(auditEntry("cluster.handover", author, map[string]any{"node": node, "term": term}))
	// Step down once the standby had time to fetch the state; until then
	// this master keeps serving it.
	a.scheduleSupersede(term, node)
	return term, nil
}

// scheduleSupersede steps down after the handover wait. The wait is part
// of the app's life: it ends with it (and does not start once it ended),
// so a late step-down never meets a closed database.
func (a *App) scheduleSupersede(term uint64, node string) {
	a.bgMu.Lock()
	if a.bgClosed {
		a.bgMu.Unlock()
		return
	}
	a.bg.Add(1)
	a.bgMu.Unlock()
	go func() {
		defer a.bg.Done()
		t := time.NewTimer(a.handoverWait())
		defer t.Stop()
		select {
		case <-t.C:
			a.supersede(term, node)
		case <-a.bgStop:
		}
	}()
}

// stopBackground ends the delayed work started outside Run's loops and
// waits for it.
func (a *App) stopBackground() {
	a.bgMu.Lock()
	if !a.bgClosed {
		a.bgClosed = true
		if a.bgStop != nil {
			close(a.bgStop)
		}
	}
	a.bgMu.Unlock()
	a.bg.Wait()
}

func (a *App) handoverWait() time.Duration {
	if a.opts.HandoverWait > 0 {
		return a.opts.HandoverWait
	}
	return 20 * time.Second
}

// ---- standby side ----

// fetchState keeps a fresh copy of the master's state (standby nodes).
func (a *App) fetchState(ctx context.Context, ag *cluster.Agent) (StandbyState, error) {
	dir := a.dataPath(standbyDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return StandbyState{}, err
	}
	tmp, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return StandbyState{}, err
	}
	defer os.Remove(tmp.Name())
	fctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	key, term, err := ag.FetchState(fctx, tmp)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	meta := a.Standby()
	if err != nil {
		meta.Error = err.Error()
		a.saveStandby(meta)
		return meta, err
	}
	fi, _ := os.Stat(tmp.Name())
	if err := os.Rename(tmp.Name(), filepath.Join(dir, stateFile)); err != nil {
		return meta, err
	}
	meta = StandbyState{Term: term, Fetched: a.now(), Size: fi.Size(), Key: key}
	a.saveStandby(meta)
	if err := a.keepReplicaCopy(filepath.Join(dir, stateFile), key); err != nil {
		a.log.Warn("could not keep the master's configuration for checking on its own", "err", err)
	}
	a.log.Info("master state copied", "term", term, "bytes", fi.Size())
	return meta, nil
}

func (a *App) saveStandby(m StandbyState) {
	b, _ := json.Marshal(m)
	_ = writeFileAtomic(a.dataPath(standbyDir, stateMetaFile), b, 0o600)
}

// Standby is the state copy this server holds (zero when none).
func (a *App) Standby() StandbyState {
	var m StandbyState
	if b, err := os.ReadFile(a.dataPath(standbyDir, stateMetaFile)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// ErrNoState means there is no copy of the master's state to take over
// with.
var ErrNoState = errors.New("this server holds no copy of the master's state: it is not a standby, or has not fetched it yet")

// ErrAlreadyMaster means a promote was asked of the master itself, for
// example a request sent again after the first one took effect.
var ErrAlreadyMaster = errors.New("this server is already the master")

// ErrPromoteBusy means a promote on this node is already under way.
var ErrPromoteBusy = errors.New("a promote is already under way on this node")

// knownTerm is the highest master term this node has seen: in the copy of
// the master's state, from the master it follows, as a master itself, or
// in the notice that replaced it. A member that once was master and handed
// the role back keeps an old copy and a fresh agent, so the copy alone can
// be behind the cluster; a promote from it would take a term the running
// cluster already passed and be undone when the old master comes back.
func (a *App) knownTerm(meta StandbyState, ag *cluster.Agent) uint64 {
	t := max(meta.Term, a.Term())
	if ag != nil {
		t = max(t, ag.Term())
	}
	if s := a.SupersededBy(); s != nil {
		t = max(t, s.Term)
	}
	a.am.mu.Lock()
	if a.am.member != nil {
		t = max(t, a.am.member.Term)
	}
	a.am.mu.Unlock()
	return t
}

// ErrPromoteRefused means a reachable master already holds term >= the
// term this promote would take (Rule 1 / BUG-11).
var ErrPromoteRefused = errors.New("another master is already running at an equal or higher term; promote refused")

// PromoteRefused carries the competing master for API/UI messages.
type PromoteRefused struct {
	Peer string
	Term uint64
	// Racing: the peer is not master yet but taking over at the same time.
	Racing bool
}

func (e *PromoteRefused) Error() string {
	return ErrPromoteRefused.Error()
}

func (e *PromoteRefused) Unwrap() error { return ErrPromoteRefused }

// PeerUnverified means a manual promote found a peer that answers but did
// not accept this node's proof of membership (another reach key, a clock it
// could not be corrected for, a version that signs otherwise): whether it
// is a master cannot be told, and "not online" would be a guess.
type PeerUnverified struct{ Peer string }

func (e *PeerUnverified) Error() string {
	return fmt.Sprintf("%s answers but did not accept this node's proof of membership, so it cannot be told whether it is a master; promote only if you know it is not", e.Peer)
}

// promoteDelay returns how long a manual promote waits before checking
// peers (random 1–10 s). Tests override promoteDelayFn.
var promoteDelayFn = func() time.Duration {
	var b [1]byte
	_, _ = rand.Read(b[:])
	return time.Duration(1+int(b[0])%10) * time.Second
}

// promoteRequest is left for the next start, which restores the state
// before opening anything.
type promoteRequest struct {
	Term uint64    `json:"term"`
	At   time.Time `json:"at"`
}

// Promote turns this standby into the master with term (0: the copy's term
// plus one) and asks for a restart. With a connection to the master the
// state is refreshed first.
//
// Manual promote (Rule 1 / BUG-11): wait a random 1–10 s, repeatedly asking
// every known peer and the master address list via Reach; if any reachable
// node reports a master with term >= the term this node would take, refuse.
// A handover from the current master (author "handover") skips the delay
// but still refuses a strictly newer foreign master.
func (a *App) Promote(ctx context.Context, term uint64, author string) (uint64, error) {
	return a.PromoteForce(ctx, term, author, false)
}

// ErrMasterAlive means a manual promote was asked for while the current
// master still answers: taking over then makes two masters for nothing.
type ErrMasterAlive struct {
	Master string
	Term   uint64
}

func (e *ErrMasterAlive) Error() string {
	return fmt.Sprintf("the master %s (term %d) is running: hand over from it instead, or force the promote if it is broken", e.Master, e.Term)
}

// PromoteForce is Promote; with force a manual promote goes ahead even
// though the current master answers (for a master that runs but is broken).
func (a *App) PromoteForce(ctx context.Context, term uint64, author string, force bool) (uint64, error) {
	if !a.isMember() && a.SupersededBy() == nil && a.Term() > 0 {
		// Taking over again would raise the term and forget which master
		// this one replaced, so that master could no longer rejoin.
		return 0, ErrAlreadyMaster
	}
	a.am.mu.Lock()
	ag := a.am.agent
	a.am.mu.Unlock()
	if ag != nil && ag.Status().Connected {
		if _, err := a.fetchState(ctx, ag); err != nil {
			a.log.Warn("could not refresh the master's state; taking over with the last copy", "err", err)
		}
	}
	meta := a.Standby()
	if meta.Key == "" {
		return 0, ErrNoState
	}
	if _, err := os.Stat(a.dataPath(standbyDir, stateFile)); err != nil {
		return 0, ErrNoState
	}
	known := a.knownTerm(meta, ag)
	if term == 0 {
		term = known + 1
	}
	// Remember peer listens before restart so the new master and any
	// concurrent promoter can discover each other after heal.
	a.persistPeerListens()
	manual := author != "handover"
	if manual && !force {
		// A promote is for a master that is gone. One still connected, or
		// answering at the term this copy came from, is alive.
		if ag != nil && ag.Status().Connected {
			return 0, &ErrMasterAlive{Master: ag.Status().Server, Term: known}
		}
		peer, t, ok, unverified := a.competingMasterOrUnverified(max(known, 1))
		if ok {
			if t >= term {
				return 0, &PromoteRefused{Peer: peer, Term: t}
			}
			return 0, &ErrMasterAlive{Master: peer, Term: t}
		}
		if unverified != "" {
			return 0, &PeerUnverified{Peer: unverified}
		}
	}
	if manual {
		// Shown to peers until the restart, so a member promoted at the
		// same time refuses instead of becoming a second master.
		if !a.promoting.CompareAndSwap(0, term) {
			return 0, ErrPromoteBusy
		}
		if err := a.waitPromoteGuard(ctx, term); err != nil {
			a.promoting.Store(0)
			return 0, err
		}
	}

	if peer, t, ok := a.competingMaster(term); ok {
		a.promoting.Store(0)
		a.log.Warn("promote refused: another master is already running", "peer", peer, "term", t, "want", term)
		return 0, &PromoteRefused{Peer: peer, Term: t}
	}
	if err := writePromote(a.opts.DataDir, term, a.now()); err != nil {
		a.promoting.Store(0)
		return 0, err
	}
	a.log.Warn("taking over as master: restarting", "term", term, "by", author)
	a.requestRestart()
	return term, nil
}

func writePromote(dir string, term uint64, now time.Time) error {
	b, _ := json.Marshal(promoteRequest{Term: term, At: now})
	return os.WriteFile(filepath.Join(dir, promoteFile), b, 0o600)
}

// PromoteOffline prepares a stopped standby to start as master (the
// promote command).
func PromoteOffline(dir string, now time.Time) (uint64, StandbyState, error) {
	var meta StandbyState
	b, err := os.ReadFile(filepath.Join(dir, standbyDir, stateMetaFile))
	if err != nil || json.Unmarshal(b, &meta) != nil || meta.Key == "" {
		return 0, meta, ErrNoState
	}
	a := &App{opts: Options{DataDir: dir, Now: time.Now}}
	a.loadMembership()
	term := a.knownTerm(meta, nil) + 1
	pki, err := loadSitePKI(dir, now)
	if err != nil {
		return 0, meta, err
	}
	a.pki = pki
	if err := a.waitPromoteGuard(context.Background(), term); err != nil {
		return 0, meta, err
	}
	return term, meta, writePromote(dir, term, now)
}

// takeoverError is a takeover that could not begin: nothing was changed, so
// the server goes on as the member it was.
type takeoverError struct{ error }

func (e *takeoverError) Unwrap() error { return e.error }

// takeover is all that a promotion puts in place, read and checked before
// the first file of this server changes.
type takeover struct {
	req       promoteRequest
	meta      StandbyState
	self      string
	prev      []string // where the master this standby followed can be reached
	oldMaster string
	config    []byte
	certs     map[string][]byte
	licence   []byte // nil: the master had none
	install   []byte
	base      store.Snapshot
}

// applyPromote runs at start, before anything is opened: a standby told
// to take over restores the master's state and becomes the master. When it
// cannot (a damaged copy, no room to unpack it) it returns a takeoverError
// and forgets the request: a standby that tried again at every start, and
// ended each time, would watch nothing at the very moment it is needed.
func applyPromote(dir, configPath string, opt config.Options) (bool, error) {
	b, err := os.ReadFile(filepath.Join(dir, promoteFile))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	t := takeover{certs: map[string][]byte{}}
	if err = json.Unmarshal(b, &t.req); err != nil {
		err = fmt.Errorf("%s: %w", promoteFile, err)
	} else {
		err = t.prepare(dir, opt)
	}
	if err != nil {
		if rerr := os.Remove(filepath.Join(dir, promoteFile)); rerr != nil {
			return false, rerr
		}
		return false, &takeoverError{err}
	}
	return true, t.apply(dir, configPath)
}

func (t *takeover) prepare(dir string, opt config.Options) error {
	mb, err := os.ReadFile(filepath.Join(dir, standbyDir, stateMetaFile))
	if err != nil || json.Unmarshal(mb, &t.meta) != nil {
		return ErrNoState
	}
	f, err := os.Open(filepath.Join(dir, standbyDir, stateFile))
	if err != nil {
		return ErrNoState
	}
	defer f.Close()
	// The master this standby followed: it is told to step down once it
	// can be reached, in case it was only cut off and comes back.
	if b, err := os.ReadFile(filepath.Join(dir, agentFile)); err == nil {
		var m Membership
		if json.Unmarshal(b, &m) == nil && m.Server != "" {
			t.prev = append(t.prev, m.Server)
			t.self = m.Node
		}
	}
	// Restore into isolation: a promotion transfers control, never runtime state.
	tmp, err := os.MkdirTemp(dir, ".promote-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	tmpConfig := filepath.Join(tmp, "config")
	if _, err := backup.Restore(f, tmp, tmpConfig, t.meta.Key, true); err != nil {
		return fmt.Errorf("unpack the copy of the master's state: %w", err)
	}
	for _, name := range []string{"cluster-ca.crt", "cluster-ca.key", "cluster.crt", "cluster.key"} {
		if t.certs[name], err = os.ReadFile(filepath.Join(tmp, name)); err != nil {
			return fmt.Errorf("the copy of the master's state is not complete: no %s", name)
		}
	}
	// The licence is the cluster's, issued for the master's installation
	// number: without it the new master falls back to the free limits and
	// refuses the cluster's own monitors.conf. A master without one leaves
	// this machine's own licence.
	if t.licence, err = os.ReadFile(filepath.Join(tmp, license.FileName)); err == nil {
		if t.install, err = os.ReadFile(filepath.Join(tmp, license.InstallationFile)); err != nil {
			return errors.New("the master's licence came without its installation number")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if t.oldMaster, err = adoptPromotedConfig(tmpConfig, t.self, opt); err != nil {
		return fmt.Errorf("adopt the configuration as this node: %w", err)
	}
	if t.config, err = os.ReadFile(tmpConfig); err != nil {
		return err
	}
	src, err := store.Open(tmp, store.Options{Tool: true})
	if err != nil {
		return err
	}
	defer src.Close()
	t.base, _ = src.SnapshotsAt(1 << 62)
	t.base.Text = ""
	// People, contacts and secrets: what every copy of the state already
	// brings to a member, so having them changes nothing for one.
	dst, err := store.Open(dir, store.Options{Tool: true})
	if err != nil {
		return err
	}
	defer dst.Close()
	srcKey, err := store.LoadOrCreateKey(tmp)
	if err != nil {
		return err
	}
	dstKey, err := store.LoadOrCreateKey(dir)
	if err != nil {
		return err
	}
	if err := dst.CopyControlFrom(src, true); err != nil {
		return err
	}
	if err := dst.CopyPushTokens(src, pushMonitors(t.config)); err != nil {
		return err
	}
	if err := dst.CopyStatusPages(src); err != nil {
		return err
	}
	return copySecretStores(src.Secrets(srcKey), dst.Secrets(dstKey))
}

func (t *takeover) apply(dir, configPath string) error {
	for name, b := range t.certs {
		if err := writePeerAtomic(filepath.Join(dir, name), b); err != nil {
			return err
		}
	}
	if t.licence != nil {
		if err := writeFileAtomic(filepath.Join(dir, license.InstallationFile), t.install, 0o644); err != nil {
			return err
		}
		if err := writeFileAtomic(filepath.Join(dir, license.FileName), t.licence, 0o644); err != nil {
			return err
		}
	}
	if err := writePeerAtomic(configPath, t.config); err != nil {
		return err
	}
	markPromotedClean(dir)
	pb, _ := json.Marshal(promoted{Self: t.self, OldMaster: t.oldMaster, Term: t.req.Term, PrevTerm: t.meta.Term, Base: t.base, OwnMerged: true, Marks: map[string]int64{}})
	if err := os.WriteFile(filepath.Join(dir, promotedFile), pb, 0o600); err != nil {
		return err
	}
	for _, name := range []string{agentFile, agentTokenFile, supersededFile, promoteFile, pendingRejoinFile} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	if len(t.prev) > 0 {
		b, _ := json.Marshal(t.prev)
		_ = os.WriteFile(filepath.Join(dir, previousFile), b, 0o644)
	}
	return os.WriteFile(filepath.Join(dir, termFile), []byte(strconv.FormatUint(t.req.Term, 10)+"\n"), 0o644)
}

// markPromotedClean records that a promote restart is a clean handover, not
// a crash of the previous process that owned this data directory.
func markPromotedClean(dir string) {
	st, err := store.Open(dir, store.Options{Tool: true})
	if err != nil {
		return
	}
	defer st.Close()
	_ = st.SetSetting("clean_shutdown", "1")
	_ = st.SetSetting("last_beat", "")
}

// adoptPromotedConfig makes the promoting node the master in the restored
// configuration (master=<self>) so its own NODE record is no longer treated
// as a missing remote agent. The previous master's name is returned so it
// can rejoin under that name.
//
// What this release cannot read is set aside, as while it was a member: a
// file it refuses would leave the new master checking nothing at all. The
// records stay in the file as comments.
func adoptPromotedConfig(configPath, self string, opt config.Options) (string, error) {
	if self == "" {
		return "", nil
	}
	b, err := os.ReadFile(configPath)
	if err != nil {
		return "", err
	}
	f, diags := config.Parse(configPath, b)
	if config.HasErrors(diags) {
		return "", fmt.Errorf("parse: %v", diags[0])
	}
	usable, cfg, aside, diags := config.LoadUsable(configPath, b, opt)
	if cfg == nil {
		return "", fmt.Errorf("load: %v", diags)
	}
	if len(aside) > 0 {
		f = usable
	}
	old := cfg.MName
	if old == self {
		return old, nil
	}
	// The previous master is still a physical monitoring site. Keep it in
	// the configuration before changing authority, including old nodes= scopes.
	exists := false
	for _, n := range cfg.Nodes {
		if n.Name == old {
			exists = true
		}
	}
	if !exists {
		if cfg.HasName(old) {
			return "", fmt.Errorf("previous site name %q conflicts with another record", old)
		}
		if err := f.UpsertRecord(config.RecordSpec{Name: old, Type: "NODE", Target: old}); err != nil {
			return "", err
		}
	}
	if err := f.SetMaster(self); err != nil {
		return "", err
	}
	if _, _, diags := config.Load(configPath, f.Bytes(), opt); config.HasErrors(diags) {
		return "", fmt.Errorf("promoted configuration: %v", diags)
	}
	cur, err := f.Serial()
	if err != nil {
		return "", err
	}
	next, _, _ := config.NextSerial(cur, time.Now().UTC())
	if err := f.SetSerial(next); err != nil {
		return "", err
	}
	if err := os.WriteFile(configPath, f.Bytes(), 0o600); err != nil {
		return "", err
	}
	return old, nil
}

// requestRestart asks the process to restart (the server command re-runs
// itself once Run returns).
func (a *App) requestRestart() {
	a.restartOnce.Do(func() { close(a.restart) })
}

// RestartRequested is closed when the app needs a restart.
func (a *App) RestartRequested() <-chan struct{} { return a.restart }

func auditEntry(action, actor string, detail map[string]any) store.AuditEntry {
	return store.AuditEntry{Action: action, Actor: actor, Target: "cluster", Detail: detail}
}

// ErrSuperseded refuses configuration changes on a master that handed
// over: they belong on the new master.
var ErrSuperseded = errors.New("this server handed the master role to another one; change the configuration there")

// retirePrevious tells the master this one replaced to step down, until
// it confirms: the former master retains local checks but no longer
// accepts configuration changes or claims configuration authority.
func (a *App) retirePrevious(ctx context.Context) {
	b, err := os.ReadFile(a.dataPath(previousFile))
	if err != nil || a.SupersededBy() != nil {
		return
	}
	var prev []string
	if json.Unmarshal(b, &prev) != nil {
		return
	}
	n, err := a.pki.RetireNotice(a.Term(), a.now())
	if err != nil {
		return
	}
	a.rejoinOffer(&n)
	// Also tell every known peer listen address (BUG-10): replicas learn the
	// successor even while the old master is still unreachable.
	seen := map[string]bool{}
	for _, srv := range prev {
		seen[srv] = true
	}
	for _, host := range a.peerListenAddrs() {
		u := "https://" + host
		if !seen[u] && !seen[host] {
			prev = append(prev, u)
			seen[u] = true
		}
	}
	var left []string
	for _, srv := range prev {
		sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := cluster.SendRetire(sctx, srv, a.pki.Fingerprint(), n)
		cancel()
		if err != nil {
			a.log.Debug("previous master not told yet", "server", srv, "err", err)
			left = append(left, srv)
			continue
		}
		a.log.Info("the previous master acknowledged the handover", "server", srv)
	}
	if len(left) == 0 {
		_ = os.Remove(a.dataPath(previousFile))
		return
	}
	b, _ = json.Marshal(left)
	_ = writeFileAtomic(a.dataPath(previousFile), b, 0o600)
}

// AcceptRetire handles a notice from the master that replaced this one.
func (a *App) AcceptRetire(n cluster.RetireNotice) error {
	if err := a.pki.CheckRetire(n); err != nil {
		return err
	}
	if n.Term <= a.Term() {
		return fmt.Errorf("term %d is not newer than this master's %d", n.Term, a.Term())
	}
	a.supersede(n.Term, "the new master")
	// The new master tells every address it knows, but its one-time code
	// is for the node it replaced. Another node that hears it asks the new
	// master for an offer of its own below.
	if n.Join != "" && n.Node == a.nodeName() {
		go a.demote(n)
		return nil
	}
	// Only dial peers that answer Reach as master (never unverified listens).
	go func() {
		for _, addr := range a.peerListenAddrs() {
			rv, ok := a.probeReach(addr)
			if !ok || rv.Role != "master" {
				continue
			}
			a.followMasterAsReplica(addr)
			if a.isMember() {
				return
			}
		}
	}()
	return nil
}

// Both the live API and the stopped-node CLI use the same manual guard.
func (a *App) waitPromoteGuard(ctx context.Context, term uint64) error {
	deadline := time.Now().Add(promoteDelayFn())
	for {
		if peer, t, racing, ok := a.competingPromote(term); ok {
			return &PromoteRefused{Peer: peer, Term: t, Racing: racing}
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil
		}
		timer := time.NewTimer(min(left, time.Second))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
