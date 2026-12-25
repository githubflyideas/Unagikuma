package app

import (
	"context"
	"fmt"
	"time"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/netscope"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// The two gateways are where most outages of a single machine start: the
// router in front of it (the LAN gateway, found from the routing table) and
// the address on the internet chosen as the internet gateway. Each gets a
// ping monitor of its own, at the head of the list, added once the user has
// monitors of their own and the gateway has answered this host: where ping
// is blocked it would only be a fault nobody set up. A monitor the user
// deletes stays deleted; one whose gateway moves follows it.
//
// A gateway is this machine's own, so the monitors live in the site-local
// zone: never in the shared configuration, never synced to other nodes.
// Every node of a cluster seeds its own, for its own gateway.

// gatewayMonitor is one of the monitors added for a gateway.
type gatewayMonitor struct {
	name    string // record name
	setting string // remembers the address it was added for
	title   string // i18n key of its title
	addr    func(a *App) string
}

var gatewayMonitors = []gatewayMonitor{
	{name: "lan-gateway", setting: "auto_monitor_lan_gateway", title: "sys.auto_lan_gateway", addr: func(*App) string {
		gws, _ := netscope.DefaultGateways()
		for _, g := range gws {
			if g.Addr.Is4() {
				return g.Addr.String()
			}
		}
		if len(gws) > 0 {
			return gws[0].Addr.String()
		}
		return ""
	}},
	{name: "internet-gateway", setting: "auto_monitor_internet_gateway", title: "sys.auto_internet_gateway", addr: func(a *App) string {
		return a.EffectiveConfig().Tunables.Raw("localnet.exit-target")
	}},
}

// hasOwnMonitors reports whether the configuration has a monitor other
// than the gateway ones.
func hasOwnMonitors(c *config.Config) bool {
	if c == nil {
		return false
	}
	for _, m := range c.Monitors {
		own := true
		for _, g := range gatewayMonitors {
			if m.Name == g.name {
				own = false
			}
		}
		if own {
			return true
		}
	}
	return false
}

// runGatewayMonitors checks the gateways now and every minute after.
func (a *App) runGatewayMonitors(ctx context.Context) {
	if !a.opts.GatewayMonitors {
		return
	}
	a.ensureGatewayMonitors()
	a.every(ctx, time.Minute, a.ensureGatewayMonitors)
}

func (a *App) ensureGatewayMonitors() {
	cur := a.EffectiveConfig()
	if cur == nil || !cur.Tunables.Bool("localnet.gateway-monitors") {
		return
	}
	a.migrateSharedGatewayMonitors()
	if !hasOwnMonitors(cur) && !hasOwnMonitors(a.appliedSiteLocal()) {
		return // a new installation starts with the first-run guide, not with these
	}
	for _, g := range gatewayMonitors {
		addr := g.addr(a)
		if addr == "" {
			continue
		}
		if cur.FindMonitor(g.name) != nil {
			// A shared record of that name: the user's own, or a seeded
			// copy an older master has not migrated yet. Either way it
			// shadows a site-local one, so seed nothing here.
			continue
		}
		before, _ := a.store.Setting(g.setting)
		local, exists := a.siteLocalRecord(g.name)
		if before == addr && exists {
			continue
		}
		if before != "" && !exists {
			continue // deleted by the user
		}
		if before == "" && exists {
			// A record of that name the user wrote here: leave it to them.
			_ = a.store.SetSetting(g.setting, addr)
			continue
		}
		if !exists && !a.answersPing(g.name, addr) {
			continue // asked again in a minute
		}
		spec := config.RecordSpec{Name: g.name, Interval: "1m", Type: "PING", Target: addr, First: true,
			Opts: []config.Opt{{Key: "attempts", Value: "1"}, {Key: "title", Value: i18n.T(a.messageLang(), g.title)}}}
		if exists {
			// The gateway moved: only the address changes, the user's
			// own settings stay.
			spec = config.RecordSpec{Name: local.Name, Interval: local.Interval, Type: local.Type, Target: addr, Opts: local.Opts}
		}
		if err := a.editSiteLocal("system", func(f *config.File) error { return f.UpsertRecord(spec) }); err != nil {
			a.log.Warn("could not add the gateway monitor", "monitor", g.name, "err", err)
			continue
		}
		_ = a.store.SetSetting(g.setting, addr)
		if before == "" {
			a.noteGatewayMonitorAdded(g, addr)
		}
	}
}

// answersPing sends one ping, the way the monitor would.
func (a *App) answersPing(name, addr string) bool {
	run := a.opts.Probe
	if run == nil {
		run = probe.Run
	}
	const wait = 2 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	r := run(ctx, probe.Spec{Name: name, Type: "PING", Target: addr, Timeout: wait})
	return r.Vote == probe.VoteOK
}

// migrateSharedGatewayMonitors moves seeded gateway monitors out of the
// shared configuration into this site's own zone and deletes the shared
// copies, so they stop syncing to other nodes (each seeds its own).
// Only the configuration authority can delete from the shared file;
// followers receive the deletion by sync and then seed their own.
// A record counts as seeded when its marker is stored, the same test
// the seeding and the list rank make.
func (a *App) migrateSharedGatewayMonitors() {
	if a.editable() != nil {
		return
	}
	for _, g := range gatewayMonitors {
		if addr, _ := a.store.Setting(g.setting); addr == "" {
			continue
		}
		rec, ok := a.Config().File.Record(g.name)
		if !ok {
			continue
		}
		if _, exists := a.siteLocalRecord(g.name); !exists {
			spec := config.RecordSpec{Name: rec.Name, Interval: rec.Interval, Type: rec.Type, Target: rec.Target, Opts: rec.Opts, First: true}
			if err := a.editSiteLocal("system", func(f *config.File) error { return f.UpsertRecord(spec) }); err != nil {
				a.log.Warn("could not move the gateway monitor to this site", "monitor", g.name, "err", err)
				continue
			}
		}
		if _, err := a.editConfigCapExempt("system", "gateway monitor is site-local", func(f *config.File) error {
			return f.DeleteRecord(g.name)
		}); err != nil {
			a.log.Warn("could not remove the shared gateway monitor", "monitor", g.name, "err", err)
		}
	}
}

// noteGatewayMonitorAdded records that a gateway monitor appeared, as a
// system event — which also lands it in the audit log. An installation
// that grows two monitors it did not create is told about them, not
// left to find them in the configuration history.
func (a *App) noteGatewayMonitorAdded(g gatewayMonitor, addr string) {
	ev := engine.Event{At: a.now(), Type: engine.EventSystem, Severity: "info", Monitor: g.name,
		Message: fmt.Sprintf("gateway monitor added: %s (%s)", g.name, addr),
		Data:    map[string]any{"msg": "gateway_monitor_added", "monitor": g.name, "target": addr}}
	a.store.Event(ev)
	a.emit("event", ev)
}

// GatewayRank is a monitor's fixed place at the head of the monitor
// list: 0 for the LAN gateway, 1 for the internet gateway, -1 for any
// other monitor. A record counts as one of the gateway monitors when
// the seeding has claimed it — its address marker is stored — which is
// the same test the seeding itself makes. A record that merely carries
// the name, never seeded or adopted, ranks as the user's own.
func (a *App) GatewayRank(name string) int {
	for i, g := range gatewayMonitors {
		if g.name != name {
			continue
		}
		if addr, _ := a.store.Setting(g.setting); addr != "" {
			return i
		}
	}
	return -1
}
