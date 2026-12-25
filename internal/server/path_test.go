package server

import (
	"testing"
	"time"
)

// The diagram of the way to a target shows the gateway only for a target
// reached through it, not for this machine itself or a neighbour.
func TestPathLeavesOutTheGatewayForNeighbours(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	for name, target := range map[string]string{"near": "127.0.0.1:9100", "far": "203.0.113.9:80"} {
		if c := e.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": name, "type": "TCP", "target": target, "interval": "1s"}}, nil); c != 200 {
			t.Fatalf("%s: %d", name, c)
		}
		var d struct {
			Row  struct{ Status string }
			Path map[string]any
		}
		waitUntil(t, func() bool {
			return e.do("GET", "/api/v1/monitors/"+name, nil, &d) == 200 && d.Row.Status == "ok"
		})
		if _, ok := d.Path["gateway"]; ok != (name == "far") {
			t.Errorf("%s: path %v", name, d.Path)
		}
	}
}

// The latency graph is told the window that was asked for, so that it shows
// all of it and not only the part that has data.
func TestLatencySaysItsWindow(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	var d struct{ From, To time.Time }
	if c := e.do("GET", "/api/v1/monitors/web/latency?range=6h", nil, &d); c != 200 {
		t.Fatalf("%d", c)
	}
	if got := d.To.Sub(d.From); got != 6*time.Hour || time.Since(d.To) > time.Minute {
		t.Errorf("%v to %v", d.From, d.To)
	}
}
