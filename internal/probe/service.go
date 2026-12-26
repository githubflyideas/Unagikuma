package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/clip"
)

// SERVICE asks this machine's service manager whether a service runs
// (systemd, the Windows service control manager or launchd). It only reads
// the state and never starts or stops anything. The name is checked before
// it reaches a command line, and no shell is involved.

var serviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@._:-]{0,127}$`)

var serviceOpts = map[string]bool{"address": true, "manager": true}

func validateService(target string, o opts) error {
	if err := rejectUnknown(o, serviceOpts); err != nil {
		return err
	}
	if o.has("manager") {
		if m := o.str("manager", ""); m != "pm2" && m != "system" {
			return errors.New("manager is system (the operating system's service manager) or pm2")
		}
	}
	if !serviceName.MatchString(target) {
		return errors.New("SERVICE target is a service name: letters, digits and @ . _ : -, up to 128")
	}
	return nil
}

// serviceExec runs the service manager's tool (a variable for tests).
var serviceExec = func(ctx context.Context, name string, args ...string) (string, int, error) {
	var out bytes.Buffer
	c := exec.CommandContext(ctx, name, args...)
	cw := &capWriter{w: &out, n: serviceMaxOut}
	c.Stdout = cw
	err := c.Run()
	if err == nil && cw.over {
		return "", 0, errors.New("the tool printed more than 1 MiB")
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.String(), ee.ExitCode(), nil
	}
	return out.String(), 0, err
}

// serviceGOOS is the operating system the check runs on (for tests).
var serviceGOOS = runtime.GOOS

// serviceMaxOut caps what a service tool may print.
const serviceMaxOut = 1 << 20

// capWriter keeps the first n bytes and discards the rest (reporting them
// as written so the program is not blocked on its pipe).
type capWriter struct {
	w    *bytes.Buffer
	n    int
	over bool
}

func (c *capWriter) Write(p []byte) (int, error) {
	if room := c.n - c.w.Len(); room < len(p) {
		c.over = true
		if room > 0 {
			c.w.Write(p[:room])
		}
		return len(p), nil
	}
	c.w.Write(p)
	return len(p), nil
}

func runService(ctx context.Context, s Spec) Result {
	name := s.Target
	var res Result
	if s.Opts["manager"] == "pm2" {
		return pm2State(ctx, name)
	}
	switch serviceGOOS {
	case "linux":
		res = systemdState(ctx, name)
	case "windows":
		res = scmState(ctx, name)
	case "darwin":
		res = launchdState(ctx, name)
	default:
		return abstain(ReasonPlatform, "SERVICE is not supported on %s", serviceGOOS)
	}
	return res
}

func serviceMissing(tool string, err error) Result {
	if errors.Is(err, exec.ErrNotFound) {
		return abstain(ReasonPlatform, "%s is not installed on this machine", tool)
	}
	return abstain(ReasonInternal, "%s: %v", tool, err)
}

func systemdState(ctx context.Context, name string) Result {
	out, code, err := serviceExec(ctx, "systemctl", "is-active", name)
	if err != nil {
		if ctx.Err() != nil {
			return fail(ReasonTimeout, "systemctl did not answer in time")
		}
		return serviceMissing("systemctl", err)
	}
	state := strings.TrimSpace(out)
	if i := strings.IndexByte(state, '\n'); i >= 0 {
		state = state[:i]
	}
	if len(state) > 32 {
		state = clip.Bytes(state, 32)
	}
	switch {
	case code == 0 && state == "active":
		return ok("service %s is active", name)
	case code == 4 || state == "":
		return fail(ReasonAssertFailed, "service %s does not exist", name)
	default:
		return fail(ReasonAssertFailed, "service %s is %s", name, oneLine(state))
	}
}

var scmStateRe = regexp.MustCompile(`(?m)^\s*STATE\s*:\s*\d+\s+(\w+)`)

func scmState(ctx context.Context, name string) Result {
	out, code, err := serviceExec(ctx, "sc.exe", "query", name)
	if err != nil {
		if ctx.Err() != nil {
			return fail(ReasonTimeout, "sc did not answer in time")
		}
		return serviceMissing("sc.exe", err)
	}
	m := scmStateRe.FindStringSubmatch(out)
	switch {
	case m == nil && code == 1060, m == nil && strings.Contains(out, "1060"):
		return fail(ReasonAssertFailed, "service %s does not exist", name)
	case m == nil:
		return fail(ReasonProtoError, "sc gave no state for %s (exit %d)", name, code)
	case m[1] == "RUNNING":
		return ok("service %s is running", name)
	}
	return fail(ReasonAssertFailed, "service %s is %s", name, strings.ToLower(m[1]))
}

var launchdPID = regexp.MustCompile(`"PID"\s*=\s*\d+;`)

func launchdState(ctx context.Context, name string) Result {
	out, code, err := serviceExec(ctx, "launchctl", "list", name)
	if err != nil {
		if ctx.Err() != nil {
			return fail(ReasonTimeout, "launchctl did not answer in time")
		}
		return serviceMissing("launchctl", err)
	}
	switch {
	case code != 0:
		return fail(ReasonAssertFailed, "service %s is not loaded", name)
	case launchdPID.MatchString(out):
		return ok("service %s is running", name)
	}
	return fail(ReasonAssertFailed, "service %s is loaded but not running", name)
}

// ---- MANUAL: a status an operator holds by hand ----

var manualOpts = map[string]bool{"status": true, "message": true}

func validateManual(target string, o opts) error {
	if target != "" {
		return errors.New("MANUAL has no target")
	}
	if err := rejectUnknown(o, manualOpts); err != nil {
		return err
	}
	if v := strings.ToLower(o.str("status", "")); v != "up" && v != "down" {
		return errors.New("MANUAL needs status=up or status=down")
	}
	return nil
}

func runManual(_ context.Context, s Spec) Result {
	o := opts(s.Opts)
	msg := oneLine(o.str("message", ""))
	if strings.EqualFold(o.str("status", ""), "down") {
		if msg == "" {
			msg = "set to down by hand"
		}
		return fail(ReasonAssertFailed, "%s", msg)
	}
	if msg == "" {
		msg = "set to up by hand"
	}
	return ok("%s", msg)
}

// ---- PM2 ----

// pm2State reads the process list PM2 prints for `pm2 jlist` and judges
// every instance that carries the name.
func pm2State(ctx context.Context, name string) Result {
	out, code, err := serviceExec(ctx, "pm2", "jlist")
	if err != nil {
		if ctx.Err() != nil {
			return fail(ReasonTimeout, "pm2 did not answer in time")
		}
		return serviceMissing("pm2", err)
	}
	if code != 0 {
		return fail(ReasonProtoError, "pm2 exited with %d", code)
	}
	// PM2 may print notices before the list; the list is the first line
	// that starts with "[{" or is "[]".
	i, off := -1, 0
	for _, ln := range strings.SplitAfter(out, "\n") {
		if t := strings.TrimSpace(ln); strings.HasPrefix(t, "[{") || t == "[]" {
			i = off
			break
		}
		off += len(ln)
	}
	if i < 0 {
		return fail(ReasonProtoError, "pm2 gave no process list")
	}
	var list []struct {
		Name string `json:"name"`
		Env  struct {
			Status string `json:"status"`
		} `json:"pm2_env"`
	}
	dec := json.NewDecoder(strings.NewReader(out[i:]))
	if err := dec.Decode(&list); err != nil {
		return fail(ReasonProtoError, "pm2 gave a process list that cannot be read")
	}
	var n, up int
	var bad string
	for _, p := range list {
		if p.Name != name {
			continue
		}
		n++
		if p.Env.Status == "online" {
			up++
		} else if bad == "" {
			bad = p.Env.Status
		}
	}
	switch {
	case n == 0:
		return fail(ReasonAssertFailed, "pm2 has no process %s", name)
	case up < n:
		if len(bad) > 32 {
			bad = clip.Bytes(bad, 32)
		}
		return fail(ReasonAssertFailed, "pm2 process %s: %d of %d instances online (%s)", name, up, n, oneLine(bad))
	}
	return ok("pm2 process %s is online (%d instance%s)", name, n, map[bool]string{true: "", false: "s"}[n == 1])
}
