package engine

import (
	"strings"
	"testing"
)

func TestTakenPortIsAnIncidentUntilItIsBack(t *testing.T) {
	c := newClusterEnv(t, clusterCfg(clusterMonitor("m", "a"), "a"))
	c.e.PortTaken(8077, "8099")
	c.waitOpen(SystemPort, true)
	if inc, _ := c.sink.open(IncidentSystem, SystemPort); !strings.Contains(inc.Detail, "8077") || !strings.Contains(inc.Detail, "8099") || inc.Title == "" || strings.Contains(inc.Title, "sys.") {
		t.Errorf("%q: %q", inc.Title, inc.Detail)
	}
	c.e.PortTaken(0, "8077")
	c.waitOpen(SystemPort, false)
}
