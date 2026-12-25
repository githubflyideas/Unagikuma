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

// The overview names the master of a cluster on every machine, and does not
// call a member that; a machine on its own is no master.
func TestOverviewNamesTheMaster(t *testing.T) {
	masters := func(e *env) string {
		var ov struct {
			Paths []struct {
				Name         string
				Self, Master bool
			}
		}
		if c := e.do("GET", "/api/v1/overview", nil, &ov); c != 200 {
			t.Fatalf("%d", c)
		}
		out := ""
		for _, p := range ov.Paths {
			if p.Master {
				out += p.Name + " "
			}
			if p.Self {
				out += "(self " + p.Name + ") "
			}
		}
		return out
	}
	master := tlsEnv(t, testBind+fastLogin)
	if got := masters(master); got != "(self unagikuma) " {
		t.Errorf("alone: %q", got)
	}
	var jc struct{ Code string }
	if master.do("POST", "/api/v1/cluster/join_codes", map[string]any{}, &jc) != 200 {
		t.Fatal("join code")
	}
	b := tlsEnv(t, "$FILE revision=2026102801 interval=1s\n"+fastLogin)
	if c := b.do("POST", "/api/v1/cluster/join", map[string]any{"code": jc.Code, "node": "bj"}, nil); c != 200 {
		t.Fatalf("join: %d", c)
	}
	if got := masters(master); got != "unagikuma (self unagikuma) " {
		t.Errorf("on the master: %q", got)
	}
	waitUntil(t, func() bool { return masters(b) == "(self bj) unagikuma " })
}
