package probe

import (
	"context"
	"errors"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TAILSCALE pings a node over the tailnet with the local `tailscale ping`
// (it goes through the local tailscaled, not the ordinary network). The
// command line is fixed: the node is one word after "--", the number of
// pings and the wait are bounded, and no shell is involved.

var tailscaleOpts = map[string]bool{"count": true, "address": true}

// tailscaleHost is a machine name, a tailnet DNS name or an IP address.
var tailscaleHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,253}$`)

func validateTailscale(target string, o opts) error {
	if err := rejectUnknown(o, tailscaleOpts); err != nil {
		return err
	}
	if _, err := o.intOpt("count", 1, 1, 5); err != nil {
		return err
	}
	if net.ParseIP(target) != nil && !strings.HasPrefix(target, "-") {
		return nil
	}
	if !tailscaleHost.MatchString(target) {
		return errors.New("TAILSCALE target is a node name or address: letters, digits, . _ - (no spaces, not starting with -)")
	}
	return nil
}

var tailscalePong = regexp.MustCompile(`(?m)^pong from .* via (\S+) in ([0-9]{1,9}(?:\.[0-9]+)?)(ms|s)\b`)

func runTailscale(ctx context.Context, s Spec) Result {
	count, _ := opts(s.Opts).intOpt("count", 1, 1, 5)
	wait := 10 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		wait = time.Until(dl)
	}
	switch {
	case wait > 30*time.Second:
		wait = 30 * time.Second
	case wait < time.Second:
		wait = time.Second
	}
	out, code, err := serviceExec(ctx, "tailscale", "ping",
		"--c="+strconv.Itoa(count), "--until-direct=false",
		"--timeout="+strconv.Itoa(int(wait/time.Second))+"s", "--", s.Target)
	if err != nil {
		if ctx.Err() != nil {
			return fail(ReasonTimeout, "tailscale did not answer in time")
		}
		if errors.Is(err, exec.ErrNotFound) {
			return abstain(ReasonPlatform, "tailscale is not installed on this machine")
		}
		return abstain(ReasonInternal, "tailscale: %v", err)
	}
	m := tailscalePong.FindStringSubmatch(out)
	if code != 0 || m == nil {
		if code != 0 && strings.TrimSpace(out) == "" {
			return fail(ReasonProtoError, "tailscale ping failed (is tailscaled running?)")
		}
		return fail(ReasonTimeout, "no pong from %s over the tailnet", s.Target)
	}
	v, _ := strconv.ParseFloat(m[2], 64)
	if m[3] == "s" {
		v *= 1000
	}
	res := ok("pong from %s via %s in %s%s", s.Target, oneLine(m[1]), m[2], m[3])
	res.Metrics = map[string]float64{"tailscale.latency_ms": v}
	return res
}
