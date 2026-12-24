package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/cluster"
)

const peersFile = "cluster-peers.json"

// reachKeySetting holds the cluster's reach key on the master: what the
// nodes of a cluster sign their checks of each other with. It travels to
// the nodes on their authenticated sessions, and with the state to a
// standby, which keeps it when it takes over.
const reachKeySetting = "cluster_reach_key"

// ReachKey is the reach key this node holds: the master's own (made when
// there is none), or the one the master gave a member. Nil when a member
// has not received it yet.
func (a *App) ReachKey() []byte {
	if a.isMember() {
		a.am.mu.Lock()
		ag := a.am.agent
		a.am.mu.Unlock()
		if ag == nil {
			return nil
		}
		return ag.ReachKey()
	}
	return a.masterReachKey()
}

// rememberReachKey keeps the key a member was given, so that the same key
// is the cluster's when this node takes over as master (or restarts).
func (a *App) rememberReachKey(k []byte) {
	if a.store == nil || len(k) != cluster.ReachKeySize {
		return
	}
	a.reachMu.Lock()
	defer a.reachMu.Unlock()
	if v, _ := a.store.Setting(reachKeySetting); v == hex.EncodeToString(k) {
		return
	}
	if err := a.store.SetSetting(reachKeySetting, hex.EncodeToString(k)); err != nil {
		a.log.Warn("could not keep the cluster's reach key", "err", err)
	}
}

func (a *App) masterReachKey() []byte {
	if a.store == nil {
		return nil
	}
	a.reachMu.Lock()
	defer a.reachMu.Unlock()
	if v, err := a.store.Setting(reachKeySetting); err == nil && v != "" {
		if k, err := hex.DecodeString(v); err == nil && len(k) == cluster.ReachKeySize {
			return k
		}
	}
	k := make([]byte, cluster.ReachKeySize)
	if _, err := rand.Read(k); err != nil {
		return nil
	}
	if err := a.store.SetSetting(reachKeySetting, hex.EncodeToString(k)); err != nil {
		return nil
	}
	return k
}

// reachHeader proves to a peer that this node belongs to the cluster
// ("" when it holds no key yet: the peer then answers no view).
func (a *App) reachHeader() string { return a.reachHeaderAt(nil) }

// reachHeaderAt signs for the time at, a peer's own clock when it is not
// ours (nil: this node's own).
func (a *App) reachHeaderAt(at *time.Time) string {
	key := a.ReachKey()
	if len(key) == 0 {
		return ""
	}
	if at == nil {
		n := a.now()
		at = &n
	}
	return cluster.SignReach(key, a.nodeName(), *at)
}

// FullReachView is what this node answers on ReachPath: name, reach, term
// and role, so peers can detect a concurrent promote.
func (a *App) FullReachView() cluster.ReachView {
	node, reach := a.ReachView()
	v := cluster.ReachView{Node: node, Reach: reach, Promoting: a.promoting.Load()}
	if a.isMember() {
		v.Role = "replica"
		a.am.mu.Lock()
		ag := a.am.agent
		a.am.mu.Unlock()
		if ag != nil {
			v.Term = ag.Term()
		}
		return v
	}
	if a.SupersededBy() != nil {
		return v
	}
	v.Role, v.Term = "master", a.Term()
	return v
}

// watchForeignMasters looks at peer Reach answers for another master. A
// higher term (or the same term with a lexicographically smaller name)
// wins: this server steps down. Equal-or-foreign masters also raise a
// CRITICAL "two masters" notice so the split is not silent. The lower
// term never auto-promotes; it steps down via supersede and then requests
// a rejoin offer so it can follow the winner as a replica without restart.
func (a *App) watchForeignMasters() {
	if a.isMember() || a.SupersededBy() != nil {
		return
	}
	self := a.nodeName()
	myTerm := a.Term()
	// A node that answers but refuses this master's proof may be a second
	// master; its answer cannot be trusted either way, so this master does
	// not step down for it, but says so until it is verified again.
	var unverified []string
	defer func() { a.engine.PeerUnverified(unverified) }()
	for _, addr := range a.peerListenAddrs() {
		rv, st := a.probeReachState(addr)
		if st == reachRefused {
			unverified = append(unverified, addr)
			continue
		}
		if st != reachOK || rv.Role != "master" || rv.Node == "" || rv.Node == self {
			continue
		}
		switch {
		case rv.Term > myTerm:
			a.log.Warn("another master has a higher term; stepping down", "peer", rv.Node, "term", rv.Term, "addr", addr)
			a.engine.TwoMasters(rv.Node, rv.Term)
			a.supersede(rv.Term, rv.Node)
			a.tryFollowAfterSupersede(addr)
			return
		case rv.Term == myTerm && rv.Node < self:
			a.log.Warn("another master has the same term and wins the name tie-break; stepping down", "peer", rv.Node, "term", rv.Term, "addr", addr)
			a.engine.TwoMasters(rv.Node, rv.Term)
			// Bump past the tie so agents prefer the winner once it is the only master.
			a.supersede(rv.Term+1, rv.Node)
			a.tryFollowAfterSupersede(addr)
			return
		case rv.Term == myTerm && rv.Node > self:
			a.engine.TwoMasters(rv.Node, rv.Term)
		}
	}
}

// peerListenAddrs lists places other nodes of this cluster may be listening:
// NODE standby= URLs, the previous-master list left by a promote, the
// membership master address list, live agent peer checks, the master's
// remembered agent listens, and cluster-peers.json persisted across restarts.
func (a *App) peerListenAddrs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return
		}
		if seen[u.Host] {
			return
		}
		seen[u.Host] = true
		out = append(out, u.Host)
	}
	if c := a.applied.Load(); c != nil {
		self := c.MName
		for _, n := range c.Nodes {
			if n.Name == self {
				continue
			}
			add(n.Standby)
		}
	}
	if b, err := os.ReadFile(a.dataPath(previousFile)); err == nil {
		var prev []string
		if json.Unmarshal(b, &prev) == nil {
			for _, s := range prev {
				add(s)
			}
		}
	}
	if b, err := os.ReadFile(a.dataPath(peersFile)); err == nil {
		var addrs []string
		if json.Unmarshal(b, &addrs) == nil {
			for _, s := range addrs {
				add(s)
			}
		}
	}
	a.am.mu.Lock()
	ag, member := a.am.agent, a.am.member
	a.am.mu.Unlock()
	if member != nil {
		add(member.Server)
		for _, s := range member.Servers {
			add(s)
		}
	}
	if ag != nil {
		for _, v := range ag.Peers() {
			add(v.Addr)
		}
	}
	if a.master != nil {
		for _, l := range a.master.PeerListens() {
			add(l)
		}
	}
	return out
}

// reachState says how a look at a peer ended.
type reachState int

const (
	reachDown    reachState = iota // no answer: down, unreachable, or not a cluster node
	reachOK                        // answered with its view
	reachRefused                   // answered, but did not accept this node's proof
)

// refusedProof is a peer's 401: it is there, and it did not take the proof.
type refusedProof struct{ peerTime time.Time }

func (e *refusedProof) Error() string { return "reach: the peer did not accept this node's proof" }

func (a *App) probeReach(addr string) (cluster.ReachView, bool) {
	rv, st := a.probeReachState(addr)
	return rv, st == reachOK
}

// probeReachState is probeReach that also tells a peer that is not there
// from one that is there and refuses the proof (another key, a clock far
// off that it could not be corrected for, a version that signs otherwise).
// The second is not "no master": the caller decides what to do about it.
func (a *App) probeReachState(addr string) (cluster.ReachView, reachState) {
	pins, expected := a.peerTrust(addr)
	hdr := a.reachHeader()
	try := func(tc *tls.Config) (cluster.ReachView, error) {
		rv, err := reach(addr, tc, hdr)
		var ref *refusedProof
		if errors.As(err, &ref) && !ref.peerTime.IsZero() {
			// the peer's clock differs: sign once for its time
			rv, err = reach(addr, tc, a.reachHeaderAt(&ref.peerTime))
		}
		return rv, err
	}
	rv, err := try(cluster.PinnedPeerTLSConfig(pins...))
	var refused *refusedProof
	if err != nil && a.pki != nil && answered(err) && !errors.As(err, &refused) {
		// The peer's own identity may be unknown here (lost, never saved,
		// or saved under another address). A master that took over this
		// cluster holds its CA and proves it on the agent name, so the
		// cluster CA alone recognises it. Only a peer that answered is
		// asked again: one that is down or hangs would cost a second
		// timeout on every look, and a promote waits for those. One that
		// was recognised and refused the proof has answered: asking it
		// again under another authority could only fail at TLS and hide
		// the refusal.
		rv, err = try(cluster.PinnedTLSConfig(a.pki.Fingerprint()))
	}
	if err != nil {
		var ref *refusedProof
		if errors.As(err, &ref) {
			return cluster.ReachView{}, reachRefused
		}
		return cluster.ReachView{}, reachDown
	}
	if expected != "" && rv.Node != expected {
		return cluster.ReachView{}, reachDown
	}
	return rv, reachOK
}

// answered says whether a failed Reach got as far as the peer: not a
// timeout, and not a connection that could not be made (refused, no route;
// the error codes differ between systems, the dial step does not).
func answered(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var op *net.OpError
	return !errors.As(err, &op) || op.Op != "dial"
}

func reach(addr string, tc *tls.Config, header string) (cluster.ReachView, error) {
	tr := &http.Transport{Proxy: nil, TLSClientConfig: tc}
	defer tr.CloseIdleConnections()
	client := &http.Client{Timeout: 3 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+cluster.ReachPath, nil)
	if err != nil {
		return cluster.ReachView{}, err
	}
	if header != "" {
		req.Header.Set(cluster.ReachHeader, header)
	}
	resp, err := client.Do(req)
	if err != nil {
		return cluster.ReachView{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		t, _ := cluster.ReachRefusalTime(resp)
		return cluster.ReachView{}, &refusedProof{peerTime: t}
	}
	if resp.StatusCode != http.StatusOK {
		return cluster.ReachView{}, fmt.Errorf("reach: %s", resp.Status)
	}
	var rv cluster.ReachView
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&rv); err != nil {
		return cluster.ReachView{}, err
	}
	return rv, nil
}

// persistPeerListens writes known peer listen addresses so a returning
// master (or a promote restart) can Reach them after a process restart.
func (a *App) persistPeerListens() {
	a.persistPeerIdentities()
	addrs := a.peerListenAddrs()
	if len(addrs) == 0 {
		return
	}
	b, _ := json.Marshal(addrs)
	if old, _ := os.ReadFile(a.dataPath(peersFile)); bytes.Equal(old, b) {
		return
	}
	_ = writeFileAtomic(a.dataPath(peersFile), b, 0o600)
}

// competingMaster reports a reachable master whose term is >= wantTerm.
func (a *App) competingMaster(wantTerm uint64) (peer string, term uint64, ok bool) {
	peer, term, ok, _ = a.competingMasterOrUnverified(wantTerm)
	return
}

// competingMasterOrUnverified is competingMaster that, in the same single
// look at each peer (one more look would double the wait on a peer that
// hangs), also names a peer that answered but refused this node's proof:
// whether that one is a master cannot be told. A master found wins over it.
func (a *App) competingMasterOrUnverified(wantTerm uint64) (peer string, term uint64, ok bool, unverified string) {
	self := ""
	a.am.mu.Lock()
	if a.am.member != nil {
		self = a.am.member.Node
	}
	a.am.mu.Unlock()
	if self == "" {
		self = a.nodeName()
	}
	for _, addr := range a.peerListenAddrs() {
		rv, st := a.probeReachState(addr)
		if st == reachRefused && unverified == "" {
			unverified = addr
		}
		if st != reachOK || rv.Role != "master" || rv.Node == "" || rv.Node == self {
			continue
		}
		if rv.Term >= wantTerm {
			return rv.Node, rv.Term, true, ""
		}
	}
	return "", 0, false, unverified
}

// competingPromote is competingMaster that also sees members still waiting
// to take over. Two members promoted at the same moment both pass a check
// for masters, since neither has restarted yet; the higher term wins, and
// at the same term the smaller name, the tie-break masters use.
func (a *App) competingPromote(wantTerm uint64) (peer string, term uint64, racing, ok bool) {
	self := a.nodeName()
	for _, addr := range a.peerListenAddrs() {
		rv, reach := a.probeReach(addr)
		if !reach || rv.Node == "" || rv.Node == self {
			continue
		}
		if rv.Role == "master" && rv.Term >= wantTerm {
			return rv.Node, rv.Term, false, true
		}
		if p := rv.Promoting; p > wantTerm || (p == wantTerm && rv.Node < self) {
			return rv.Node, p, true, true
		}
	}
	return "", 0, false, false
}

// probeForeignMastersAtStart runs once before system notices fire for a
// returning old master: if a peer already has a newer term, step down
// immediately so this node does not briefly act as master (BUG-15 / Rule 2).
// No two_masters notice here — the node must not open system incidents or
// send master notifications before it knows it was replaced. It never
// auto-reclaims mastership; only a manual promote does.
func (a *App) probeForeignMastersAtStart() {
	if a.isMember() || a.SupersededBy() != nil {
		return
	}
	if len(a.peerListenAddrs()) == 0 {
		return
	}
	self := a.nodeName()
	myTerm := a.Term()
	for _, addr := range a.peerListenAddrs() {
		rv, ok := a.probeReach(addr)
		if !ok || rv.Role != "master" || rv.Node == "" || rv.Node == self {
			continue
		}
		if rv.Term > myTerm {
			a.log.Warn("another master has a higher term; stepping down at start", "peer", rv.Node, "term", rv.Term, "addr", addr)
			a.supersede(rv.Term, rv.Node)
			a.tryFollowAfterSupersede(addr)
			return
		}
	}
}
