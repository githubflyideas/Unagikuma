package engine

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/probe"
	"github.com/githubflyideas/unagikuma/internal/ratelimit"
)

// Which monitors check one machine is known without anyone writing it
// down: device= says so; else it is the address the checks reach, so that
// several names of one machine are one machine; else, before an address is
// known, the host name. When one of them fails, the others are asked at
// once, so that a machine that went away is known as such within seconds
// instead of one check interval after the other.

type hostIndex struct {
	of    map[string]string   // monitor → machine
	on    map[string][]string // machine → its monitors, by name
	name  map[string]string   // machine → what people call it
	addr  map[string]hostAddr // host name → the address it leads to
	stale bool                // built again before the next use

	// How often a machine's monitors may be asked together: one service
	// that fails and comes back all the time must not turn its own
	// interval into theirs.
	onFail, onBack *ratelimit.Keyed
	queue          []string             // asked, not started yet
	asked          map[string]time.Time // asked and started, no result yet
}

type hostAddr struct {
	ip string
	at time.Time // last seen there
}

const (
	hostMoved = 10 * time.Minute // a name that leads elsewhere for this long has moved
	maxAsked  = 4096             // monitors waiting to be asked
	askedGone = 2 * time.Minute  // a check that never reported back
	hereKey   = "here"
)

func newHostIndex() hostIndex {
	return hostIndex{addr: map[string]hostAddr{}, asked: map[string]time.Time{}, stale: true,
		onFail: ratelimit.NewKeyed(1.0/300, 3, 4096), onBack: ratelimit.NewKeyed(1.0/60, 5, 4096)}
}

// onMachine reports whether a monitor says something about a machine: a
// status set by hand, one made of other monitors and a domain's
// registration do not.
func onMachine(m *MonitorSpec) bool {
	if m.Composite {
		return false
	}
	switch strings.ToUpper(m.Probe.Type) {
	case "MANUAL", "DOMAIN":
		return false
	}
	return m.Device != "" || m.Address != "" || localService(m)
}

// localService: a container or a service of this machine itself.
func localService(m *MonitorSpec) bool {
	switch strings.ToUpper(m.Probe.Type) {
	case "DOCKER", "SERVICE":
		return m.Address == ""
	}
	return false
}

// machines returns the index, built again when the configuration or an
// address changed.
func (e *Engine) machines() *hostIndex {
	h := &e.hosts
	if !h.stale {
		return h
	}
	h.stale = false
	h.of, h.on, h.name = make(map[string]string, len(e.monitors)), map[string][]string{}, map[string]string{}
	// An address one device= names belongs to that device, also for the
	// monitors that do not say so; one that two name belongs to neither.
	owner, used := map[string]string{}, map[string]bool{}
	for _, m := range e.monitors {
		used[strings.ToLower(m.Address)] = true
		if m.Device == "" || m.Address == "" || !onMachine(m) {
			continue
		}
		at, dev := h.address(m.Address), "dev:"+m.Device
		if o, ok := owner[at]; ok && o != dev {
			dev = ""
		}
		owner[at] = dev
	}
	for name := range h.addr {
		if !used[name] {
			delete(h.addr, name)
		}
	}
	for name, m := range e.monitors {
		if !onMachine(m) {
			continue
		}
		key, called := "dev:"+m.Device, m.Device
		if m.Device == "" {
			key = hereKey
			if m.Address != "" {
				key, called = h.address(m.Address), strings.Trim(m.Address, "[]")
				if o := owner[key]; o != "" {
					key, called = o, strings.TrimPrefix(o, "dev:")
				}
			}
		}
		if n, ok := h.name[key]; ok && !strings.EqualFold(n, called) {
			called = strings.TrimPrefix(key, "ip:") // several names: the address
		}
		h.of[name], h.name[key] = key, called
		h.on[key] = append(h.on[key], name)
	}
	for _, names := range h.on {
		slices.Sort(names)
	}
	return h
}

// address is the key of a host: its address once it is known.
func (h *hostIndex) address(host string) string {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if a, err := netip.ParseAddr(host); err == nil {
		return "ip:" + a.Unmap().String()
	}
	if a, ok := h.addr[host]; ok {
		return "ip:" + a.ip
	}
	return "host:" + host
}

// hostName is what people call a machine.
func (e *Engine) hostName(key string) string {
	if key == hereKey {
		return e.text("this_server")
	}
	return cmp.Or(e.machines().name[key], key)
}

// Machine is a machine more than one monitor checks.
type Machine struct {
	Key      string
	Name     string
	Monitors []string // those that are not paused, by name
}

// MachinesOf returns the machines that some of these monitors check, in
// the order of the names.
func (e *Engine) MachinesOf(names []string) []Machine {
	var out []Machine
	e.do(func() {
		h, seen := e.machines(), map[string]bool{}
		for _, n := range names {
			key := h.of[n]
			if key == "" || seen[key] || len(h.on[key]) < 2 {
				continue
			}
			seen[key] = true
			m := Machine{Key: key, Name: e.hostName(key)}
			for _, on := range h.on[key] {
				if spec := e.monitors[on]; spec != nil && !spec.Paused {
					m.Monitors = append(m.Monitors, on)
				}
			}
			out = append(out, m)
		}
	})
	return out
}

// byMachine puts the monitors of one machine together, each lot where its
// first one stands.
func (e *Engine) byMachine(names []string) [][]string {
	h, at := e.machines(), map[string]int{}
	var out [][]string
	for _, n := range names {
		key := h.of[n]
		if i, ok := at[key]; ok && key != "" {
			out[i] = append(out[i], n)
			continue
		}
		at[key] = len(out)
		out = append(out, []string{n})
	}
	return out
}

// lineNames is how many services a line about a machine names.
const lineNames = 40

// machineLine names a machine and those of its services a line is about:
// "app-01 (20/20)" and "web, api, …".
func (e *Engine) machineLine(names []string) (title, services string) {
	key, total := e.machines().of[names[0]], 0
	for _, n := range e.hosts.on[key] {
		if m := e.monitors[n]; m != nil && !m.Paused {
			total++
		}
	}
	var list []string
	for _, n := range names {
		title := n
		if m := e.monitors[n]; m != nil {
			title = cmp.Or(m.Title, n)
		}
		list = append(list, title)
	}
	slices.SortFunc(list, byNumber)
	services = strings.Join(list[:min(len(list), lineNames)], ", ")
	if len(list) > lineNames {
		services += " " + e.text("report_more", len(list)-lineNames)
	}
	return fmt.Sprintf("%s (%d/%d)", e.hostName(key), len(names), max(total, len(names))), services
}

// learnAddress keeps the address a host name led to. A name that answers
// from several addresses in turn keeps the first until it has not been
// seen for a while. What a proxy or a redirect reached is another machine.
func (e *Engine) learnAddress(m *MonitorSpec, res probe.Result, now time.Time) {
	if res.Vote != probe.VoteOK || res.Evidence == nil || res.Evidence.Peer == "" || m.Address == "" || !onMachine(m) ||
		m.Probe.Opts["proxy"] != "" || res.Metrics["http.redirects"] > 0 || isLocalCheck(m.Probe.Type) {
		return
	}
	host := strings.ToLower(strings.Trim(m.Address, "[]"))
	if _, err := netip.ParseAddr(host); err == nil {
		return
	}
	ap, err := parsePeer(res.Evidence.Peer)
	if err != nil {
		return
	}
	ip, known := ap.Addr().Unmap().WithZone("").String(), e.hosts.addr[host]
	switch {
	case known.ip == ip:
		e.hosts.addr[host] = hostAddr{ip, now}
	case known.ip == "" || now.Sub(known.at) > hostMoved:
		e.hosts.addr[host] = hostAddr{ip, now}
		e.hosts.stale = true
	}
}

// othersOn are the other monitors of a monitor's machine that are checked
// here.
func (e *Engine) othersOn(m *MonitorSpec) []string {
	h := e.machines()
	key := h.of[m.Name]
	if key == "" || len(h.on[key]) < 2 {
		return nil
	}
	var out []string
	for _, n := range h.on[key] {
		if o := e.monitors[n]; n != m.Name && o != nil && !o.Paused && !o.passive() && e.participates(o) {
			out = append(out, n)
		}
	}
	return out
}

// askMachine checks the other monitors of a machine now: after the first
// failure those that still count as fine, after the first good answer
// those that still count as down.
func (e *Engine) askMachine(m *MonitorSpec, failed bool, now time.Time) {
	if e.groupWait() <= 0 || m.passive() {
		return
	}
	var ask []string
	for _, n := range e.othersOn(m) {
		o, rt := e.monitors[n], e.states[n]
		if rt == nil || !rt.asking.IsZero() || failed == (rt.State.Avail == StatusCritical) {
			continue
		}
		if rt.askedFailed == failed && now.Sub(rt.askedAt) < min(o.Interval/4, 15*time.Minute) {
			continue // asked the same a moment ago
		}
		ask = append(ask, n)
	}
	if len(ask) == 0 {
		return
	}
	// One outage asks once: the services it is found out about by asking
	// have nobody left to ask, and must not use up what the next one needs.
	rate := e.hosts.onFail
	if !failed {
		rate = e.hosts.onBack
	}
	if ok, _ := rate.Allow(e.hosts.of[m.Name], now); !ok {
		return
	}
	for _, n := range ask {
		if len(e.hosts.queue) >= maxAsked {
			break
		}
		rt := e.states[n]
		rt.asking, rt.askedAt, rt.askedFailed = now, now, failed
		e.hosts.queue = append(e.hosts.queue, n)
	}
	e.feedAsked(now)
}

// feedAsked starts the checks that were asked for, a quarter of the
// workers at most: the monitors of other machines keep the rest.
func (e *Engine) feedAsked(now time.Time) {
	h := &e.hosts
	if len(h.queue) == 0 && len(h.asked) == 0 {
		return
	}
	for n, at := range h.asked {
		if rt := e.states[n]; rt == nil || rt.asking.IsZero() || now.Sub(at) > askedGone {
			delete(h.asked, n)
		}
	}
	for len(h.queue) > 0 && len(h.asked) < max(4, e.maxInFlight/4) {
		n := h.queue[0]
		h.queue = h.queue[1:]
		m, rt := e.monitors[n], e.states[n]
		if m == nil || rt == nil || rt.asking.IsZero() || m.Paused {
			if rt != nil {
				rt.asking = time.Time{}
			}
			continue
		}
		h.asked[n] = now
		if !rt.Running {
			e.sched.Set(n, now) // rt.Due stays: the planned rounds do not move
		}
	}
}

// answered takes a monitor off the list of those that were asked.
func (e *Engine) answered(name string, rt *monRuntime, now time.Time) {
	if !rt.asking.IsZero() {
		rt.asking = time.Time{}
		e.feedAsked(now)
	}
}

// nextRound is when a monitor is checked again: a round that ran ahead of
// its time leaves the planned one where it is, or all the checks of a
// machine would fall due together from then on.
func nextRound(due, now time.Time, interval time.Duration) (time.Time, int) {
	if due.After(now) {
		return due, 0
	}
	return NextDue(due, now, interval)
}
