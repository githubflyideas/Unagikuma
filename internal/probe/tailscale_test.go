package probe

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func ts(t *testing.T, target string, o map[string]string) Result {
	t.Helper()
	return run(t, Spec{Type: "TAILSCALE", Target: target, Opts: o})
}

func TestTailscalePing(t *testing.T) {
	var gotArgs []string
	old := serviceExec
	t.Cleanup(func() { serviceExec = old })
	serviceExec = func(_ context.Context, name string, args ...string) (string, int, error) {
		gotArgs = append([]string{name}, args...)
		return "pong from nas (100.64.0.7) via DERP(fra) in 31ms\n", 0, nil
	}
	r := ts(t, "nas", nil)
	want(t, r, VoteOK, ReasonOK)
	if r.Metrics["tailscale.latency_ms"] != 31 {
		t.Errorf("latency %v", r.Metrics)
	}
	if !strings.Contains(r.Detail, "DERP(fra)") {
		t.Errorf("path missing: %q", r.Detail)
	}
	// The command line is fixed: no shell, the host is the last word after --, a bounded count and timeout.
	if gotArgs[0] != "tailscale" || gotArgs[1] != "ping" || gotArgs[len(gotArgs)-2] != "--" || gotArgs[len(gotArgs)-1] != "nas" {
		t.Errorf("args %v", gotArgs)
	}
	j := strings.Join(gotArgs, " ")
	if !strings.Contains(j, "--c=1") || !strings.Contains(j, "--until-direct=false") || !strings.Contains(j, "--timeout=") {
		t.Errorf("unbounded: %v", gotArgs)
	}
	ts(t, "nas", map[string]string{"count": "3"})
	if !strings.Contains(strings.Join(gotArgs, " "), "--c=3") {
		t.Errorf("count: %v", gotArgs)
	}
}

func TestTailscaleFailures(t *testing.T) {
	old := serviceExec
	t.Cleanup(func() { serviceExec = old })
	for name, c := range map[string]struct {
		out  string
		code int
		err  error
	}{
		"no reply":     {"no reply\n", 1, nil},
		"no pong":      {"hello\n", 0, nil},
		"not running":  {"", 1, nil},
		"lying number": {"pong from x (1.2.3.4) via DERP(a) in 99999999999999999999ms\n", 0, nil},
	} {
		serviceExec = func(context.Context, string, ...string) (string, int, error) { return c.out, c.code, c.err }
		if r := ts(t, "nas", nil); r.Vote != VoteFail {
			t.Errorf("%s: %+v", name, r)
		}
	}
	serviceExec = func(context.Context, string, ...string) (string, int, error) { return "", 0, exec.ErrNotFound }
	want(t, ts(t, "nas", nil), VoteAbstain, ReasonPlatform)
}

func TestTailscaleSettings(t *testing.T) {
	bad := []Spec{
		{Type: "TAILSCALE", Target: "-h"},
		{Type: "TAILSCALE", Target: "--auth-key=x"},
		{Type: "TAILSCALE", Target: "a b"},
		{Type: "TAILSCALE", Target: "a;b"},
		{Type: "TAILSCALE", Target: ""},
		{Type: "TAILSCALE", Target: "nas", Opts: map[string]string{"count": "0"}},
		{Type: "TAILSCALE", Target: "nas", Opts: map[string]string{"count": "6"}},
		{Type: "TAILSCALE", Target: "nas", Opts: map[string]string{"count": "x"}},
		{Type: "TAILSCALE", Target: "nas", Opts: map[string]string{"bogus": "1"}},
	}
	for _, s := range bad {
		if err := Validate(s); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
	for _, tg := range []string{"nas", "nas.tail1234.ts.net", "100.64.0.7", "fd7a:115c:a1e0::1"} {
		if err := Validate(Spec{Type: "TAILSCALE", Target: tg}); err != nil {
			t.Errorf("%s: %v", tg, err)
		}
	}
}
