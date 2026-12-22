package cluster

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var reachKey = []byte("0123456789abcdef0123456789abcdef")

func TestReachSignatureIsChecked(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	good := SignReach(reachKey, "north", now)
	if node, ok := VerifyReach(reachKey, good, now); !ok || node != "north" {
		t.Fatalf("good signature: %q %v", node, ok)
	}
	// A little clock difference between nodes is fine.
	if _, ok := VerifyReach(reachKey, good, now.Add(90*time.Second)); !ok {
		t.Error("a signature 90s old was refused")
	}
	if _, ok := VerifyReach(reachKey, good, now.Add(-90*time.Second)); !ok {
		t.Error("a signature 90s from the future was refused")
	}
	for name, h := range map[string]string{
		"empty":         "",
		"no key":        "garbage",
		"other key":     SignReach([]byte("another-key-another-key-another!!"), "north", now),
		"stale":         SignReach(reachKey, "north", now.Add(-10*time.Minute)),
		"future":        SignReach(reachKey, "north", now.Add(10*time.Minute)),
		"node swapped":  strings.Replace(good, "north", "south", 1),
		"mac cut":       good[:len(good)-4],
		"very long":     strings.Repeat("a", 10000),
		"fields":        "v1;north;x;y",
		"time swapped":  strings.Replace(good, ";1800000000;", ";1800000001;", 1),
		"no mac":        "v1;north;1800000000;",
		"too many semi": good + ";extra",
	} {
		if node, ok := VerifyReach(reachKey, h, now); ok {
			t.Errorf("%s: accepted as %q", name, node)
		}
	}
	if _, ok := VerifyReach(nil, good, now); ok {
		t.Error("accepted with no key at all")
	}
}

func TestServeReachAnswersOnlyMembers(t *testing.T) {
	view := func() ReachView {
		return ReachView{Node: "a", Role: "master", Term: 3, Reach: map[string]bool{"b": true}}
	}
	do := func(key []byte, header string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", ReachPath, nil)
		if header != "" {
			r.Header.Set(ReachHeader, header)
		}
		w := httptest.NewRecorder()
		ServeReach(w, r, key, time.Now, view)
		return w
	}
	if w := do(reachKey, ""); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), `"master"`) {
		t.Errorf("no signature: %d %s", w.Code, w.Body)
	}
	if w := do(reachKey, SignReach([]byte("another-key-another-key-another!!"), "x", time.Now())); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong key: %d", w.Code)
	}
	if w := do(nil, SignReach(reachKey, "x", time.Now())); w.Code != http.StatusUnauthorized {
		t.Errorf("a node that does not know the key yet: %d", w.Code)
	}
	if w := do(reachKey, SignReach(reachKey, "x", time.Now())); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"master"`) {
		t.Errorf("a member: %d %s", w.Code, w.Body)
	}
}

// The master gives the reach key to a node on its session, so the node
// can prove it belongs when it checks the others.
func TestAgentGetsTheReachKeyFromTheMaster(t *testing.T) {
	c := newEnvWith(t, mustPKI(t), func(mo *MasterOptions) {
		mo.ReachKey = func() []byte { return reachKey }
	})
	c.master.SetConfigs(agentConfig(1))
	a, _ := c.agent(nil)
	waitFor(t, "the reach key", func() bool { return string(a.ReachKey()) == string(reachKey) })
}

func mustPKI(t *testing.T) *PKI {
	t.Helper()
	p, err := LoadOrCreatePKI(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A member whose clock differs by more than the window is refused, but a
// genuine one is told the verifier's time so it can sign for it; a stranger
// is told nothing, however it signs.
func TestReachRefusalOfASkewedMemberSaysTheTime(t *testing.T) {
	view := func() ReachView { return ReachView{Node: "a", Role: "master"} }
	now := time.Now()
	do := func(key []byte, header string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", ReachPath, nil)
		r.Header.Set(ReachHeader, header)
		w := httptest.NewRecorder()
		ServeReach(w, r, key, func() time.Time { return now }, view)
		return w
	}
	w := do(reachKey, SignReach(reachKey, "x", now.Add(-10*time.Minute)))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("a skewed member: %d", w.Code)
	}
	tm, ok := ReachRefusalTime(w.Result())
	if !ok || tm.Unix() != now.Unix() {
		t.Fatalf("the refusal said %v %v, want %v", tm, ok, now)
	}
	w = do(reachKey, SignReach([]byte("another-key-another-key-another!!"), "x", now.Add(-10*time.Minute)))
	if _, ok := ReachRefusalTime(w.Result()); ok || w.Code != http.StatusUnauthorized {
		t.Fatal("a stranger was told the time")
	}
	w = do(reachKey, SignReach([]byte("another-key-another-key-another!!"), "x", now))
	if _, ok := ReachRefusalTime(w.Result()); ok {
		t.Fatal("a wrong key was told the time")
	}
}
