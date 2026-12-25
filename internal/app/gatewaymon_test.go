package app

import (
	"testing"

	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/store"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// The internet gateway gets a ping monitor once; it follows the address,
// keeps the user's settings and stays deleted once deleted.
func TestGatewayMonitors(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.store.Close()
	setExit := func(addr string) {
		t.Helper()
		if _, err := a.EditConfig("alice", "exit", func(f *config.File) error {
			return f.SetTunables(map[string]string{"localnet.exit-target": addr}, nil)
		}); err != nil {
			t.Fatal(err)
		}
		a.ensureGatewayMonitors()
	}
	record := func() (config.Record, bool) {
		return a.siteLocalRecord("internet-gateway")
	}
	setExit("114.114.114.114")
	r, ok := record()
	if !ok || r.Type != "PING" || r.Target != "114.114.114.114" || r.Interval != "1m" {
		t.Fatalf("record %+v %v", r, ok)
	}
	// The user raises the attempts; the gateway moves; the attempts stay.
	if err := a.editSiteLocal("alice", func(f *config.File) error {
		return f.SetOpts("internet-gateway", map[string]string{"attempts": "3"})
	}); err != nil {
		t.Fatal(err)
	}
	setExit("223.5.5.5")
	r, _ = record()
	attempts := ""
	for _, o := range r.Opts {
		if o.Key == "attempts" {
			attempts = o.Value
		}
	}
	if r.Target != "223.5.5.5" || attempts != "3" {
		t.Fatalf("after the move %+v", r)
	}
	// Deleted by the user: not added again, even for another address.
	if err := a.editSiteLocal("alice", func(f *config.File) error { return f.DeleteRecord("internet-gateway") }); err != nil {
		t.Fatal(err)
	}
	setExit("8.8.8.8")
	if _, ok := record(); ok {
		t.Fatal("added again after it was deleted")
	}
}

// Seeding a gateway monitor into an installation that already has
// monitors of its own is announced: a system event and an audit entry
// say what appeared. A gateway that only moves does not announce
// again, and the seeded monitor takes its fixed rank at the head of
// the list.
func TestGatewayMonitorAdditionIsAnnounced(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.store.Close()
	setExit := func(addr string) {
		t.Helper()
		if _, err := a.EditConfig("alice", "exit", func(f *config.File) error {
			return f.SetTunables(map[string]string{"localnet.exit-target": addr}, nil)
		}); err != nil {
			t.Fatal(err)
		}
		a.ensureGatewayMonitors()
	}
	notices := func() []store.EventRow {
		t.Helper()
		a.Store().Flush()
		p, err := a.Store().Events(store.EventFilter{Monitor: "internet-gateway", Types: []string{engine.EventSystem}})
		if err != nil {
			t.Fatal(err)
		}
		var out []store.EventRow
		for _, ev := range p.Items {
			if ev.Data["msg"] == "gateway_monitor_added" {
				out = append(out, ev)
			}
		}
		return out
	}
	setExit("114.114.114.114")
	evs := notices()
	if len(evs) != 1 || evs[0].Data["target"] != "114.114.114.114" {
		t.Fatalf("notices %+v", evs)
	}
	aud, err := a.Store().AuditLog(store.AuditQuery{Action: "system.gateway_monitor_added", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	mine := 0
	for _, e := range aud {
		if e.Actor == "system" && e.Detail["monitor"] == "internet-gateway" {
			mine++
		}
	}
	if mine != 1 {
		t.Fatalf("audit entries for the addition: %d of %+v", mine, aud)
	}
	if r := a.GatewayRank("internet-gateway"); r != 1 {
		t.Fatalf("internet gateway rank %d", r)
	}
	if r := a.GatewayRank("web"); r != -1 {
		t.Fatalf("user monitor rank %d", r)
	}
	// The gateway moves: the monitor follows, no second announcement.
	setExit("223.5.5.5")
	if evs := notices(); len(evs) != 1 {
		t.Fatalf("notices after the move %+v", evs)
	}
}

// A new installation — no monitors of its own yet — is not seeded, is
// told nothing, and ranks nothing.
func TestGatewayMonitorsLeaveNewInstallationsAlone(t *testing.T) {
	a, _, _, _ := newApp(t, `@ IN SOA unagikuma. admin.localhost. ( 2026102301 1s 500ms 300ms 2 )
$SET engine.first-round-delay=0s suspend.recheck-spread=0s notify.repeat=1m
logc    IN CHANNEL log
default IN POLICY chain=logc max=3
`)
	defer a.store.Close()
	a.ensureGatewayMonitors()
	if _, ok := a.siteLocalRecord("internet-gateway"); ok {
		t.Fatal("a new installation was seeded")
	}
	a.Store().Flush()
	p, err := a.Store().Events(store.EventFilter{Types: []string{engine.EventSystem}})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range p.Items {
		if ev.Data["msg"] == "gateway_monitor_added" {
			t.Fatalf("a new installation was told %+v", ev)
		}
	}
	if r := a.GatewayRank("internet-gateway"); r != -1 {
		t.Fatalf("rank without seeding %d", r)
	}
}

// The reports leave out the gateway monitors the installation adds: the
// engine's list must name every one of them.
func TestReportsKnowTheGatewayMonitors(t *testing.T) {
	for _, g := range gatewayMonitors {
		if !engine.SystemMonitors[g.name] {
			t.Errorf("%s is not in engine.SystemMonitors", g.name)
		}
	}
}

// A seeded gateway monitor in the shared configuration (an older
// version put it there, and it synced to every node) moves to this
// site's own zone; the shared copy is deleted so followers stop
// receiving it and seed their own gateway instead.
func TestSharedGatewayMonitorMigratesToSiteLocal(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.store.Close()
	if _, err := a.EditConfig("system", "seed", func(f *config.File) error {
		return f.UpsertRecord(config.RecordSpec{Name: "lan-gateway", Interval: "1m", Type: "PING", Target: "192.168.1.1",
			Opts: []config.Opt{{Key: "attempts", Value: "1"}}})
	}); err != nil {
		t.Fatal(err)
	}
	_ = a.store.SetSetting("auto_monitor_lan_gateway", "192.168.1.1")
	a.ensureGatewayMonitors()
	if _, ok := a.Config().File.Record("lan-gateway"); ok {
		t.Fatal("the shared copy stayed; it would keep syncing to followers")
	}
	r, ok := a.siteLocalRecord("lan-gateway")
	if !ok || r.Target != "192.168.1.1" {
		t.Fatalf("site-local record %+v %v", r, ok)
	}
}

// A follower seeds its own gateway monitors in its site-local zone
// from the shared configuration it runs; while an older master still
// syncs a shared copy, it seeds nothing that copy would shadow.
func TestFollowerSeedsOwnGatewayMonitor(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.store.Close()
	if _, err := a.EditConfig("alice", "exit", func(f *config.File) error {
		return f.SetTunables(map[string]string{"localnet.exit-target": "114.114.114.114"}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	shared := a.applied.Load()
	a.am.mu.Lock()
	a.am.member = &Membership{Node: "b", Server: "https://master.invalid"}
	a.am.mu.Unlock()
	a.replica.mu.Lock()
	a.replica.cfg = shared
	a.replica.mu.Unlock()
	a.ensureGatewayMonitors()
	r, ok := a.siteLocalRecord("internet-gateway")
	if !ok || r.Target != "114.114.114.114" {
		t.Fatalf("follower site-local record %+v %v", r, ok)
	}
	if _, ok := a.Config().File.Record("internet-gateway"); ok {
		t.Fatal("the follower wrote into the shared configuration")
	}
}

// Nobody asked for these monitors, so one is added only for an address
// that answers this host: where ping is blocked, or 8.8.8.8 cannot be
// reached, a new installation would otherwise begin with a fault, and an
// alert, about something its user never set up.
func TestGatewayMonitorWaitsForAnAnswer(t *testing.T) {
	a, fp, _, _ := newApp(t, testConfig)
	defer a.store.Close()
	set := func(down bool) {
		fp.mu.Lock()
		fp.fail["internet-gateway"] = down
		fp.mu.Unlock()
	}
	set(true)
	for range 3 {
		a.ensureGatewayMonitors()
	}
	if r, ok := a.siteLocalRecord("internet-gateway"); ok {
		t.Fatalf("added for an address that does not answer: %+v", r)
	}
	if v, _ := a.store.Setting("auto_monitor_internet_gateway"); v != "" {
		t.Fatalf("an address that never answered is remembered: %q", v)
	}
	set(false)
	a.ensureGatewayMonitors()
	if _, ok := a.siteLocalRecord("internet-gateway"); !ok {
		t.Fatal("not added once the address answers")
	}
	// Once there it stays: a gateway that goes down later is what it is for.
	set(true)
	a.ensureGatewayMonitors()
	if _, ok := a.siteLocalRecord("internet-gateway"); !ok {
		t.Fatal("removed when the gateway went down")
	}
}
