//go:build !windows

package probe

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Performance data keeps its unit: the number is the metric, and the
// evidence shows it as written (42ms, 80%, 1024B, 123c). U is no value:
// no metric, and the evidence says so.
func TestExecPerfUnits(t *testing.T) {
	text, perf, fields := parsePluginOutputUnits("OK|latency=42ms space=80%;90;95;0;100 bytes=1024B total=123c temp=U 'disk use'=1.5GB\nmore|late=0.5s")
	if text != "OK" {
		t.Fatalf("text %q", text)
	}
	want := map[string]float64{"perf.latency": 42, "perf.space": 80, "perf.bytes": 1024, "perf.total": 123, "perf.disk_use": 1.5, "perf.late": 0.5}
	for k, v := range want {
		if perf[k] != v {
			t.Errorf("%s = %v, want %v", k, perf[k], v)
		}
	}
	if _, ok := perf["perf.temp"]; ok {
		t.Error("U became a number")
	}
	shown := map[string]string{}
	for _, f := range fields {
		shown[f.Name] = f.Value
	}
	for k, v := range map[string]string{"perf latency": "42 ms", "perf space": "80 %", "perf bytes": "1024 B", "perf total": "123 c (counter)",
		"perf temp": "U (no value)", "perf disk_use": "1.5 GB", "perf late": "0.5 s"} {
		if shown[k] != v {
			t.Errorf("%s shown as %q, want %q", k, shown[k], v)
		}
	}
}

// A plugin that outlives its timeout is UNKNOWN, not down and not its last
// result: it, and everything it started, is killed.
func TestExecTimeoutUnknown(t *testing.T) {
	dir := t.TempDir()
	SetPluginDirs([]string{dir})
	t.Cleanup(func() { SetPluginDirs(nil) })
	pids := filepath.Join(dir, "child.pid")
	plugin(t, dir, "check_fast", `echo "OK"; exit 0`)
	plugin(t, dir, "check_slow_ok", `sleep 4; echo "OK"; exit 0`)
	plugin(t, dir, "check_slow_err", `sleep 5; echo "CRITICAL"; exit 2`)
	plugin(t, dir, "check_silent", `sleep 30 & echo $! > `+pids+`; wait`)
	runIt := func(name string) (Result, time.Duration) {
		start := time.Now()
		r := Run(context.Background(), Spec{Name: "t", Type: "EXEC", Target: name, Timeout: time.Second})
		return r, time.Since(start)
	}
	if r, _ := runIt("check_fast"); r.Vote != VoteOK {
		t.Fatalf("fast: %+v", r)
	}
	for _, name := range []string{"check_slow_ok", "check_slow_err", "check_silent"} {
		r, took := runIt(name)
		if r.Vote != VoteAbstain || r.Reason != ReasonPluginTimeout || took > 3*time.Second {
			t.Errorf("%s: %+v after %s", name, r, took)
		}
	}
	b, err := os.ReadFile(pids)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	deadline := time.Now().Add(2 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("the plugin's child %d outlived the timeout", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// processAlive says whether pid still runs. A killed process whose parent
// has not reaped it (in a container without an init that reaps, the
// orphan stays a zombie) answers signal 0, so on Linux its state is read:
// a zombie has stopped running.
func processAlive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true // no /proc: signal 0 is all there is
	}
	// pid (comm) state ...: comm may hold spaces and parentheses.
	if i := strings.LastIndexByte(string(b), ')'); i >= 0 && i+2 < len(b) {
		return b[i+2] != 'Z'
	}
	return true
}
