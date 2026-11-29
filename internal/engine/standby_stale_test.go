package engine

import (
	"testing"
	"time"
)

func ageS(s int64) *int64 { return &s }

// A connected standby whose copy of the master's state is older than
// cluster.standby-stale is reported, and the report ends when the copy is
// current again. A node that is not a standby is never judged this way.
func TestStaleStandbyIsReported(t *testing.T) {
	cfg := clusterCfg(clusterMonitor("m", "a"), "a")
	cfg.Nodes[0].Standby = true
	c := newClusterEnv(t, cfg)

	c.e.NodeState(NodeStatus{Node: "a", Online: true, Since: time.Now(), StateAgeS: ageS(20 * 60)})
	c.waitOpen(standbyStaleKey("a"), true)

	c.e.NodeState(NodeStatus{Node: "a", Online: true, Since: time.Now(), StateAgeS: ageS(60)})
	c.waitOpen(standbyStaleKey("a"), false)
}

func TestStandbyWithNoCopyIsReportedAfterTheLimit(t *testing.T) {
	cfg := clusterCfg(clusterMonitor("m", "a"), "a")
	cfg.Nodes[0].Standby = true
	c := newClusterEnv(t, cfg)
	// Connected for longer than the limit and never reported a copy.
	c.e.NodeState(NodeStatus{Node: "a", Online: true, Since: time.Now().Add(-time.Hour), StateAgeS: ageS(-1)})
	c.waitOpen(standbyStaleKey("a"), true)
}

// A standby on an older release does not report the age of its copy: it is
// not reported as stale for that, or a rolling upgrade would raise it.
func TestStandbyThatDoesNotReportIsNotJudged(t *testing.T) {
	cfg := clusterCfg(clusterMonitor("m", "a"), "a")
	cfg.Nodes[0].Standby = true
	c := newClusterEnv(t, cfg)
	c.e.NodeState(NodeStatus{Node: "a", Online: true, Since: time.Now().Add(-time.Hour)})
	time.Sleep(700 * time.Millisecond)
	if _, open := c.sink.open(IncidentSystem, standbyStaleKey("a")); open {
		t.Fatal("a standby that does not report its copy's age was reported")
	}
}

func TestOrdinaryNodeIsNotJudgedByItsCopy(t *testing.T) {
	c := newClusterEnv(t, clusterCfg(clusterMonitor("m", "a"), "a"))
	c.e.NodeState(NodeStatus{Node: "a", Online: true, Since: time.Now(), StateAgeS: ageS(3 * 3600)})
	time.Sleep(700 * time.Millisecond) // several ticks
	if _, open := c.sink.open(IncidentSystem, standbyStaleKey("a")); open {
		t.Fatal("a node that is not a standby was reported")
	}
}

// An offline standby is the offline incident's business, not this one's.
func TestOfflineStandbyIsNotAlsoStale(t *testing.T) {
	cfg := clusterCfg(clusterMonitor("m", "a"), "a")
	cfg.Nodes[0].Standby = true
	c := newClusterEnv(t, cfg)
	c.e.NodeState(NodeStatus{Node: "a", Online: false, Since: time.Now().Add(-time.Hour), StateAgeS: ageS(3 * 3600)})
	time.Sleep(700 * time.Millisecond)
	if _, open := c.sink.open(IncidentSystem, standbyStaleKey("a")); open {
		t.Fatal("an offline standby was reported as stale")
	}
}
