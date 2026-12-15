package monitorlab

import (
	"encoding/json"
	"os/exec"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

func TestCycleTemplates(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("requires python3")
	}
	raw, err := exec.Command(python, "-B", "-c", `from cycles import *
print(json.dumps({k:config(p['type'], p['opts'], p['target']).rstrip()+' mute=yes\n' for k,p in PLANS.items()}))`).Output()
	if err != nil {
		t.Fatal(err)
	}
	var plans map[string]string
	if err = json.Unmarshal(raw, &plans); err != nil {
		t.Fatal(err)
	}
	if len(plans) < 297 {
		t.Fatal("missing plans", len(plans))
	}
	for id, body := range plans {
		t.Run(id, func(t *testing.T) {
			_, cfg, ds := config.Load("cycles.conf", []byte(body), config.Options{ValidateMonitor: app.ValidateMonitor, ValidateTargets: app.ValidateTargets})
			if config.HasErrors(ds) {
				t.Fatal(ds)
			}
			if m := cfg.FindMonitor("qa-case"); m == nil || !m.Mute {
				t.Fatal("expected muted test record")
			}
		})
	}
}

// RFC 2863 uses octets. A ten-second delta of 125000 octets is 100000 bit/s.
// Only one direction is busy. Reset both counters before the final sample.
func TestPortRateCycles(t *testing.T) {
	for _, field := range []string{"in", "out", "util"} {
		t.Run(field, func(t *testing.T) {
			opts := map[string]string{"value": field, "crit": ">800000"}
			if field == "util" {
				opts["crit"] = ">80"
			}
			rules, err := valuerule.ParseWith(func(k string) string { return opts[k] }, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			tr := valuerule.Tracker{Rules: rules}
			for i, n := range []float64{0, 125000, 1250000, 1375000, 0, 125000} {
				in, out := n, float64(i%4)*62500
				if field == "out" {
					in, out = out, in
				}
				got := tr.Observe(time.Unix(1000+10*int64(i), 0), map[string]float64{"if.in_octets": in, "if.out_octets": out, "if.speed_bps": 1e6})
				if i == 0 || i == 4 {
					if got.Sampled || got.Level == valuerule.Crit {
						t.Fatal("spurious rate on first reading/reset", got)
					}
					continue
				}
				want, level := 100000.0, valuerule.OK
				if i == 2 {
					want, level = 900000, valuerule.Crit
				}
				if field == "util" {
					want /= 10000
				}
				if !got.Sampled || got.Value != want || got.Level != level {
					t.Fatalf("step %d: %+v", i, got)
				}
			}
		})
	}
}

func TestNumberCycles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		opts  map[string]string
		fault float64
		level valuerule.Level
	}{
		{"temperature", map[string]string{"crit": ">40"}, 45, valuerule.Crit},
		{"warning", map[string]string{"warn": ">40"}, 45, valuerule.Warn},
		{"rise", map[string]string{"change": "20%", "direction": "up"}, 60, valuerule.Warn},
		{"drop", map[string]string{"change": "20%", "direction": "down"}, 10, valuerule.Warn},
		{"either", map[string]string{"change": "20%", "direction": "both"}, 10, valuerule.Warn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules, err := valuerule.ParseWith(func(k string) string { return tc.opts[k] }, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			tr := valuerule.Tracker{Rules: rules}
			recovery := 30.0
			if tc.opts["change"] != "" {
				recovery = tc.fault
			}
			for i, v := range []float64{30, 30, tc.fault, recovery} {
				got := tr.Observe(time.Unix(1000+10*int64(i), 0), map[string]float64{"value": v})
				want := valuerule.OK
				if i == 2 {
					want = tc.level
				}
				if !got.Sampled || (i > 0 && got.Level != want) {
					t.Fatalf("step %d: %+v", i, got)
				}
			}
		})
	}
}
