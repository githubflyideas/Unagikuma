package monitorlab

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// Never use a user-supplied target in these tests.
func TestLoopback(t *testing.T) {
	if os.Getenv("UK_LAB_LOOPBACK") != "1" {
		t.Skip("set UK_LAB_LOOPBACK=1 for ephemeral local listeners")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-B", "fixtures.py")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	line, err := bufio.NewReader(out).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var targets map[string]struct{ Target string }
	if err = json.Unmarshal(line, &targets); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command("python3", "-B", "cases.py").Output()
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		ID, Text, Slot, Mode string
		Exact                *float64
		Expect               struct {
			Vote, Reason, Field string
			Counter             bool
		}
	}
	if err = json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, v := range vectors {
		target, ok := targets[v.Slot]
		if !ok || v.Mode != "probe" {
			continue
		}
		t.Run(v.ID, func(t *testing.T) {
			host := target.Target
			if u, _ := url.Parse(host); u != nil && u.Scheme == "http" {
				host = u.Host
			}
			if h, _, e := net.SplitHostPort(host); e != nil || h != "127.0.0.1" {
				t.Fatal("not loopback")
			}
			_, cfg, ds := config.Load("fixture", []byte(v.Text), config.Options{ValidateMonitor: app.ValidateMonitor})
			if config.HasErrors(ds) {
				t.Fatal(ds)
			}
			sp, e := app.ProbeSpec(cfg.FindMonitor("qa-case"), nil)
			if e != nil {
				t.Fatal(e)
			}
			sp.Target = target.Target
			sp.Timeout = 2 * time.Second
			got := probe.Run(ctx, sp)
			if string(got.Vote) != v.Expect.Vote || v.Expect.Reason != "" && got.Reason != v.Expect.Reason {
				t.Fatalf("unexpected result: %s %s %s", got.Vote, got.Reason, got.Detail)
			}
			if v.Exact != nil {
				if x, ok := got.Metrics["value"]; !ok || x != *v.Exact {
					t.Fatalf("expected %v, got %v", *v.Exact, got.Metrics)
				}
				if v.Expect.Field != "" && ((got.Metrics["value.counter"] == 1) != v.Expect.Counter || got.Metrics["app."+v.Expect.Field] != *v.Exact) {
					t.Fatal("field or counter mismatch", got.Metrics)
				}
			}
			seen++
		})
	}
	if seen < 100 {
		t.Fatalf("only %d fixture checks", seen)
	}
}

func TestLocalStates(t *testing.T) {
	if os.Getenv("UK_LAB_LOOPBACK") != "1" {
		t.Skip("opt in to run the bundled exit-code plugin")
	}
	dirs := probe.PluginDirs()
	probe.SetPluginDirs([]string{"."})
	defer probe.SetPluginDirs(dirs)
	for _, v := range []struct {
		kind, target, key, arg, vote, reason string
		degraded                             bool
	}{
		{"MANUAL", "", "status", "up", "ok", "ok", false},
		{"MANUAL", "", "status", "down", "fail", "assert_failed", false},
		{"EXEC", "check_lab", "args", "0", "ok", "ok", false},
		{"EXEC", "check_lab", "args", "1", "ok", "plugin_warning", true},
		{"EXEC", "check_lab", "args", "2", "fail", "plugin_critical", false},
		{"EXEC", "check_lab", "args", "3", "abstain", "plugin_unknown", false},
	} {
		t.Run(v.kind+"."+v.arg, func(t *testing.T) {
			r := probe.Run(context.Background(), probe.Spec{Type: v.kind, Target: v.target, Opts: map[string]string{v.key: v.arg}, Timeout: 3 * time.Second})
			if string(r.Vote) != v.vote || r.Reason != v.reason || r.Degraded != v.degraded {
				t.Fatalf("got %s %s %v %s", r.Vote, r.Reason, r.Degraded, r.Detail)
			}
		})
	}
}
