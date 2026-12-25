package engine

import (
	"strings"
	"testing"
	"time"
)

// A node that is connected, in step and yet missing a part of the
// configuration is reported once it has been so for a while, and the report
// ends when it reads all of it.
func TestNodeThatCannotReadTheConfigurationIsReported(t *testing.T) {
	c := newClusterEnv(t, clusterCfg(clusterMonitor("m", "a"), "a"))
	miss := NodeStatus{Node: "a", Online: true, Since: time.Now(), Unsupported: []string{"bus", "orders"}}
	c.e.NodeState(miss)
	time.Sleep(700 * time.Millisecond) // several ticks
	if _, open := c.sink.open(IncidentSystem, nodePartialKey("a")); open {
		t.Fatal("a node that is just being upgraded was reported at once")
	}
	c.age(t, "a", 2*time.Minute)
	c.waitOpen(nodePartialKey("a"), true)
	inc, _ := c.sink.open(IncidentSystem, nodePartialKey("a"))
	if !strings.Contains(inc.Detail, "bus, orders") || !strings.Contains(inc.Detail, "2") || !strings.Contains(inc.Title, "a") {
		t.Errorf("%q: %q", inc.Title, inc.Detail)
	}
	miss.Unsupported = nil
	c.e.NodeState(miss)
	c.waitOpen(nodePartialKey("a"), false)
}

func TestNodeThatRefusesTheConfigurationIsReported(t *testing.T) {
	c := newClusterEnv(t, clusterCfg(clusterMonitor("m", "a"), "a"))
	c.e.NodeState(NodeStatus{Node: "a", Online: true, Since: time.Now(), Refused: "the file needs a newer unagikuma"})
	time.Sleep(300 * time.Millisecond)
	c.age(t, "a", 2*time.Minute)
	c.waitOpen(nodePartialKey("a"), true)
	if inc, _ := c.sink.open(IncidentSystem, nodePartialKey("a")); !strings.Contains(inc.Detail, "needs a newer") {
		t.Error(inc.Detail)
	}
}

// Hundreds of names do not make a message of hundreds of names.
func TestNodePartialNamesAFew(t *testing.T) {
	c := newClusterEnv(t, clusterCfg(clusterMonitor("m", "a"), "a"))
	var l []string
	for range 100 {
		l = append(l, strings.Repeat("n", 60))
	}
	c.e.NodeState(NodeStatus{Node: "a", Online: true, Since: time.Now(), Unsupported: l})
	time.Sleep(300 * time.Millisecond)
	c.age(t, "a", 2*time.Minute)
	c.waitOpen(nodePartialKey("a"), true)
	if inc, _ := c.sink.open(IncidentSystem, nodePartialKey("a")); len(inc.Detail) > 1000 || !strings.Contains(inc.Detail, "100") {
		t.Error(len(inc.Detail), inc.Detail)
	}
}

// age makes a node have missed a part of the configuration for d.
func (c *clusterEnv) age(t *testing.T, node string, d time.Duration) {
	t.Helper()
	ok := false
	c.e.do(func() {
		if nr := c.e.nodes[node]; nr != nil && !nr.partialSince.IsZero() {
			nr.partialSince, ok = nr.partialSince.Add(-d), true
		}
	})
	if !ok {
		t.Fatal("the node is not known to miss anything")
	}
}

// A node in contact that could never use a configuration (no room to unpack
// it) is not called unreachable: the message says what is wrong with it.
func TestNodeWithoutAConfigurationIsNotCalledUnreachable(t *testing.T) {
	cfg := clusterCfg(clusterMonitor("m", "a"), "a")
	cfg.Nodes[0].Timeout = time.Second
	c := newClusterEnv(t, cfg)
	c.e.NodeState(NodeStatus{Node: "a", Online: false, Since: time.Now(), LastSeen: time.Now(), Refused: "not enough disk space"})
	time.Sleep(1500 * time.Millisecond)
	if _, open := c.sink.open(IncidentSystem, nodeOfflineKey("a")); open {
		t.Fatal("reported as unreachable")
	}
	c.age(t, "a", 2*time.Minute)
	c.waitOpen(nodePartialKey("a"), true)
	// Out of contact, it is.
	c.e.NodeState(NodeStatus{Node: "a", Online: false, Since: time.Now(), LastSeen: time.Now().Add(-time.Hour), Refused: "not enough disk space"})
	c.waitOpen(nodeOfflineKey("a"), true)
}
