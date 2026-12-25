package config

import (
	"net"
	"net/url"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/addrcheck"
)

// AimsLocal reports a monitor whose written aim is this machine itself
// or a cloud metadata address: its target host, another node of its
// cluster, the proxy or registry server it is told to ask, or a container
// on the probing node. A check
// aimed at the local network does not aim local. Only an administrator
// may add such a check or change what it sends; every other saved check
// runs with a dial guard, so a name or a redirect cannot take it here.
func AimsLocal(m *Monitor) bool { return aims(m, addrcheck.LocalHost) }

// AimsThisMachine reports a monitor whose written aim is this machine
// itself, not merely a metadata address. Only such a check dials
// without the local guard: a metadata check still may not be redirected
// or resolved onto this machine.
func AimsThisMachine(m *Monitor) bool { return aims(m, addrcheck.ThisMachineHost) }

func aims(m *Monitor, local func(string) bool) bool {
	if m.Type == "DOCKER" {
		return true // the container socket is on the probing node
	}
	if host, ok := targetHost(m); ok && local(host) {
		return true
	}
	for _, k := range []string{"proxy", "rdap"} {
		if v := m.Opts[k]; v != "" {
			if u, err := url.Parse(v); err == nil && local(u.Hostname()) {
				return true
			}
		}
	}
	if v := m.Opts["whois"]; v != "" {
		if h, _, err := net.SplitHostPort(v); err == nil {
			v = h
		}
		if local(v) {
			return true
		}
	}
	for _, v := range strings.Split(m.Opts["cluster"], ",") {
		if h, _, err := net.SplitHostPort(strings.TrimSpace(v)); err == nil && local(h) {
			return true
		}
	}
	return false
}

// LocalGuarded reports a monitor a non-administrator may not add or
// change: one that aims local, or one that lifts the cloud-metadata
// guard (allow-metadata=yes), wherever it points.
func LocalGuarded(m *Monitor) bool {
	return AimsLocal(m) || truthy(m.Opts["allow-metadata"])
}

func truthy(v string) bool {
	switch strings.ToLower(v) {
	case "yes", "true", "on", "1":
		return true
	}
	return false
}

// targetHost is the host a monitor connects to for its target. A DOMAIN
// check connects to a registry, not to the domain it names, so it has
// none here; its rdap= and whois= servers are judged in AimsLocal.
func targetHost(m *Monitor) (string, bool) {
	if m.UDP != nil {
		return m.UDP.Host, true
	}
	switch m.Type {
	case "HTTP", "TCP", "PING":
		return addrcheck.TargetHost(m.Type, m.Target)
	}
	return "", false
}
