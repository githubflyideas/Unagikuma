package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// DOCKER checks a container on the probing node through the Docker Engine
// API: it must be running and, when it has a health check, healthy. With
// health=yes it must have a health check and pass it, with a grace period
// after it starts; with job=yes it is a one-shot task that must finish
// with exit code 0 within max-runtime=.

var dockerOpts = map[string]bool{"socket": true, "health": true, "start-grace": true, "job": true, "max-runtime": true}

const (
	defaultDockerSocket = "/var/run/docker.sock"
	defaultStartGrace   = 30 * time.Second
	defaultMaxRuntime   = time.Hour
)

func validateDocker(target string, o opts) error {
	if err := rejectUnknown(o, dockerOpts); err != nil {
		return err
	}
	if target == "" || strings.ContainsAny(target, "/?# ") {
		return fmt.Errorf("DOCKER target is a container name or ID")
	}
	health, err := o.boolOpt("health", false)
	if err != nil {
		return err
	}
	job, err := o.boolOpt("job", false)
	if err != nil {
		return err
	}
	if g, err := o.durOpt("start-grace", defaultStartGrace); err != nil || g > time.Hour {
		return errors.New("start-grace must be a time from 0s to 1h")
	}
	if m, err := o.durOpt("max-runtime", defaultMaxRuntime); err != nil || m < time.Second || m > 24*time.Hour {
		return errors.New("max-runtime must be a time from 1s to 24h")
	}
	switch {
	case o.has("start-grace") && !health:
		return errors.New("start-grace= goes with health=yes")
	case o.has("max-runtime") && !job:
		return errors.New("max-runtime= goes with job=yes")
	case health && job:
		return errors.New("health=yes and job=yes cannot be used together: a job is judged by how it exits")
	}
	return nil
}

type dockerState struct {
	State struct {
		Status     string
		Running    bool
		Restarting bool
		OOMKilled  bool
		ExitCode   int
		StartedAt  string
		FinishedAt string
		Health     *struct {
			Status string
			Log    []struct{ Output string }
		}
	}
	Config struct{ Image string }
}

func runDocker(ctx context.Context, s Spec) Result {
	if runtime.GOOS == "windows" {
		return abstain(ReasonPlatform, "Docker checks need the Docker socket of a Linux or macOS node")
	}
	o := opts(s.Opts)
	if o.on(NoLocal) {
		return abstain(ReasonConfig, "%v", errLocal)
	}
	sock := o.str("socket", defaultDockerSocket)
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}
	defer tr.CloseIdleConnections()
	start := time.Now()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/"+url.PathEscape(s.Target)+"/json", nil)
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOENT):
			return abstain(ReasonPlatform, "no Docker socket at %s on this node", sock)
		case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EACCES):
			return abstain(ReasonPrivilege, "no permission to read %s (add the user to the docker group)", sock)
		}
		return abstain(ReasonPlatform, "Docker API: %v", rootErr(err))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	r := Result{Latency: time.Since(start), Evidence: &Evidence{Peer: sock}}
	r.Metrics = map[string]float64{"latency_ms": ms(r.Latency)}
	job := o.on("job")
	if resp.StatusCode == http.StatusNotFound {
		if job { // removed after it ran (docker run --rm): how it ended is not known
			return noData(r, "no container named %s: removed, so how the job ended is not known", s.Target)
		}
		return failKeep(r, ReasonAssertFailed, "no container named %s", s.Target)
	}
	if resp.StatusCode != http.StatusOK {
		return failKeep(r, ReasonProtoError, "Docker API answered HTTP %d", resp.StatusCode)
	}
	var st dockerState
	if err := json.Unmarshal(body, &st); err != nil {
		return failKeep(r, ReasonProtoError, "Docker API: %v", err)
	}
	if job {
		return dockerJob(r, st, o)
	}
	switch {
	case st.State.Restarting:
		return failKeep(r, ReasonAssertFailed, "container is restarting (last exit code %d)", st.State.ExitCode)
	case !st.State.Running:
		return failKeep(r, ReasonAssertFailed, "container is %s (exit code %d)", st.State.Status, st.State.ExitCode)
	}
	strict := o.on("health")
	if st.State.Health == nil && strict {
		return noData(r, "container running, but it has no health check (health=yes)")
	}
	if h := st.State.Health; h != nil {
		switch h.Status {
		case "unhealthy":
			last := ""
			if n := len(h.Log); n > 0 {
				last = ": " + strings.TrimSpace(h.Log[n-1].Output)
			}
			return failKeep(r, ReasonAssertFailed, "container is unhealthy%s", oneLine(last))
		case "starting":
			r.Vote, r.Reason, r.Detail = VoteOK, ReasonOK, "container running, health check starting"
			if !strict {
				return r
			}
			grace, _ := o.durOpt("start-grace", defaultStartGrace)
			up, ok := dockerSince(st.State.StartedAt)
			if !ok {
				return noData(r, "health check starting, and the container's start time is not known")
			}
			if up > grace {
				return failKeep(r, ReasonAssertFailed, "health check still starting %s after the container started (start-grace=%s)", dockerDur(up), dockerDur(grace))
			}
			r.Degraded = true
			r.Detail = fmt.Sprintf("container running, health check starting (%s of start-grace=%s)", dockerDur(up), dockerDur(grace))
			return r
		}
	}
	r.Vote, r.Reason = VoteOK, ReasonOK
	r.Detail = "container running"
	if st.State.Health != nil {
		r.Detail = "container running and healthy"
	}
	if st.Config.Image != "" {
		r.Detail += " (" + st.Config.Image + ")"
	}
	return r
}

// dockerSince is how long ago a Docker time was; false when it is unset.
func dockerSince(at string) (time.Duration, bool) {
	t, ok := dockerTime(at)
	if !ok {
		return 0, false
	}
	return max(time.Since(t), 0), true
}

// dockerTime reads a Docker time; the zero time ("0001-01-01T00:00:00Z")
// means never.
func dockerTime(at string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil || t.Year() < 2000 {
		return time.Time{}, false
	}
	return t, true
}

// dockerJob judges a one-shot container: running within max-runtime= is
// fine, and once it has exited it must have exited 0, not been killed for
// memory, and not have run longer than max-runtime=.
func dockerJob(r Result, st dockerState, o opts) Result {
	limit, _ := o.durOpt("max-runtime", defaultMaxRuntime)
	s := st.State
	started, hasStart := dockerTime(s.StartedAt)
	switch {
	case s.Running || s.Restarting:
		if !hasStart {
			return noData(r, "job running, and its start time is not known")
		}
		ran := max(time.Since(started), 0)
		if ran > limit {
			return failKeep(r, ReasonAssertFailed, "job still running after %s (max-runtime=%s)", dockerDur(ran), dockerDur(limit))
		}
		r.Vote, r.Reason, r.Detail = VoteOK, ReasonOK, fmt.Sprintf("job running for %s (max-runtime=%s)", dockerDur(ran), dockerDur(limit))
		return r
	case !hasStart:
		return noData(r, "job not started yet (container is %s)", s.Status)
	}
	finished, hasEnd := dockerTime(s.FinishedAt)
	switch {
	case s.OOMKilled:
		return failKeep(r, ReasonAssertFailed, "job killed for running out of memory (exit code %d)", s.ExitCode)
	case s.ExitCode != 0:
		return failKeep(r, ReasonAssertFailed, "job ended with exit code %d", s.ExitCode)
	case !hasEnd:
		return noData(r, "job exited, and when is not known")
	}
	ran := max(finished.Sub(started), 0)
	if ran > limit {
		return failKeep(r, ReasonAssertFailed, "job ended with exit code 0, but ran %s (max-runtime=%s)", dockerDur(ran), dockerDur(limit))
	}
	r.Vote, r.Reason = VoteOK, ReasonOK
	r.Detail = fmt.Sprintf("job ended with exit code 0 at %s, after %s", finished.UTC().Format(time.RFC3339), dockerDur(ran))
	return r
}

// dockerDur writes a time in seconds below an hour ("90s"), else as Go does.
func dockerDur(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%ds", int64(d.Round(time.Second)/time.Second))
	}
	return d.Round(time.Second).String()
}
