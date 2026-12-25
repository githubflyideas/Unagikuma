package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/hostclock"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/observation"
	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/tunables"
)

// Services of one machine that fail together are one message. The time
// limits are a tenth of the real ones: a round every 2 s, 300 ms between
// the attempts, 1.5 s for the others of a machine to be confirmed.

type machines struct {
	t      *testing.T
	e      *Engine
	mu     sync.Mutex
	down   map[string]string // monitor → reason
	peer   map[string]string // monitor → address it reaches
	slow   map[string]time.Duration
	probes map[string]int
	sent   []notify.Message
	at     []time.Time
	refuse bool // the channel fails
}

type machinesOpt func(*Config, map[string]string)

func svcOn(name, target string) MonitorSpec {
	host, _, _ := strings.Cut(target, ":")
	return MonitorSpec{Name: name, Title: name, DefHash: "d", Policy: "default", Interval: 2 * time.Second, Retry: 300 * time.Millisecond,
		Attempts: 2, RecoverAttempts: 1, Host: host, Address: host,
		Probe: probe.Spec{Name: name, Type: "TCP", Target: target, Timeout: 800 * time.Millisecond}}
}

func newMachines(t *testing.T, mons []MonitorSpec, opts ...machinesOpt) *machines {
	t.Helper()
	return newMachinesWith(t, newMemSink(), mons, opts...)
}

func newMachinesWith(t *testing.T, sink Sink, mons []MonitorSpec, opts ...machinesOpt) *machines {
	t.Helper()
	t.Parallel()
	d := &machines{t: t, down: map[string]string{}, peer: map[string]string{}, slow: map[string]time.Duration{}, probes: map[string]int{}}
	d.e = New(Deps{Probe: d.probe, Send: d.send, Sink: sink,
		HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways:  func() ([]netscope.Gateway, error) { return nil, nil }})
	tun := map[string]string{"engine.first-round-delay": "0s", "suspend.recheck-spread": "0s", "suspend.tick": "200ms", "engine.round-grace": "0s",
		"localnet.enabled": "off", "notify.channel-rate": "6000/m", "notify.group-wait": "1500ms", "notify.backstop-max": "0"}
	cfg := Config{Location: time.UTC, Channels: map[string]ChannelSpec{"c": spec("c", "webhook"), "c2": spec("c2", "webhook")}, Monitors: mons}
	for _, o := range opts {
		o(&cfg, tun)
	}
	ts, err := tunables.New(tun)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Tunables = ts
	if cfg.Policies == nil {
		cfg.Policies = map[string]PolicySpec{"default": {Name: "default", Chain: []string{"c"}, Notify: DefaultNotifyPolicy(ts)}}
	}
	d.e.Apply(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.e.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	d.until("every service is up", func() bool {
		for _, m := range mons {
			if r, _ := d.e.Row(m.Name); r.Status != StatusOK && !m.passive() {
				return false
			}
		}
		return true
	})
	return d
}

func (d *machines) probe(ctx context.Context, s probe.Spec) probe.Result {
	d.mu.Lock()
	d.probes[s.Name]++
	reason, peer, wait := d.down[s.Name], d.peer[s.Name], d.slow[s.Name]
	d.mu.Unlock()
	if peer == "" {
		peer = s.Target
	}
	if reason == probe.ReasonTimeout {
		wait = max(wait, s.Timeout)
	}
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
	if reason != "" {
		return probe.Result{Vote: probe.VoteFail, Reason: reason, Evidence: &probe.Evidence{}}
	}
	return probe.Result{Vote: probe.VoteOK, Reason: probe.ReasonOK, Evidence: &probe.Evidence{Peer: peer}}
}

func (d *machines) send(_ context.Context, _ notify.Channel, m *notify.Message) notify.Attempt {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.refuse {
		return notify.Attempt{Error: "503", Status: 503}
	}
	d.sent, d.at = append(d.sent, *m), append(d.at, time.Now())
	return notify.Attempt{OK: true}
}

func (d *machines) set(reason string, names ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, n := range names {
		d.down[n] = reason
	}
}

func (d *machines) messages() []notify.Message {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.sent)
}

func (d *machines) until(what string, cond func() bool) {
	d.t.Helper()
	end := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(end) {
			d.t.Fatalf("timed out waiting for: %s\n%s", what, d.text())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (d *machines) text() string {
	var b strings.Builder
	for i, m := range d.messages() {
		title, body := notify.Render(&m)
		fmt.Fprintf(&b, "--- %d %s id=%s\n%s\n%s\n", i+1, m.Kind, m.GlobalIncidentID, title, body)
	}
	return b.String()
}

// only waits for n messages and for nothing more to follow.
func (d *machines) only(n int, quiet time.Duration) []notify.Message {
	d.t.Helper()
	d.until(fmt.Sprintf("%d messages", n), func() bool { return len(d.messages()) >= n })
	time.Sleep(quiet)
	if got := d.messages(); len(got) != n {
		d.t.Fatalf("%d messages, want %d\n%s", len(got), n, d.text())
	}
	return d.messages()
}

func (d *machines) states(want string, names ...string) {
	d.t.Helper()
	d.until(want, func() bool {
		for _, n := range names {
			if r, _ := d.e.Row(n); r.Status != want {
				return false
			}
		}
		return true
	})
}

func twenty(host string) (mons []MonitorSpec, names []string) {
	for i := range 20 {
		name := fmt.Sprintf("svc-%02d", i+1)
		mons = append(mons, svcOn(name, fmt.Sprintf("%s:%d", host, 8000+i)))
		names = append(names, name)
	}
	return mons, names
}

func lists(t *testing.T, m notify.Message, names ...string) {
	t.Helper()
	_, body := notify.Render(&m)
	for _, n := range names {
		if !strings.Contains(body, n) {
			t.Fatalf("%s is not in the message:\n%s", n, body)
		}
	}
}

// The acceptance check: a machine with 20 services goes away. One message
// lists all 20, and one says that all are back.
func TestMachineWithTwentyServicesIsOneMessage(t *testing.T) {
	for _, reason := range []string{probe.ReasonConnRefused, probe.ReasonTimeout} {
		t.Run(reason, func(t *testing.T) {
			mons, names := twenty("10.0.0.5")
			d := newMachines(t, mons)
			d.set(reason, names...)
			got := d.only(1, 3*time.Second)
			if got[0].Kind != "PROBLEM" || got[0].GlobalIncidentID == "" {
				t.Fatalf("%+v", got[0])
			}
			lists(t, got[0], names...)
			if title, _ := notify.Render(&got[0]); !strings.Contains(title, "10.0.0.5") || !strings.Contains(title, "20") {
				t.Fatalf("title %q", title)
			}
			d.set("", names...)
			got = d.only(2, 3*time.Second)
			if got[1].Kind != "RECOVERY" || got[1].GlobalIncidentID != got[0].GlobalIncidentID {
				t.Fatalf("the end must close the same problem:\n%s", d.text())
			}
			lists(t, got[1], names...)
		})
	}
}

// A machine that goes away again soon after it came back is one message
// again, and its end is one: the checks are 20 s apart, so its services
// know of each other only by being asked.
func TestMachineDownAgainIsOneMessage(t *testing.T) {
	names := []string{"dns", "http", "tcp"}
	var mons []MonitorSpec
	for i, n := range names {
		m := svcOn(n, fmt.Sprintf("10.0.0.5:%d", 80+i))
		m.Interval = 20 * time.Second
		mons = append(mons, m)
	}
	d := newMachines(t, mons, func(_ *Config, tun map[string]string) { tun["probe.check-now-rate"] = "1s" })
	// One of them is due and sees it first; the others only when asked.
	turn := func(reason, first string) {
		d.set(reason, names...)
		if err := d.e.CheckNow(first); err != nil {
			t.Fatal(err)
		}
	}
	for i, step := range []struct{ reason, first, kind string }{
		{probe.ReasonConnRefused, "http", "PROBLEM"}, {"", "tcp", "RECOVERY"},
		{probe.ReasonConnRefused, "tcp", "REOPEN"}, {"", "dns", "RECOVERY"},
	} {
		turn(step.reason, step.first)
		got := d.only(i+1, 2*time.Second)
		if got[i].Kind != step.kind || got[i].Group == nil {
			t.Fatalf("message %d:\n%s", i+1, d.text())
		}
		lists(t, got[i], names...)
	}
}

// A service told alone, and the rest of its machine after it: the message
// about the machine takes it in, and the end is one message.
func TestMachineTakesInTheServiceToldBefore(t *testing.T) {
	names := []string{"dns", "http", "tcp"}
	var mons []MonitorSpec
	for i, n := range names {
		mons = append(mons, svcOn(n, fmt.Sprintf("10.0.0.5:%d", 80+i)))
	}
	d := newMachines(t, mons)
	d.set(probe.ReasonConnRefused, "tcp")
	if got := d.only(1, 2*time.Second); got[0].Monitor != "tcp" || got[0].Group != nil {
		t.Fatalf("the one service:\n%s", d.text())
	}
	d.set(probe.ReasonConnRefused, "dns", "http")
	got := d.only(2, 2*time.Second)
	lists(t, got[1], names...)
	d.set("", names...)
	got = d.only(3, 3*time.Second)
	if got[2].Kind != "RECOVERY" || got[2].Group == nil || got[2].GlobalIncidentID != got[1].GlobalIncidentID {
		t.Fatalf("the end:\n%s", d.text())
	}
	lists(t, got[2], names...)
}

// One service failing on a machine whose others are fine is told at once:
// nobody waits for the rest of the machine.
func TestOneServiceOfAMachineIsNotDelayed(t *testing.T) {
	mons, _ := twenty("10.0.0.5")
	d := newMachines(t, mons, func(_ *Config, tun map[string]string) { tun["notify.group-wait"] = "10s" })
	d.set(probe.ReasonConnRefused, "svc-07")
	d.states(StatusCritical, "svc-07")
	d.until("a hard failure", func() bool { r, _ := d.e.Row("svc-07"); return r.Hard })
	start := time.Now()
	got := d.only(1, 500*time.Millisecond)
	d.mu.Lock()
	late := d.at[0].Sub(start)
	d.mu.Unlock()
	if late > 300*time.Millisecond {
		t.Fatalf("told %v after it was confirmed", late)
	}
	if got[0].Monitor != "svc-07" || got[0].Group != nil {
		t.Fatalf("an ordinary message about the one service: %+v", got[0])
	}
}

// Names that lead to one address are one machine; two machines behind one
// address that say so with device= are two.
func TestMachineIsKnownByAddressOrDevice(t *testing.T) {
	var mons []MonitorSpec
	for i, h := range []string{"www.example.com", "api.example.com", "db.example.com"} {
		m := svcOn(fmt.Sprintf("n%d", i), h+":443")
		mons = append(mons, m)
	}
	a, b := svcOn("vm-a", "198.51.100.9:2201"), svcOn("vm-b", "198.51.100.9:2202")
	a.Device, a.Host, b.Device, b.Host = "vm1", "vm1", "vm2", "vm2"
	d := newMachines(t, append(mons, a, b))
	d.mu.Lock()
	for i := range 3 {
		d.peer[fmt.Sprintf("n%d", i)] = "203.0.113.7:443"
	}
	d.mu.Unlock()
	d.until("the addresses are known", func() bool {
		n := 0
		d.e.do(func() { n = len(d.e.machines().on["ip:203.0.113.7"]) })
		return n == 3
	})
	var keys []string
	d.e.do(func() { keys = []string{d.e.machines().of["vm-a"], d.e.machines().of["vm-b"]} })
	if keys[0] == keys[1] {
		t.Fatalf("two devices are one machine: %v", keys)
	}
	d.set(probe.ReasonTimeout, "n0", "n1", "n2")
	got := d.only(1, 2*time.Second)
	lists(t, got[0], "n0", "n1", "n2")
	if len(got[0].Group.Hosts) != 1 || got[0].Group.Hosts[0].Name != "203.0.113.7" {
		t.Fatalf("%+v", got[0].Group)
	}
}

// Services of a machine that comes back only in part: the message about
// that does not close the problem, the last service back does.
func TestMachineBackInPart(t *testing.T) {
	mons, names := twenty("10.0.0.5")
	d := newMachines(t, mons)
	d.set(probe.ReasonConnRefused, names...)
	d.only(1, 0)
	d.set("", names[2:]...)
	got := d.only(2, 2*time.Second)
	if got[1].Kind != "REPEAT" || got[1].GlobalIncidentID != got[0].GlobalIncidentID {
		t.Fatalf("a part back is still a problem:\n%s", d.text())
	}
	lists(t, got[1], names...)
	if title, _ := notify.Render(&got[1]); !strings.Contains(title, "2 of 20") || !strings.Contains(title, "18") {
		t.Fatalf("title %q", title)
	}
	d.set("", names...)
	got = d.only(3, 2*time.Second)
	if got[2].Kind != "RECOVERY" || got[2].GlobalIncidentID != got[0].GlobalIncidentID {
		t.Fatalf("%s", d.text())
	}
}

// A service that is still being confirmed when the message goes out is
// named in it, and its confirmation is no second message.
func TestUnconfirmedServiceIsNamedOnce(t *testing.T) {
	mons, names := twenty("10.0.0.5")
	mons[19].Attempts, mons[19].Retry = 8, 400*time.Millisecond
	d := newMachines(t, mons)
	d.set(probe.ReasonConnRefused, names...)
	got := d.only(1, 0)
	lists(t, got[0], names...)
	if h := got[0].Group.Hosts[0]; len(h.Down) != 19 || len(h.Pending) != 1 || h.Pending[0].Monitor != "svc-20" {
		t.Fatalf("%+v", h)
	}
	d.until("svc-20 is confirmed", func() bool { r, _ := d.e.Row("svc-20"); return r.Hard && r.Status == StatusCritical })
	d.only(1, 2*time.Second)
	d.set("", names...)
	got = d.only(2, 2*time.Second)
	if got[1].Kind != "RECOVERY" {
		t.Fatal(d.text())
	}
	lists(t, got[1], names...)
}

// Policies stay apart: each gets the services it is responsible for.
func TestMachineWithTwoPoliciesIsTwoMessages(t *testing.T) {
	mons, names := twenty("10.0.0.5")
	for i := 12; i < 20; i++ {
		mons[i].Policy = "db"
	}
	d := newMachines(t, mons, func(c *Config, _ map[string]string) {
		ts, _ := tunables.New(nil)
		c.Policies = map[string]PolicySpec{
			"default": {Name: "default", Chain: []string{"c"}, Notify: DefaultNotifyPolicy(ts)},
			"db":      {Name: "db", Chain: []string{"c2"}, Notify: DefaultNotifyPolicy(ts)}}
	})
	d.set(probe.ReasonConnRefused, names...)
	got := d.only(2, 2*time.Second)
	slices.SortFunc(got, func(a, b notify.Message) int {
		return len(b.Group.Hosts[0].Down) - len(a.Group.Hosts[0].Down)
	})
	lists(t, got[0], names[:12]...)
	lists(t, got[1], names[12:]...)
	if a, b := got[0].Group.Hosts[0], got[1].Group.Hosts[0]; len(a.Down) != 12 || a.Total != 12 || len(b.Down) != 8 || b.Total != 8 {
		t.Fatalf("%+v\n%+v", a, b)
	}
}

// Machines that fail within the same moment: the first is told at once,
// the others follow in one message, machine by machine.
func TestMachinesFailingTogether(t *testing.T) {
	var mons []MonitorSpec
	var first, rest []string
	for i := range 6 {
		for j := range 3 {
			m := svcOn(fmt.Sprintf("m%d-s%d", i, j), fmt.Sprintf("10.0.1.%d:%d", i+1, 80+j))
			mons = append(mons, m)
			if i == 0 {
				first = append(first, m.Name)
			} else {
				rest = append(rest, m.Name)
			}
		}
	}
	d := newMachines(t, mons)
	d.set(probe.ReasonConnRefused, first...)
	got := d.only(1, 0)
	lists(t, got[0], first...)
	d.set(probe.ReasonConnRefused, rest...)
	d.until("the others are told", func() bool { return len(d.messages()) >= 2 })
	time.Sleep(2 * time.Second)
	got = d.messages()
	if len(got) > 3 {
		t.Fatalf("5 machines in %d messages\n%s", len(got)-1, d.text())
	}
	seen := ""
	for _, m := range got[1:] {
		_, body := notify.Render(&m)
		seen += body
	}
	for _, n := range rest {
		if !strings.Contains(seen, n) {
			t.Fatalf("%s is in no message\n%s", n, d.text())
		}
	}
	n := len(got)
	d.set("", append(first, rest...)...)
	for _, m := range d.only(2*n, 2*time.Second)[n:] {
		if m.Kind != "RECOVERY" {
			t.Fatal(d.text())
		}
	}
}

// Reminders and escalations of a machine are one message as well.
func TestMachineRepeatsAndEscalatesAsOne(t *testing.T) {
	mons, names := twenty("10.0.0.5")
	d := newMachines(t, mons, func(c *Config, _ map[string]string) {
		ts, _ := tunables.New(nil)
		p := DefaultNotifyPolicy(ts)
		p.Repeat, p.Max = 4*time.Second, 2
		c.Policies = map[string]PolicySpec{"default": {Name: "default", Chain: []string{"c"}, Notify: p,
			Escalate: []EscalationStep{{After: 2 * time.Second, Channels: []string{"c2"}}}}}
	})
	d.set(probe.ReasonConnRefused, names...)
	got := d.only(3, 4*time.Second)
	if got[0].Kind != "PROBLEM" || got[1].Kind != "ESCALATE" || got[2].Kind != "REPEAT" {
		t.Fatal(d.text())
	}
	for _, m := range got {
		lists(t, m, names...)
	}
	// Both channels hear of the end, each once.
	d.set("", names...)
	for _, m := range d.only(5, 2*time.Second)[3:] {
		if m.Kind != "RECOVERY" || m.GlobalIncidentID != got[0].GlobalIncidentID {
			t.Fatal(d.text())
		}
	}
}

// notify.group-wait=0 is a message for every service, as each comes.
func TestGroupingOff(t *testing.T) {
	var mons []MonitorSpec
	for i := range 4 {
		mons = append(mons, svcOn(fmt.Sprintf("s%d", i), fmt.Sprintf("10.0.0.5:%d", 80+i)))
	}
	d := newMachines(t, mons, func(_ *Config, tun map[string]string) { tun["notify.group-wait"] = "0s" })
	d.set(probe.ReasonConnRefused, "s0", "s1", "s2", "s3")
	for _, m := range d.only(4, time.Second) {
		if m.Group != nil {
			t.Fatal(d.text())
		}
	}
}

// A message nobody received is one message again, not twenty.
func TestUndeliveredMachineMessageStaysOne(t *testing.T) {
	mons, names := twenty("10.0.0.5")
	d := newMachines(t, mons, func(_ *Config, tun map[string]string) {
		tun["notify.failed-retry"], tun["notify.channel-retries"] = "2s", "0"
	})
	d.mu.Lock()
	d.refuse = true
	d.mu.Unlock()
	d.set(probe.ReasonConnRefused, names...)
	d.until("the first try failed", func() bool {
		n := 0
		d.e.do(func() {
			for _, inc := range d.e.incidents {
				if inc.Kind == IncidentNormal && inc.State.Undelivered > 0 {
					n++
				}
			}
		})
		return n == 20
	})
	d.mu.Lock()
	d.refuse = false
	d.mu.Unlock()
	d.until("the machine is told", func() bool {
		for _, m := range d.messages() {
			if m.Group != nil {
				return true
			}
		}
		return false
	})
	time.Sleep(2 * time.Second)
	n := 0
	for _, m := range d.messages() {
		if m.Kind != "SYSTEM" {
			n++
			lists(t, m, names...)
		}
	}
	if n != 1 {
		t.Fatalf("%d messages\n%s", n, d.text())
	}
}

// Asking the rest of a machine is bounded: a service that fails and comes
// back all the time does not turn its neighbours' interval into its own.
func TestFlappingServiceDoesNotDriveItsNeighbours(t *testing.T) {
	mons, _ := twenty("10.0.0.5")
	for i := range mons {
		mons[i].Interval = 60 * time.Second
	}
	mons[0].Interval, mons[0].Attempts = 200*time.Millisecond, 5
	d := newMachines(t, mons)
	for range 12 {
		d.set(probe.ReasonConnRefused, "svc-01")
		time.Sleep(250 * time.Millisecond)
		d.set("", "svc-01")
		time.Sleep(250 * time.Millisecond)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, m := range mons[1:] {
		if n := d.probes[m.Name]; n > 2 {
			t.Fatalf("%s was checked %d times in 6 s; its interval is a minute", m.Name, n)
		}
	}
}

// A check asked for ahead of its time does not move the monitor's rounds:
// or every machine's checks would fall due together after its first
// failure.
func TestAskingEarlyKeepsTheRounds(t *testing.T) {
	due, now := t0.Add(40*time.Second), t0
	if next, missed := nextRound(due, now, time.Minute); !next.Equal(due) || missed != 0 {
		t.Fatalf("next %v missed %d, want the round that was planned", next, missed)
	}
	if next, _ := nextRound(t0.Add(-time.Second), now, time.Minute); !next.Equal(t0.Add(59 * time.Second)) {
		t.Fatalf("next %v", next)
	}
}

// A check that times out takes longer than retry=; that is no round the
// host could not start in time.
func TestTimeoutsAreNoOverload(t *testing.T) {
	mons, names := twenty("10.0.0.5")
	d := newMachines(t, mons)
	d.set(probe.ReasonTimeout, names...)
	d.only(1, 3*time.Second)
	missed := 0
	d.e.do(func() {
		for _, b := range d.e.watchdog.buckets {
			missed += b.dropped
		}
	})
	if missed > 0 {
		t.Fatalf("%d rounds counted as not started in time", missed)
	}
}

func TestNamesInOrder(t *testing.T) {
	names := []string{"Service 10", "Service 2", "db", "Service 1", "web-02b", "web-2a", "web-010"}
	slices.SortFunc(names, byNumber)
	if got := strings.Join(names, ","); got != "Service 1,Service 2,Service 10,db,web-2a,web-02b,web-010" {
		t.Fatal(got)
	}
}

// byHand is an engine that does not run: the test moves its clock.
func byHand(t *testing.T, mons []MonitorSpec, sink Sink) (*Engine, *time.Time) {
	t.Helper()
	now := t0
	e := New(Deps{Sink: sink, Clock: func() time.Time { return now },
		HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false },
		Gateways:  func() ([]netscope.Gateway, error) { return nil, nil }})
	ts, _ := tunables.New(map[string]string{"localnet.enabled": "off"})
	e.Apply(Config{Location: time.UTC, Tunables: ts, Monitors: mons, Channels: map[string]ChannelSpec{"c": spec("c", "webhook")},
		Policies: map[string]PolicySpec{"default": {Name: "default", Chain: []string{"c"}, Notify: DefaultNotifyPolicy(ts)}}})
	return e, &now
}

func failNow(e *Engine, names ...string) {
	for _, n := range names {
		m, rt := e.monitors[n], e.states[n]
		rt.State = MonState{Avail: StatusCritical, Hard: true}
		rt.LastReason, rt.FailSince = probe.ReasonConnRefused, e.now()
		e.monitorFailed(m, rt, e.policy("default"), e.now())
	}
}

func backNow(e *Engine, names ...string) {
	for _, n := range names {
		m, rt := e.monitors[n], e.states[n]
		rt.State, rt.FailSince = MonState{Avail: StatusOK, Hard: true}, time.Time{}
		e.monitorRecovered(m, rt, e.policy("default"), e.now())
	}
}

func onlyIntent(t *testing.T, e *Engine) *Intent {
	t.Helper()
	list := e.pendingIntents()
	if len(list) != 1 {
		t.Fatalf("%d messages wait, want 1", len(list))
	}
	return list[0]
}

// Services that are back before the message about their machine could be
// sent are not in it; when all are, nothing is sent.
func TestWaitingMessageFollowsTheMachine(t *testing.T) {
	mons, names := twenty("10.0.0.5")
	e, now := byHand(t, mons, newMemSink())
	failNow(e, names...)
	e.releaseGroups(e.now())
	in := onlyIntent(t, e)
	if len(in.about()) != 20 {
		t.Fatalf("about %v", in.about())
	}
	group := in.Message.GlobalIncidentID
	*now = now.Add(10 * time.Second)
	backNow(e, names[:5]...) // the leader among them
	e.releaseGroups(e.now())
	in = onlyIntent(t, e)
	if !in.redo || len(in.about()) != 15 {
		t.Fatalf("redo %v, about %v", in.redo, in.about())
	}
	e.retell(in, e.now())
	_, body := notify.Render(&in.Message)
	if strings.Contains(body, names[0]) || !strings.Contains(body, names[5]) || in.Message.GlobalIncidentID != group || in.Message.DeliveryID != in.ID {
		t.Fatalf("%+v\n%s", in.Message, body)
	}
	if e.monitors[in.Message.Monitor] == nil || e.byMonitor[in.Message.Monitor] == nil || !e.byMonitor[in.Message.Monitor].State.Open() {
		t.Fatalf("speaks for %q, which is not down", in.Message.Monitor)
	}
	backNow(e, names[5:]...)
	e.releaseGroups(e.now())
	if n := len(e.intents); n != 0 {
		t.Fatalf("%d messages about a machine that is back", n)
	}
}

// A restart between the failure and the message: the notices that were
// waiting are one message afterwards, and one that was merged already is
// sent as it is.
func TestRestartKeepsOneMessage(t *testing.T) {
	for _, merged := range []bool{false, true} {
		mons, names := twenty("10.0.0.5")
		e, now := byHand(t, mons, newMemSink())
		failNow(e, names...)
		if merged {
			e.releaseGroups(e.now())
		}
		var states []StateRecord
		var incs []*Incident
		for _, n := range names {
			states = append(states, StateRecord{Name: n, State: e.states[n].State, DefHash: "d", Reason: e.states[n].LastReason, LastCheck: *now})
			inc := *e.byMonitor[n]
			incs = append(incs, &inc)
		}
		var ins []*Intent
		for _, in := range e.pendingIntents() { // what the database keeps
			ins = append(ins, &Intent{ID: in.ID, IncidentID: in.IncidentID, Seq: in.Seq, Kind: in.Kind, Policy: in.Policy, Message: in.Message,
				Delivery: in.Delivery, State: in.State, CreatedAt: in.CreatedAt, DueAt: in.DueAt, Covers: in.Covers})
		}
		later := now.Add(time.Minute)
		e2 := New(Deps{Sink: newMemSink(), Clock: func() time.Time { return later },
			HostClock: func() (hostclock.Reading, bool) { return hostclock.Reading{}, false }, Gateways: func() ([]netscope.Gateway, error) { return nil, nil }})
		e2.Restore(states, incs, ins)
		cfg := e.cfg
		cfg.Monitors = mons
		e2.Apply(cfg)
		e2.releaseGroups(later)
		in := onlyIntent(t, e2)
		if !in.held.IsZero() || len(in.about()) != 20 {
			t.Fatalf("merged=%v: held %v, about %v", merged, in.held, in.about())
		}
		lists(t, in.Message, names...)
	}
}

// Two hundred machines gone at once: the checks asked for take a share of
// the workers, not all, and what waits is bounded.
func TestAskingIsBounded(t *testing.T) {
	var mons []MonitorSpec
	for i := range 300 {
		for j := range 20 {
			mons = append(mons, svcOn(fmt.Sprintf("m%03d-%02d", i, j), fmt.Sprintf("10.1.%d.%d:%d", i/250, i%250+1, 80+j)))
		}
	}
	e, now := byHand(t, mons, newMemSink())
	*now = now.Add(time.Minute)
	for i := range 300 {
		e.askMachine(e.monitors[fmt.Sprintf("m%03d-00", i)], true, *now)
	}
	if n, most := len(e.hosts.asked), max(4, e.maxInFlight/4); n == 0 || n > most {
		t.Fatalf("%d checks at once, want 1 to %d", n, most)
	}
	if n := len(e.hosts.queue); n > maxAsked {
		t.Fatalf("%d wait", n)
	}
	start := time.Now()
	for _, m := range mons {
		failNow(e, m.Name)
	}
	for range 10 {
		*now = now.Add(4 * time.Second)
		e.releaseGroups(*now)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("6000 failures took the loop %v", d)
	}
	for _, in := range e.pendingIntents() {
		if in.held.IsZero() && in.Message.Group != nil {
			if n := len(in.Message.Group.Monitors()); n > maxNamed {
				t.Fatalf("a message names %d services", n)
			}
		}
	}
	if n := len(e.intents); n > 3 {
		t.Fatalf("%d messages about one moment", n)
	}
}

// The daily reminder and the status report name a machine once, with its
// services, and what else fails is not pushed out of a list that has a
// limit.
func TestDailyMessagesNameAMachineOnce(t *testing.T) {
	mons, names := twenty("10.0.0.5")
	var others []string
	for i := range 8 {
		m := svcOn(fmt.Sprintf("other-%d", i+1), fmt.Sprintf("10.0.9.%d:80", i+1))
		mons, others = append(mons, m), append(others, m.Name)
	}
	e, now := byHand(t, mons, newMemSink())
	e.cfg.Tunables, _ = tunables.New(map[string]string{"localnet.enabled": "off", "notify.daily-report-max-items": "10"})
	for _, m := range mons {
		e.states[m.Name].LastChange = *now
	}
	failNow(e, names...)
	*now = now.Add(time.Minute)
	failNow(e, others...)
	for _, n := range others {
		e.states[n].LastChange = *now
	}
	e.releaseGroups(*now)
	e.byMonitor[names[3]].State.Acked, e.byMonitor[names[3]].State.AckedBy = true, "li"
	*now = now.Add(3 * time.Hour)

	check := func(what, body string) {
		t.Helper()
		var lines []string
		for _, l := range strings.Split(body, "\n") {
			if strings.HasPrefix(l, "• ") {
				lines = append(lines, l)
			}
		}
		if len(lines) != 9 || !strings.HasPrefix(lines[0], "• 10.0.0.5 (20/20)") {
			t.Fatalf("%s: %d lines, want the machine and 8 others\n%s", what, len(lines), body)
		}
		for _, n := range names {
			if !strings.Contains(lines[0], n) {
				t.Fatalf("%s: %s is missing\n%s", what, n, lines[0])
			}
		}
		if strings.Contains(lines[0], "acknowledged") {
			t.Fatalf("%s: one of twenty is acknowledged, not the machine\n%s", what, lines[0])
		}
		for _, n := range others {
			if !strings.Contains(body, "• "+n+":") {
				t.Fatalf("%s: %s is missing\n%s", what, n, body)
			}
		}
	}
	check("report", e.report(*now, "default").Body)
	if b := e.report(*now, "default").Body; !strings.Contains(b, "Services not OK (28)") {
		t.Fatalf("the services are still counted one by one:\n%s", b)
	}
	clear(e.intents)
	e.nextReminder = *now
	e.dailyReminder(*now)
	in := onlyIntent(t, e)
	check("reminder", in.Message.Body)
	if !strings.Contains(in.Message.Title, "28") {
		t.Fatalf("%q", in.Message.Title)
	}
}

// siteSink holds what another site last saw of each monitor.
type siteSink struct {
	*memSink
	mu   sync.Mutex
	rows map[string]observation.Row
}

func (s *siteSink) RecordSiteObservation(r observation.Row) error { return nil }

func (s *siteSink) saw(status string, at time.Time, names ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range names {
		s.rows[n] = observation.Row{MonitorID: n, NodeID: "b", Status: status, CheckedAt: at, ReceivedAt: at}
	}
}

func (s *siteSink) SiteObservationSnapshot(name, _ string, _ []string, _ time.Time) (*observation.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &observation.Snapshot{Rows: []observation.Row{{MonitorID: name, NodeID: "a", Status: "down"}, s.rows[name]}}, nil
}

// What another site saw before the machine failed, came back or failed
// again is marked as from before, in every one of these messages. The
// second failure was held against the start of the first one.
func TestMachineMessagesDateWhatOtherSitesSaw(t *testing.T) {
	names := []string{"dns", "http", "tcp"}
	var mons []MonitorSpec
	for i, n := range names {
		mons = append(mons, svcOn(n, fmt.Sprintf("10.0.0.5:%d", 80+i)))
	}
	sink := &siteSink{memSink: newMemSink(), rows: map[string]observation.Row{}}
	d := newMachinesWith(t, sink, mons, func(cfg *Config, _ map[string]string) {
		cfg.SourceNode, cfg.Self = "a", "a"
		cfg.ObservationSites = map[string][]string{"dns": {"a", "b"}, "http": {"a", "b"}, "tcp": {"a", "b"}}
	})
	for i, step := range []struct{ reason, kind, saw string }{
		{probe.ReasonConnRefused, "PROBLEM", "up"}, {"", "RECOVERY", "down"}, {probe.ReasonConnRefused, "REOPEN", "up"}, {"", "RECOVERY", "down"},
	} {
		sink.saw(step.saw, time.Now(), names...) // the other site's last look, just before
		time.Sleep(20 * time.Millisecond)
		d.set(step.reason, names...)
		m := d.only(i+1, 2*time.Second)[i]
		if m.Kind != step.kind || m.Observations == nil || len(m.Observations.Rows) != 2 {
			t.Fatalf("message %d: %s\n%+v", i+1, d.text(), m.Observations)
		}
		if r := m.Observations.Rows[1]; !r.Before || r.BeforeMS <= 0 || r.BeforeMS > 5000 {
			t.Errorf("message %d (%s): what the other site saw is not marked as from before: %+v", i+1, step.kind, r)
		}
		if m.Observations.Recovery != (step.kind == "RECOVERY") || m.Observations.Rows[0].Before {
			t.Errorf("message %d (%s): recovery=%v, own row %+v", i+1, step.kind, m.Observations.Recovery, m.Observations.Rows[0])
		}
	}
}
