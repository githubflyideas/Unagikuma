package app

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/store"
)

func TestRejoinOfferUsesAdvertiseURLForUnspecifiedListen(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Options{DataDir: dir, Listen: ":8077", Probe: (&fakeProbes{}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	a.savePromoted(promoted{Self: "b", OldMaster: "a", Term: 2, Base: store.Snapshot{Serial: 1, SHA256: "x"}})
	// Ensure NODE a exists so prevSite works via OldMaster.
	n := cluster.RetireNotice{Term: 2, At: time.Now()}
	a.rejoinOffer(&n)
	if n.Join == "" || n.Node != "a" {
		t.Fatalf("expected join offer for a, got join=%q node=%q", n.Join, n.Node)
	}
	info, err := cluster.DecodeJoin(n.Join)
	if err != nil {
		t.Fatal(err)
	}
	if info.Server == "" || info.Server == "https://:8077" || info.Server == "https://0.0.0.0:8077" {
		t.Fatalf("bad server in join: %q", info.Server)
	}
}

func TestIssueRejoinOfferRequiresKnownNode(t *testing.T) {
	dir := t.TempDir()
	cfg := `@ IN SOA t. admin.localhost. ( 1 1m 15s 5s 3 )
a IN NODE "A"
`
	if err := os.WriteFile(filepath.Join(dir, "monitors.conf"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{DataDir: dir, Listen: "127.0.0.1:18077", Probe: (&fakeProbes{}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	a.savePromoted(promoted{Self: a.Config().Config.MName, OldMaster: "a", Term: 2})
	n, err := a.IssueRejoinOffer("a")
	if err != nil || n.Join == "" || n.Node != "a" {
		t.Fatalf("offer %v %+v", err, n)
	}
	if _, err := a.IssueRejoinOffer("nosuch"); err == nil {
		t.Fatal("expected reject")
	}
}

func TestSignAndCheckRejoin(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Options{DataDir: dir, Probe: (&fakeProbes{}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	req, err := a.PKI().SignRejoin("a", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.PKI().CheckRejoin(req); err != nil {
		t.Fatal(err)
	}
	req.At = time.Now().Add(-10 * time.Minute)
	if err := a.PKI().CheckRejoin(req); err == nil {
		t.Fatal("stale must fail")
	}
}

func TestRejoinNonceRejectsReplay(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Options{DataDir: dir, Listen: "127.0.0.1:18077", Probe: (&fakeProbes{}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	req, err := a.PKI().SignRejoin("a", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.PKI().CheckRejoin(req); err != nil {
		t.Fatal(err)
	}
	if !a.ConsumeRejoinNonce(req) {
		t.Fatal("first consume")
	}
	if a.ConsumeRejoinNonce(req) {
		t.Fatal("replay must fail")
	}
}

func TestIssueRejoinOfferRequiresAuthority(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Options{DataDir: dir, Listen: "127.0.0.1:18078", Probe: (&fakeProbes{}).run})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	a.supersede(9, "other")
	if _, err := a.IssueRejoinOffer("x"); err == nil {
		t.Fatal("superseded master must not issue rejoin offers")
	}
}

// A retire notice goes to every address the new master knows, but its
// one-time code is for one node. A replaced master with another name does
// not spend its retries on that code: it asks for an offer of its own.
func TestRetireOfferForAnotherNodeIsNotUsed(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	// Unreachable master in the code: a join with it fails and would be
	// kept for retry if this node took the code as its own.
	code, _, err := a.CreateRejoinJoinCode("https://127.0.0.1:1", "node-b")
	if err != nil {
		t.Fatal(err)
	}
	n, err := a.pki.RetireNotice(a.Term()+1, a.now())
	if err != nil {
		t.Fatal(err)
	}
	n.Join, n.Node = code, "node-b"
	if a.nodeName() == "node-b" {
		t.Fatal("test config names this node node-b")
	}
	if err := a.AcceptRetire(n); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(a.dataPath(pendingRejoinFile)); err == nil {
		t.Fatal("this node kept another node's one-time code to retry with")
	}
}

// A code the new master refuses (used, expired) is not retried.
func TestRefusedRejoinCodeIsNotRetried(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	srv := trustedReachServer(t, a, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"forbidden","message":"join code is invalid, expired or already used"}`))
	}))
	defer srv.Close()
	code, _, err := a.CreateRejoinJoinCode(srv.URL, a.nodeName())
	if err != nil {
		t.Fatal(err)
	}
	a.supersede(a.Term()+1, "the new master")
	a.demote(cluster.RetireNotice{Term: a.Term(), Join: code, Node: a.nodeName()})
	if _, err := os.Stat(a.dataPath(pendingRejoinFile)); err == nil {
		t.Fatal("a code the master refused is kept to be tried again")
	}
}
