package cluster

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
)

func lastState(c *clusterEnv) engine.NodeStatus { s, _ := c.sink.last(); return s }

func newPartialEnv(t *testing.T) *clusterEnv {
	t.Helper()
	p, err := LoadOrCreatePKI(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return newEnvWith(t, p, nil)
}

// A node reports the configuration it runs, not the one it was told about,
// and fetches the state by itself when the two stay apart: after a
// reconnect nobody sends it a notice.
func TestNodeRunningAnOldConfigurationAsksForTheState(t *testing.T) {
	old := stateSettle
	stateSettle = 100 * time.Millisecond
	defer func() { stateSettle = old }()
	c := newPartialEnv(t)
	c.master.SetConfigs(map[string]*AgentConfig{"bj": {Serial: 7, Hash: "a"}})
	var running atomic.Uint32
	var asked atomic.Int32
	running.Store(5)
	a, stop := c.agent(func(o *AgentOptions) {
		o.Replica = true
		o.Running = running.Load
		o.OnState = func() { asked.Add(1); running.Store(7) }
	})
	defer stop()
	waitFor(t, "the state is asked for", func() bool { return asked.Load() == 1 })
	a.PushStatus()
	waitFor(t, "the serial it runs is reported", func() bool { return lastState(c).Serial == 7 })
	c.sink.mu.Lock()
	sawOld := slices.ContainsFunc(c.sink.states, func(s engine.NodeStatus) bool { return s.Serial == 5 })
	c.sink.mu.Unlock()
	if !sawOld {
		t.Error("the node was shown in step while it ran an old configuration")
	}
	// In step: nothing is asked for again.
	c.master.SetConfigs(map[string]*AgentConfig{"bj": {Serial: 7, Hash: "b"}})
	time.Sleep(300 * time.Millisecond)
	if asked.Load() != 1 {
		t.Errorf("asked %d times", asked.Load())
	}
}

// What a node cannot read reaches the node list, and so does why it uses
// nothing of the last configuration.
func TestMasterKnowsWhatANodeCannotRead(t *testing.T) {
	c := newPartialEnv(t)
	c.master.SetConfigs(map[string]*AgentConfig{"bj": {Serial: 7, Hash: "a"}})
	refused := atomic.Value{}
	refused.Store("")
	a, stop := c.agent(func(o *AgentOptions) {
		o.Left = func() ([]string, string) { return []string{"bus"}, refused.Load().(string) }
	})
	defer stop()
	waitFor(t, "the list", func() bool { return slices.Equal(lastState(c).Unsupported, []string{"bus"}) })
	refused.Store("a later syntax")
	a.PushStatus()
	waitFor(t, "why it refuses the file", func() bool { return lastState(c).Refused == "a later syntax" })
}

// A node that is new in the list is checked at once: until its first check
// it counts as out of reach, and a whole interval of that raised an alert
// about a node that had only just joined.
func TestNewPeerIsCheckedAtOnce(t *testing.T) {
	a, err := NewAgent(AgentOptions{Server: "https://127.0.0.1:1", Node: "bj", Token: "t", Fingerprint: "sha256:" + strings.Repeat("0", 64)})
	if err != nil {
		t.Fatal(err)
	}
	kicked := func() bool {
		select {
		case <-a.peersKick:
			return true
		default:
			return false
		}
	}
	kicked()
	list := Peers{Master: "m", Nodes: []PeerAddr{{Name: "sh", Addr: "127.0.0.1:2"}}}
	a.setPeers(list)
	if !kicked() {
		t.Fatal("a new node waits for the next interval")
	}
	a.setPeers(list)
	if kicked() {
		t.Fatal("the same list is no news: the master sends it often")
	}
	list.Nodes[0].Addr = "127.0.0.1:3"
	if a.setPeers(list); !kicked() {
		t.Fatal("a node that moved waits for the next interval")
	}
}
