package app

import (
	"net/http"
	"os"
	"testing"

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
