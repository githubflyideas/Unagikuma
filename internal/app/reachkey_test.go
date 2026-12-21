package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/cluster"
)

// The master has one reach key, made once, kept with its state.
func TestMasterReachKeyIsMadeOnceAndKept(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	k1 := a.ReachKey()
	if len(k1) != cluster.ReachKeySize {
		t.Fatalf("key of %d bytes", len(k1))
	}
	if k2 := a.ReachKey(); string(k1) != string(k2) {
		t.Fatal("the key changed between two looks")
	}
	if v, _ := a.Store().Setting(reachKeySetting); v == "" {
		t.Fatal("the key is not kept in the store, a standby would not get it")
	}
}

// What this node asks of a peer proves it belongs to the cluster: a peer
// that answers members only gives it its view, and one that does not
// check anything is not told the key.
func TestProbeReachIsSigned(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	var seen string
	srv := trustedReachServer(t, a, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get(cluster.ReachHeader)
		cluster.ServeReach(w, r, a.ReachKey(), a.now, func() cluster.ReachView {
			return cluster.ReachView{Node: "peer", Role: "replica"}
		})
	}))
	defer srv.Close()
	_ = os.WriteFile(a.dataPath(peersFile), mustJSON([]string{srv.Listener.Addr().String()}), 0o644)
	rv, ok := a.probeReach(srv.Listener.Addr().String())
	if !ok || rv.Node != "peer" {
		t.Fatalf("a member's check was not answered: %+v %v", rv, ok)
	}
	if _, valid := cluster.VerifyReach(a.ReachKey(), seen, a.now()); !valid {
		t.Fatalf("the check carried %q", seen)
	}
}

// A member keeps the cluster's key it was given. When it takes over it is
// the master with the same key, so a restarted old master, which still
// signs with the key it made, is understood by the new one and finds it.
func TestPromotedMemberKeepsTheClustersReachKey(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	given := make([]byte, cluster.ReachKeySize)
	for i := range given {
		given[i] = byte(i + 1)
	}
	a.rememberReachKey(given)
	if got := a.masterReachKey(); string(got) != string(given) {
		t.Fatal("the master made a new key instead of keeping the cluster's")
	}
	// A short or empty key is not taken.
	a.rememberReachKey([]byte("short"))
	a.rememberReachKey(nil)
	if got := a.masterReachKey(); string(got) != string(given) {
		t.Fatal("a bad key replaced the cluster's")
	}
}

// A peer whose clock is minutes off still answers: the refusal it gets says
// the peer's time, and the check is signed again for it once.
func TestProbeReachSurvivesAClockDifference(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	ahead := func() time.Time { return a.now().Add(15 * time.Minute) }
	srv := trustedReachServer(t, a, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cluster.ServeReach(w, r, a.ReachKey(), ahead, func() cluster.ReachView {
			return cluster.ReachView{Node: "peer", Role: "master", Term: 4}
		})
	}))
	defer srv.Close()
	rv, ok := a.probeReach(srv.Listener.Addr().String())
	if !ok || rv.Role != "master" {
		t.Fatalf("a master whose clock is 15 minutes ahead was not seen: %+v %v", rv, ok)
	}
}

// A peer that answers but does not accept this node's proof (another key,
// an older version) is not "offline": a promote must not go ahead as if no
// master could be there.
func TestPeerThatRefusesTheProofIsNotTakenForOffline(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	other := []byte("another-key-another-key-another!!")
	srv := trustedReachServer(t, a, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cluster.ServeReach(w, r, other, a.now, func() cluster.ReachView {
			return cluster.ReachView{Node: "peer", Role: "master", Term: 9}
		})
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	_ = os.WriteFile(a.dataPath(peersFile), mustJSON([]string{addr}), 0o644)
	if _, st := a.probeReachState(addr); st != reachRefused {
		t.Fatalf("a peer that answered 401 reads as %v", st)
	}
	if _, _, ok, got := a.competingMasterOrUnverified(1); ok || got != addr {
		t.Fatalf("the peer that refused the proof: %q %v", got, ok)
	}
	srv.Close()
	if _, st := a.probeReachState(addr); st != reachDown {
		t.Fatalf("a closed peer reads as %v", st)
	}
	if _, _, _, got := a.competingMasterOrUnverified(1); got != "" {
		t.Fatal("a peer that is down is called unverified")
	}
}

// A peer known by its own identity (not this node's cluster CA) that
// answers 401 has refused the proof. The second look with the cluster CA
// fails at TLS there, and must not turn that answer into "down": a
// standby cut off from the cluster would otherwise take a live master's
// place.
func TestRefusalIsKeptWhenTheCARetryFails(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	peer, err := cluster.LoadOrCreatePKI(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	other := []byte("another-key-another-key-another!!")
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cluster.ServeReach(w, r, other, a.now, func() cluster.ReachView {
			return cluster.ReachView{Node: "peer", Role: "master", Term: 9}
		})
	}))
	srv.TLS = peer.TLSConfig(nil)
	srv.StartTLS()
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	b, _ := json.Marshal([]cluster.PeerAddr{{Name: "peer", Addr: addr, Fingerprint: peer.Fingerprint()}})
	if err := os.WriteFile(a.dataPath(peerIdentityFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, st := a.probeReachState(addr); st != reachRefused {
		t.Fatalf("a peer of its own identity that answered 401 reads as %v, want refused", st)
	}
}

// A master that finds a cluster node answering but refusing its proof
// (another cluster key) cannot tell whether that node is a second master.
// It does not step down on an answer it cannot verify, but the split is
// not silent: a system incident says so, and resolves once the node is
// verified again.
func TestMasterReportsAPeerItCannotVerify(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	key := []byte("another-key-another-key-another!!")
	var verified bool
	srv := trustedReachServer(t, a, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := key
		if verified {
			k = a.ReachKey()
		}
		cluster.ServeReach(w, r, k, a.now, func() cluster.ReachView {
			return cluster.ReachView{Node: "peer", Role: "replica", Term: 0}
		})
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	_ = os.WriteFile(a.dataPath(peersFile), mustJSON([]string{addr}), 0o644)
	isOpen := func() bool {
		incs, _ := a.Store().OpenIncidents()
		for _, inc := range incs {
			if strings.Contains(inc.Title, "cannot be verified") && inc.State.Open() {
				return true
			}
		}
		return false
	}
	// Incidents reach the database through the write batcher.
	open := func(want bool) bool {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if isOpen() == want {
				return want
			}
		}
		return !want
	}
	a.watchForeignMasters()
	if a.SupersededBy() != nil {
		t.Fatal("the master stepped down on an answer it could not verify")
	}
	if !open(true) {
		t.Fatal("no incident for a peer that refuses the proof")
	}
	verified = true
	a.watchForeignMasters()
	if open(false) {
		t.Fatal("the incident stayed open once the peer was verified")
	}
}
