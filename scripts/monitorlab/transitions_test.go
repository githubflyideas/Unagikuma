package monitorlab

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

// TestCycleProbes keeps the same spec and listener for all three readings.
// Only the data source changes. No saved monitors or external connections.
func TestCycleProbes(t *testing.T) {
	if os.Getenv("UK_LAB_LOOPBACK") != "1" {
		t.Skip("set UK_LAB_LOOPBACK=1 for local listeners")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-B", "cycle_fixtures.py")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); cancel(); cmd.Wait() }()
	reader := bufio.NewReader(out)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID, Target, Text, Reason, Field string
		Exact                           *float64
		Counter                         bool
	}
	if err = json.Unmarshal(line, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 192 {
		t.Fatal("missing cycle cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			host := c.Target
			if u, e := url.Parse(host); e == nil && u.Scheme == "http" {
				host = u.Host
			}
			if ip, _, e := net.SplitHostPort(host); e != nil || ip != "127.0.0.1" {
				t.Fatal("loopback only")
			}
			_, cfg, ds := config.Load("cycle", []byte(c.Text), config.Options{ValidateMonitor: app.ValidateMonitor})
			if config.HasErrors(ds) {
				t.Fatal(ds)
			}
			sp, e := app.ProbeSpec(cfg.FindMonitor("qa-case"), nil)
			if e != nil {
				t.Fatal(e)
			}
			sp.Target, sp.Timeout = c.Target, 2*time.Second
			for _, phase := range []string{"normal", "fault", "recovered"} {
				if _, err := fmt.Fprintln(in, c.ID, phase); err != nil {
					t.Fatal(err)
				}
				if msg, err := reader.ReadString('\n'); err != nil || msg != "ready\n" {
					t.Fatal("fixture stopped", err)
				}
				r := probe.Run(ctx, sp)
				bad := phase == "fault"
				if c.Reason == "value_breach" {
					// Sensor thresholds are judged after probe.Run by the engine.
					want, level := 30.0, valuerule.OK
					if bad {
						want, level = 45, valuerule.Crit
					}
					rules, e := valuerule.ParseWith(func(k string) string { return sp.Opts[k] }, probe.ValueUnit(sp), nil)
					if e != nil {
						t.Fatal(e)
					}
					tr := valuerule.Tracker{Rules: rules}
					if r.Vote != probe.VoteOK || r.Metrics["value"] != want || tr.Observe(time.Now(), r.Metrics).Level != level {
						t.Fatal(phase, r.Vote, r.Reason, r.Metrics)
					}
					continue
				}
				if bad {
					if c.ID == "SNMP.port.state" && (r.Metrics["if.oper"] != 2 || r.Metrics["if.admin"] != 1) {
						t.Fatal(phase, r.Metrics)
					}
					if r.Vote != probe.VoteFail || r.Reason != c.Reason {
						t.Fatal(phase, r.Vote, r.Reason, r.Detail)
					}
					continue
				}
				if r.Vote != probe.VoteOK || r.Degraded {
					t.Fatal(phase, r.Vote, r.Reason, r.Detail)
				}
				if c.Exact != nil && r.Metrics["value"] != *c.Exact {
					t.Fatal(phase, "wrong value", r.Metrics)
				}
				if c.Field != "" && (r.Metrics["app."+c.Field] != *c.Exact || (r.Metrics["value.counter"] == 1) != c.Counter) {
					t.Fatal(phase, "wrong field", r.Metrics)
				}
				if c.ID == "SNMP.port.state" && (r.Metrics["if.oper"] != 1 || r.Metrics["if.admin"] != 1) {
					t.Fatal(phase, r.Metrics)
				}
			}
		})
	}
}
