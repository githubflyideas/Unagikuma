package probe

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// dockerSocket serves containers (name -> inspect JSON) on a unix socket.
func dockerSocket(t *testing.T) (string, func(name, body string)) {
	if runtime.GOOS == "windows" {
		t.Skip("Docker checks read a unix socket")
	}
	dir, err := os.MkdirTemp("", "dk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix sockets: %v", err)
	}
	var mu sync.Mutex
	containers := map[string]string{}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/containers/"), "/json")
		mu.Lock()
		body, ok := containers[name]
		mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"No such container"}`, http.StatusNotFound)
			return
		}
		w.Write([]byte(body))
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock, func(name, body string) { mu.Lock(); containers[name] = body; mu.Unlock() }
}

func ago(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339Nano) }

// health=yes: the container must define a health check and pass it.
// While it starts, a grace period (start-grace=, default 30s from the
// container's start) makes it a warning; after it, a failure.
func TestDockerStrictHealth(t *testing.T) {
	sock, set := dockerSocket(t)
	running := func(started time.Duration, health string) string {
		h := ""
		if health != "" {
			h = fmt.Sprintf(`,"Health":{"Status":%q}`, health)
		}
		return fmt.Sprintf(`{"State":{"Status":"running","Running":true,"StartedAt":%q%s}}`, ago(started), h)
	}
	check := func(name string, extra ...string) Result {
		o := map[string]string{"socket": sock, "health": "yes"}
		for i := 0; i+1 < len(extra); i += 2 {
			o[extra[i]] = extra[i+1]
		}
		return run(t, Spec{Type: "DOCKER", Target: name, Opts: o})
	}
	set("ok", running(time.Hour, "healthy"))
	if r := check("ok"); r.Vote != VoteOK || r.Degraded {
		t.Fatalf("healthy: %+v", r)
	}
	set("young", running(10*time.Second, "starting"))
	if r := check("young"); r.Vote != VoteOK || !r.Degraded || !strings.Contains(r.Detail, "starting") {
		t.Fatalf("starting at 10s: %+v", r)
	}
	set("stuck", running(60*time.Second, "starting"))
	if r := check("stuck"); r.Vote != VoteFail || r.Reason != ReasonAssertFailed || !strings.Contains(r.Detail, "still starting") {
		t.Fatalf("starting at 60s: %+v", r)
	}
	if r := check("stuck", "start-grace", "2m"); r.Vote != VoteOK || !r.Degraded {
		t.Fatalf("starting at 60s, grace 2m: %+v", r)
	}
	set("sick", running(time.Hour, "unhealthy"))
	want(t, check("sick"), VoteFail, ReasonAssertFailed)
	set("plain", running(time.Hour, ""))
	want(t, check("plain"), VoteAbstain, ReasonNoData)
	// Without health=yes, a container with no health check that runs is up.
	if r := run(t, Spec{Type: "DOCKER", Target: "plain", Opts: map[string]string{"socket": sock}}); r.Vote != VoteOK {
		t.Fatalf("plain without health=yes: %+v", r)
	}
	for _, bad := range []map[string]string{
		{"health": "maybe"},
		{"health": "yes", "start-grace": "-1s"},
		{"health": "yes", "start-grace": "2h"},
		{"start-grace": "30s"}, // grace without health=yes
	} {
		if err := Validate(Spec{Type: "DOCKER", Target: "x", Opts: bad}); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

// job=yes: a one-shot container must finish with exit code 0 within
// max-runtime=, not killed for memory. A container that is gone (removed
// after it ran) is unknown, not down.
func TestDockerJob(t *testing.T) {
	sock, set := dockerSocket(t)
	exited := func(code int, oom bool, ran time.Duration) string {
		return fmt.Sprintf(`{"State":{"Status":"exited","Running":false,"ExitCode":%d,"OOMKilled":%v,"StartedAt":%q,"FinishedAt":%q}}`,
			code, oom, ago(ran+time.Minute), ago(time.Minute))
	}
	check := func(name string) Result {
		return run(t, Spec{Type: "DOCKER", Target: name, Opts: map[string]string{"socket": sock, "job": "yes", "max-runtime": "60s"}})
	}
	set("done", exited(0, false, 20*time.Second))
	if r := check("done"); r.Vote != VoteOK || !strings.Contains(r.Detail, "exit code 0") {
		t.Fatalf("exit 0: %+v", r)
	}
	set("failed", exited(1, false, 20*time.Second))
	if r := check("failed"); r.Vote != VoteFail || !strings.Contains(r.Detail, "exit code 1") {
		t.Fatalf("exit 1: %+v", r)
	}
	set("oom", exited(137, true, 20*time.Second))
	if r := check("oom"); r.Vote != VoteFail || !strings.Contains(r.Detail, "memory") {
		t.Fatalf("OOM: %+v", r)
	}
	set("slow", exited(0, false, 90*time.Second))
	if r := check("slow"); r.Vote != VoteFail || !strings.Contains(r.Detail, "60s") {
		t.Fatalf("ran 90s: %+v", r)
	}
	set("busy", fmt.Sprintf(`{"State":{"Status":"running","Running":true,"StartedAt":%q}}`, ago(30*time.Second)))
	if r := check("busy"); r.Vote != VoteOK || !strings.Contains(r.Detail, "running") {
		t.Fatalf("running 30s: %+v", r)
	}
	set("hung", fmt.Sprintf(`{"State":{"Status":"running","Running":true,"StartedAt":%q}}`, ago(90*time.Second)))
	if r := check("hung"); r.Vote != VoteFail || !strings.Contains(r.Detail, "still running") {
		t.Fatalf("running 90s: %+v", r)
	}
	want(t, check("removed"), VoteAbstain, ReasonNoData)
	set("new", `{"State":{"Status":"created","Running":false,"StartedAt":"0001-01-01T00:00:00Z"}}`)
	want(t, check("new"), VoteAbstain, ReasonNoData)
	// Not a job: a container that is gone fails, as before.
	want(t, run(t, Spec{Type: "DOCKER", Target: "removed", Opts: map[string]string{"socket": sock}}), VoteFail, ReasonAssertFailed)
	for _, bad := range []map[string]string{
		{"job": "yes", "max-runtime": "0s"},
		{"job": "yes", "max-runtime": "25h"},
		{"max-runtime": "60s"},
		{"job": "yes", "health": "yes"},
	} {
		if err := Validate(Spec{Type: "DOCKER", Target: "x", Opts: bad}); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
