package app

import (
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// Monitor options that stopped doing anything when the cluster stopped
// voting are refused, naming the option, like any option the check does not
// take.
func TestRemovedVotingOptionsAreRefused(t *testing.T) {
	const soa = "@ IN SOA master. me.example.com. ( 2026102101 1m 15s 5s 3 )\n"
	for _, opt := range []string{"quorum=2", "on-insufficient=critical", "on-node-loss=unknown", "partial-escalate=10m"} {
		_, _, ds := config.Load("monitors.conf", []byte(soa+"a IN HTTP https://example.com "+opt+"\n"),
			config.Options{ValidateMonitor: ValidateMonitor})
		found := false
		for _, d := range ds {
			if d.Severity == config.SevError && strings.Contains(d.Msg, strings.SplitN(opt, "=", 2)[0]) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s is accepted: %v", opt, ds)
		}
	}
}
