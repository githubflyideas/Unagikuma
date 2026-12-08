package hostlist

import (
	"reflect"
	"strings"
	"testing"
)

func opt(m Monitor, key string) (string, bool) {
	for _, o := range m.Opts {
		if o[0] == key {
			return o[1], true
		}
	}
	return "", false
}

func TestBuildEveryKind(t *testing.T) {
	it := Item{Host: Host{ID: "web1", Address: "10.0.0.11"}}
	cases := []struct {
		add        Add
		wantName   string
		wantType   string
		wantTarget string
	}{
		{Add{Kind: "ping"}, "web1-ping", "PING", "10.0.0.11"},
		{Add{Kind: "ssh"}, "web1-ssh-22", "TCP", "10.0.0.11:22"},
		{Add{Kind: "ssh", Port: 2222}, "web1-ssh-2222", "TCP", "10.0.0.11:2222"},
		{Add{Kind: "tcp", Port: 5432}, "web1-tcp-5432", "TCP", "10.0.0.11:5432"},
		{Add{Kind: "http"}, "web1-http-80", "HTTP", "http://10.0.0.11:80/"},
		{Add{Kind: "http", Port: 8080}, "web1-http-8080", "HTTP", "http://10.0.0.11:8080/"},
		{Add{Kind: "https"}, "web1-https-443", "HTTP", "https://10.0.0.11:443/"},
		{Add{Kind: "snmp", Secret: "community1"}, "web1-snmp", "SNMP", "10.0.0.11"},
	}
	for _, c := range cases {
		m, err := Build(it, c.add)
		if err != nil {
			t.Fatalf("Build(%+v): %v", c.add, err)
		}
		if m.Name != c.wantName || m.Type != c.wantType || m.Target != c.wantTarget {
			t.Errorf("Build(%+v) = %+v, want %s/%s/%s", c.add, m, c.wantName, c.wantType, c.wantTarget)
		}
		// Every built monitor carries its group (the default here) and the
		// host id it came from.
		if g, _ := opt(m, "group"); g != DefaultGroup {
			t.Errorf("Build(%+v) group = %q", c.add, g)
		}
		if d, _ := opt(m, "device"); d != "web1" {
			t.Errorf("Build(%+v) device = %q", c.add, d)
		}
	}
	// The SNMP community is a secret reference, never the secret itself.
	m, err := Build(it, Add{Kind: "snmp", Secret: "community1"})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := opt(m, "community"); v != "${secret:community1}" {
		t.Errorf("community opt = %q", v)
	}
}

func TestBuildIPv6Target(t *testing.T) {
	it := Item{Host: Host{ID: "v6", Address: "2001:db8::5"}}
	m, err := Build(it, Add{Kind: "https"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Target != "https://[2001:db8::5]:443/" {
		t.Errorf("target = %q", m.Target)
	}
	m, err = Build(it, Add{Kind: "ping"})
	if err != nil || m.Target != "2001:db8::5" {
		t.Errorf("ping target = %q, %v", m.Target, err)
	}
}

func TestBuildErrors(t *testing.T) {
	good := Item{Host: Host{ID: "web1", Address: "10.0.0.11"}}
	cases := []struct {
		it      Item
		add     Add
		wantErr string
	}{
		// A missing SNMP secret is refused here, so the import can say why
		// the check was skipped instead of creating a broken monitor.
		{good, Add{Kind: "snmp"}, "a secret holding the SNMP community is needed"},
		{good, Add{Kind: "tcp"}, "a port is needed"},
		{good, Add{Kind: "ssh", Port: 70000}, "the port must be 1 to 65535"},
		{good, Add{Kind: "ssh", Port: -1}, "the port must be 1 to 65535"},
		{good, Add{Kind: "carrier-pigeon"}, `"carrier-pigeon" is not a kind of check`},
		{good, Add{Kind: ""}, `"" is not a kind of check`},
		{Item{Host: Host{ID: "bad id", Address: "10.0.0.11"}}, Add{Kind: "ping"},
			"the host's id or address is not valid"},
		{Item{Host: Host{ID: "web1", Address: "https://example.com"}}, Add{Kind: "ping"},
			"the host's id or address is not valid"},
		{Item{Host: Host{ID: "web1", Address: "10.0.0.11", Group: "prod eu"}}, Add{Kind: "ping"},
			"the group is not valid"},
	}
	for _, c := range cases {
		if _, err := Build(c.it, c.add); err == nil || err.Error() != c.wantErr {
			t.Errorf("Build(%+v, %+v) error = %v, want %q", c.it.Host, c.add, err, c.wantErr)
		}
	}
}

func TestNamePorts(t *testing.T) {
	// Boundary ports, and the port a kind without one ignores.
	for _, c := range []struct {
		a        Add
		wantName string
		wantPort int
	}{
		{Add{Kind: "tcp", Port: 1}, "h-tcp-1", 1},
		{Add{Kind: "tcp", Port: 65535}, "h-tcp-65535", 65535},
		{Add{Kind: "http"}, "h-http-80", 80},
		{Add{Kind: "ping", Port: 123}, "h-ping", 0},
		{Add{Kind: "snmp", Port: 161}, "h-snmp", 0},
	} {
		name, port, err := Name("h", c.a)
		if err != nil || name != c.wantName || port != c.wantPort {
			t.Errorf("Name(%+v) = %q, %d, %v", c.a, name, port, err)
		}
	}
	for _, a := range []Add{{Kind: "tcp", Port: 65536}, {Kind: "https", Port: -443}} {
		if _, _, err := Name("h", a); err == nil || err.Error() != "the port must be 1 to 65535" {
			t.Errorf("Name(%+v) error = %v", a, err)
		}
	}
	// The kind echoed in the error is cleaned and cut, like other text.
	_, _, err := Name("h", Add{Kind: `bad"${secret:x}` + strings.Repeat("k", 40)})
	if err == nil || strings.Contains(err.Error(), "${") || len(err.Error()) > 60 {
		t.Errorf("unknown-kind error not cleaned: %v", err)
	}
}

func TestBuildTitleDescriptionGroupTags(t *testing.T) {
	it := Item{Host: Host{
		ID: "sw1", Address: "10.0.0.2", Name: "Core switch", Description: "top of rack",
		Device: "Switch", Room: "DC 1", Group: "network",
		Tags: []string{"prod", "bad tag!", "eu:west"},
	}}
	m, err := Build(it, Add{Kind: "ssh", Port: 2222})
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{
		{"title", "Core switch - ssh:2222"},
		{"description", "top of rack"},
		{"group", "network"},
		{"device", "sw1"},
		{"tags", "class:switch,room:DC-1,prod,eu:west"},
	}
	if !reflect.DeepEqual(m.Opts, want) {
		t.Errorf("opts = %v\nwant %v", m.Opts, want)
	}
	// A portless kind's title has no port suffix.
	m, err = Build(it, Add{Kind: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := opt(m, "title"); v != "Core switch - ping" {
		t.Errorf("ping title = %q", v)
	}
}

func TestBuildCleansImportedTextAgain(t *testing.T) {
	// Items reach Build from the import request, not only from Parse, so
	// Build cleans name and description itself: list text cannot become
	// syntax in a record either way.
	it := Item{Host: Host{ID: "web1", Address: "10.0.0.11",
		Name: `x ${secret:smtp} "y"`, Description: "line1\nline2"}}
	m, err := Build(it, Add{Kind: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := opt(m, "title"); v != "x secret:smtp} y - ping" {
		t.Errorf("title = %q", v)
	}
	if v, _ := opt(m, "description"); v != "line1 line2" {
		t.Errorf("description = %q", v)
	}
}

func TestBuildTagCap(t *testing.T) {
	// Class and room tags come first; the whole list is capped at twelve.
	tags := make([]string, 0, 15)
	for i := 0; i < 15; i++ {
		tags = append(tags, string(rune('a'+i)))
	}
	it := Item{Host: Host{ID: "web1", Address: "10.0.0.11", Device: "server", Room: "R1", Tags: tags}}
	m, err := Build(it, Add{Kind: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := opt(m, "tags")
	if got := strings.Split(v, ","); len(got) != 12 || got[0] != "class:server" || got[1] != "room:R1" || got[11] != "j" {
		t.Errorf("tags = %q", v)
	}
	// No device, room or tags: no tags option at all.
	m, err = Build(Item{Host: Host{ID: "web1", Address: "10.0.0.11"}}, Add{Kind: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := opt(m, "tags"); ok {
		t.Errorf("empty tags option present: %v", m.Opts)
	}
}

func TestBuildIsDeterministic(t *testing.T) {
	// Re-import idempotence rests on this: the same host and check always
	// build the same monitor, name included, so the import finds it
	// already there instead of making a second one.
	it := Item{Host: Host{ID: "web1", Address: "10.0.0.11", Name: "Web", Device: "server",
		Room: "DC 1", Tags: []string{"prod"}}}
	for _, add := range []Add{{Kind: "ping"}, {Kind: "ssh"}, {Kind: "https", Port: 8443}} {
		a, err := Build(it, add)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Build(it, add)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Errorf("Build(%+v) not deterministic:\n%+v\n%+v", add, a, b)
		}
	}
	// A different port is a different check with a different name.
	a, _ := Build(it, Add{Kind: "ssh"})
	b, _ := Build(it, Add{Kind: "ssh", Port: 2222})
	if a.Name == b.Name {
		t.Errorf("ssh and ssh:2222 share the name %q", a.Name)
	}
}

func TestParseThenBuildChain(t *testing.T) {
	// The audit's import shape, at package level: preview rows become
	// monitors; the switch's SNMP check is refused until a secret is named.
	hosts, skipped, err := Parse([]byte(`{"hosts":[
		{"id":"web1","address":"10.0.0.11","device":"server"},
		{"id":"sw1","address":"10.0.0.2","device":"switch"}
	]}`))
	if err != nil || len(skipped) != 0 {
		t.Fatalf("skipped=%+v err=%v", skipped, err)
	}
	var names []string
	for _, h := range hosts {
		for _, add := range h.Suggest {
			m, err := Build(Item{Host: h}, add)
			if add.Kind == "snmp" {
				if err == nil {
					t.Error("snmp without a secret was built")
				}
				continue
			}
			if err != nil {
				t.Fatalf("Build(%s, %+v): %v", h.ID, add, err)
			}
			names = append(names, m.Name)
		}
	}
	if want := []string{"web1-ping", "web1-ssh-22", "sw1-ping"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
}

// A zone address builds targets each check can actually dial: bare for
// ping, bracketed for TCP, %25-escaped inside a URL.
func TestBuildZoneTarget(t *testing.T) {
	it := Item{Host: Host{ID: "ll", Address: "fe80::1%eth0"}}
	for kind, want := range map[string]string{
		"ping":  "fe80::1%eth0",
		"ssh":   "[fe80::1%eth0]:22",
		"https": "https://[fe80::1%25eth0]:443/",
	} {
		m, err := Build(it, Add{Kind: kind})
		if err != nil || m.Target != want {
			t.Errorf("Build(%s) = %q, %v; want %q", kind, m.Target, err, want)
		}
	}
}
