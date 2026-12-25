package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// End to end: a service flaps until the notifications of its incident are
// used up and then stays down. The last message must not be "recovered".
func TestFlapThenDownReachesTheReader(t *testing.T) {
	d := newMachines(t, []MonitorSpec{svcOn("a", "10.0.0.1:80")}, func(cfg *Config, tun map[string]string) {
		p := DefaultNotifyPolicy(cfg.Tunables)
		p.Max, p.Repeat, p.ReopenWindow = 2, time.Hour, 12*time.Second // held back failures are told after 6 s
		cfg.Policies = map[string]PolicySpec{"default": {Name: "default", Chain: []string{"c"}, Notify: p}}
	})
	kinds := func() (out []string) {
		for _, m := range d.messages() {
			out = append(out, m.Kind)
		}
		return out
	}
	is := func(want ...string) func() bool {
		return func() bool { return strings.Join(kinds(), " ") == strings.Join(want, " ") }
	}
	for _, step := range []struct {
		reason string
		want   []string
	}{
		{probe.ReasonConnRefused, []string{"PROBLEM"}},
		{"", []string{"PROBLEM", "RECOVERY"}},
		{probe.ReasonConnRefused, []string{"PROBLEM", "RECOVERY", "REOPEN"}},
		{"", []string{"PROBLEM", "RECOVERY", "REOPEN", "RECOVERY"}},
	} {
		d.set(step.reason, "a")
		d.until(strings.Join(step.want, " "), is(step.want...))
	}
	d.set(probe.ReasonConnRefused, "a")
	d.until("told again that it is down", is("PROBLEM", "RECOVERY", "REOPEN", "RECOVERY", "REOPEN"))
	last := d.messages()[4]
	if want := i18n.T("en", "msg.down_again"); !strings.Contains(last.Body, want) {
		t.Errorf("the message does not say why: %q", last.Body)
	}
	time.Sleep(3 * time.Second)
	if n := len(d.messages()); n != 5 {
		t.Errorf("told %d times: %v", n, kinds())
	}
}
