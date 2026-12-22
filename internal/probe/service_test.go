package probe

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func fakeServiceTool(t *testing.T, goos, out string, code int, err error) {
	t.Helper()
	oldExec, oldOS := serviceExec, serviceGOOS
	serviceExec = func(context.Context, string, ...string) (string, int, error) { return out, code, err }
	serviceGOOS = goos
	t.Cleanup(func() { serviceExec, serviceGOOS = oldExec, oldOS })
}

func svc(t *testing.T, name string) Result {
	t.Helper()
	return run(t, Spec{Type: "SERVICE", Target: name})
}

func TestServiceSystemd(t *testing.T) {
	fakeServiceTool(t, "linux", "active\n", 0, nil)
	want(t, svc(t, "nginx"), VoteOK, ReasonOK)
	fakeServiceTool(t, "linux", "failed\n", 3, nil)
	r := svc(t, "nginx")
	want(t, r, VoteFail, ReasonAssertFailed)
	if !strings.Contains(r.Detail, "failed") {
		t.Errorf("detail %q", r.Detail)
	}
	fakeServiceTool(t, "linux", "inactive\n", 4, nil)
	want(t, svc(t, "ghost"), VoteFail, ReasonAssertFailed)
	fakeServiceTool(t, "linux", "", 0, exec.ErrNotFound)
	want(t, svc(t, "nginx"), VoteAbstain, ReasonPlatform)
	fakeServiceTool(t, "linux", "", 0, errors.New("boom"))
	want(t, svc(t, "nginx"), VoteAbstain, ReasonInternal)
	// exit 0 with another word is not "active"
	fakeServiceTool(t, "linux", "reloading\n", 0, nil)
	want(t, svc(t, "nginx"), VoteFail, ReasonAssertFailed)
}

func TestServiceWindows(t *testing.T) {
	running := "SERVICE_NAME: Spooler\r\n        TYPE               : 110  WIN32_OWN_PROCESS\r\n        STATE              : 4  RUNNING\r\n"
	stopped := strings.Replace(running, "4  RUNNING", "1  STOPPED", 1)
	fakeServiceTool(t, "windows", running, 0, nil)
	want(t, svc(t, "Spooler"), VoteOK, ReasonOK)
	fakeServiceTool(t, "windows", stopped, 0, nil)
	want(t, svc(t, "Spooler"), VoteFail, ReasonAssertFailed)
	fakeServiceTool(t, "windows", "[SC] EnumQueryServicesStatus:OpenService FAILED 1060:\r\n\r\nThe specified service does not exist as an installed service.\r\n", 1060, nil)
	want(t, svc(t, "Nope"), VoteFail, ReasonAssertFailed)
	fakeServiceTool(t, "windows", "garbage", 2, nil)
	want(t, svc(t, "X"), VoteFail, ReasonProtoError)
}

func TestServiceLaunchd(t *testing.T) {
	fakeServiceTool(t, "darwin", "{\n\t\"Label\" = \"com.x\";\n\t\"PID\" = 412;\n}\n", 0, nil)
	want(t, svc(t, "com.x"), VoteOK, ReasonOK)
	fakeServiceTool(t, "darwin", "{\n\t\"Label\" = \"com.x\";\n\t\"LastExitStatus\" = 256;\n}\n", 0, nil)
	want(t, svc(t, "com.x"), VoteFail, ReasonAssertFailed)
	fakeServiceTool(t, "darwin", "", 113, nil)
	want(t, svc(t, "com.x"), VoteFail, ReasonAssertFailed)
	fakeServiceTool(t, "plan9", "", 0, nil)
	want(t, svc(t, "x"), VoteAbstain, ReasonPlatform)
}

// The name goes to a command line: nothing but a service name passes.
func TestServiceNameIsChecked(t *testing.T) {
	for _, bad := range []string{"", "-h", "--now", "a b", "a;b", "$(x)", "a/b", "a\nb", "`x`", "../x", strings.Repeat("a", 129)} {
		if err := Validate(Spec{Type: "SERVICE", Target: bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{"nginx", "nginx.service", "getty@tty1", "com.apple.mDNSResponder", "Spooler", "a_b-c:d"} {
		if err := Validate(Spec{Type: "SERVICE", Target: good}); err != nil {
			t.Errorf("refused %q: %v", good, err)
		}
	}
	if err := Validate(Spec{Type: "SERVICE", Target: "nginx", Opts: map[string]string{"args": "x"}}); err == nil {
		t.Error("unknown option accepted")
	}
}

func TestManual(t *testing.T) {
	want(t, run(t, Spec{Type: "MANUAL", Opts: map[string]string{"status": "up"}}), VoteOK, ReasonOK)
	r := run(t, Spec{Type: "MANUAL", Opts: map[string]string{"status": "DOWN", "message": "database move\nuntil 18:00"}})
	want(t, r, VoteFail, ReasonAssertFailed)
	if strings.Contains(r.Detail, "\n") || !strings.Contains(r.Detail, "database move") {
		t.Errorf("detail %q", r.Detail)
	}
	for _, o := range []map[string]string{{}, {"status": "maybe"}, {"status": "up", "x": "1"}} {
		if err := Validate(Spec{Type: "MANUAL", Opts: o}); err == nil {
			t.Errorf("accepted %v", o)
		}
	}
	if err := Validate(Spec{Type: "MANUAL", Target: "x", Opts: map[string]string{"status": "up"}}); err == nil {
		t.Error("target accepted")
	}
}
