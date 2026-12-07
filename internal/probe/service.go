package probe

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

// SERVICE asks this machine's service manager whether a service runs
// (systemd, the Windows service control manager or launchd). It only reads
// the state and never starts or stops anything. The name is checked before
// it reaches a command line, and no shell is involved.

var serviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@._:-]{0,127}$`)

var serviceOpts = map[string]bool{"address": true}

func validateService(target string, o opts) error {
	if err := rejectUnknown(o, serviceOpts); err != nil {
		return err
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
	c.Stdout = &out
	err := c.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.String(), ee.ExitCode(), nil
	}
	return out.String(), 0, err
}

// serviceGOOS is the operating system the check runs on (for tests).
var serviceGOOS = runtime.GOOS

func runService(ctx context.Context, s Spec) Result {
	name := s.Target
	var res Result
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
		state = state[:32]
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
