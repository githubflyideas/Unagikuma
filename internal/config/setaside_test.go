package config

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// olderRelease validates like a release that knows neither roundtrip= nor
// the channel kind "carrier-pigeon".
func olderRelease() Options {
	return Options{
		ValidateMonitor: func(m *Monitor) error {
			if _, ok := m.Opts["roundtrip"]; ok {
				return errors.New("unknown option roundtrip")
			}
			return nil
		},
		ValidateChannel: func(kind string, _ map[string]string) error {
			if kind == "carrier-pigeon" {
				return errors.New("unknown channel kind")
			}
			return nil
		},
	}
}

const asideFile = `$FILE revision=2026122401 master=a interval=60s
$SET probe.max-concurrency=8 made.up-later=5
b IN NODE "second" made-up=1
office IN PERIOD "mon-fri 09:00-18:00"
later IN PERIOD "every full moon"
ops IN CHANNEL webhook url=https://hook.example.com/ period=later
bird IN CHANNEL carrier-pigeon to=roof period=office
page IN POLICY chain=bird,ops made-up=2
web 30s IN HTTP https://example.com/ parent=broker policy=page
; the broker everything goes through
broker 30s IN MQTT mq.example.com roundtrip=yes title="Broker" group=core tags=site:bj policy=page ; keep me
probe2 IN QUANTUM q.example.com group=core
all IN COMPOSITE members=web,broker,probe2
night IN MAINT "work" select="group:core" every=sun start=02:00 duration=2h
odd IN MAINT "work" select="group:core" every=sun start=02:00 duration=2h except=broker
public IN STATUSPAGE "Status" select="group:core" made-up=yes
db IN TCP db.example.com:5432
`

func TestLoadUsableKeepsEverythingItCanRead(t *testing.T) {
	if _, _, d := Load("m.conf", []byte(asideFile), olderRelease()); !HasErrors(d) {
		t.Fatal("the test file must not load as a whole")
	}
	f, cfg, aside, diags := LoadUsable("m.conf", []byte(asideFile), olderRelease())
	if cfg == nil {
		t.Fatalf("nothing usable: %v", diags)
	}
	if HasErrors(diags) {
		t.Fatalf("still has errors: %v\n%s", diags, f.Bytes())
	}
	if _, _, d := Load("m.conf", f.Bytes(), olderRelease()); HasErrors(d) {
		t.Fatalf("the usable text does not load by itself: %v", d)
	}
	for _, n := range []string{"web", "broker", "probe2", "all", "db"} {
		if cfg.FindMonitor(n) == nil {
			t.Errorf("monitor %s is gone\n%s", n, f.Bytes())
		}
	}
	if m := cfg.FindMonitor("web"); m.Aside != nil || m.Type != "HTTP" || len(m.Parents) != 1 || m.Policy != "page" {
		t.Errorf("web changed: %+v", m)
	}
	m := cfg.FindMonitor("broker")
	if m.Aside == nil || !strings.Contains(m.Aside.Reason, "roundtrip") || m.Disabled || m.Title != "Broker" || m.Group != "core" || len(m.Tags) != 1 || m.Policy != "page" {
		t.Errorf("stand-in for broker: %+v", m)
	}
	if _, whole, _ := Load("m.conf", []byte(asideFile), Options{}); m.Written != "MQTT" || m.Target != "mq.example.com:1883" || m.DefHash != whole.FindMonitor("broker").DefHash {
		t.Errorf("the stand-in is not recognised as the check it stands for: %+v", m)
	}
	if m := cfg.FindMonitor("probe2"); m.Aside == nil || !strings.Contains(m.Aside.Reason, "QUANTUM") || m.Group != "core" {
		t.Errorf("stand-in for an unknown type: %+v", m)
	}
	if c := cfg.FindChannel("bird"); c == nil || c.Aside == nil || c.Period != "office" {
		t.Errorf("stand-in for the channel: %+v", c)
	}
	if c := cfg.FindChannel("ops"); c == nil || c.Aside != nil || c.Period != "" {
		t.Errorf("a channel whose period cannot be read delivers at any time: %+v", c)
	}
	if p := cfg.FindPolicy("page"); p == nil || strings.Join(p.Chain, ",") != "bird,ops" {
		t.Errorf("policy: %+v", p)
	}
	if len(cfg.Maints) != 1 || cfg.Maints[0].Name != "night" || len(cfg.Maints[0].Monitors) != 2 {
		t.Errorf("maintenance: %+v", cfg.Maints)
	}
	if len(cfg.StatusPages) != 0 {
		t.Error("a status page that cannot be read as written must not be shown")
	}
	if cfg.Tunables.Int("probe.max-concurrency") != 8 {
		t.Error("the known settings of a $SET line are kept")
	}
	got := map[string]bool{}
	for _, a := range aside {
		got[a.Name+"/"+a.Option] = a.Monitor
	}
	want := map[string]bool{"$SET/made.up-later": false, "b/made-up": false, "later/": false, "ops/period": false, "bird/": false,
		"page/made-up": false, "broker/": true, "probe2/": true, "odd/": false, "public/": false}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("set aside:\n got %v\nwant %v", got, want)
	}
	// The lines are those of the file as written: the pages cut the text of
	// a record out of it.
	written := strings.Split(asideFile, "\n")
	lineOf := func(name string, l [2]int) {
		if l[0] < 1 || l[1] > len(written) || !strings.HasPrefix(written[l[0]-1], name+" ") {
			t.Errorf("%s is said to be on lines %v", name, l)
		}
	}
	for _, m := range cfg.Monitors {
		lineOf(m.Name, m.Lines)
	}
	for _, c := range cfg.Channels {
		lineOf(c.Name, c.Lines)
	}
	for _, m := range cfg.Maints {
		lineOf(m.Name, m.Lines)
	}
	// What was written is still there for whoever takes the file over.
	for _, l := range []string{`; broker 30s IN MQTT mq.example.com roundtrip=yes title="Broker"`, "; the broker everything goes through", "; odd IN MAINT"} {
		if !strings.Contains(string(f.Bytes()), l) {
			t.Errorf("lost from the file: %s\n%s", l, f.Bytes())
		}
	}
}

func TestLoadUsableLeavesAGoodFileAlone(t *testing.T) {
	src := "$FILE revision=1 master=a\nweb IN HTTP https://example.com/\n"
	f, cfg, aside, d := LoadUsable("m.conf", []byte(src), olderRelease())
	if cfg == nil || len(aside) != 0 || HasErrors(d) || string(f.Bytes()) != src {
		t.Fatalf("changed a file without errors: %v %v\n%s", aside, d, f.Bytes())
	}
}

// Where nothing says what the rest of the file means, no part is used.
func TestLoadUsableRefusesWhatItCannotJudge(t *testing.T) {
	const rec = "web IN HTTP https://example.com/\n"
	for name, src := range map[string]string{
		"a later syntax":      "$FILE revision=1 master=a\n$VERSION 2\n" + rec,
		"no header":           rec,
		"an unknown section":  "$FILE revision=1 master=a\n$WHENEVER x\n" + rec,
		"a reserved section":  "$FILE revision=1 master=a\n$HOLIDAYS cn\n" + rec,
		"an open bracket":     "$FILE revision=1 master=a\nx IN HTTP ( https://example.com/\n" + rec,
		"a policy of nothing": "$FILE revision=1 master=a\np IN POLICY mode=all\n" + rec,
		"not text":            "$FILE revision=1 master=a\n\xff\xfe\n" + rec,
		"empty":               "",
	} {
		if _, cfg, _, d := LoadUsable("m.conf", []byte(src), olderRelease()); cfg != nil || !HasErrors(d) {
			t.Errorf("%s: used a part of the file (%v)", name, d)
		}
	}
}

// A stand-in may itself fail on an option it keeps; it then keeps only its
// name, and a second record of the same name goes.
func TestLoadUsableStandInWithBadCommonOptions(t *testing.T) {
	src := "$FILE revision=1 master=a\r\nx 7parsecs IN MQTT mq title=\"\" group=g ( roundtrip=yes\r\n  parent=nobody )\r\nx IN TCP a:1\r\ny IN HTTP https://example.com/ parent=x\r\n"
	f, cfg, aside, d := LoadUsable("m.conf", []byte(src), olderRelease())
	if cfg == nil {
		t.Fatal(d)
	}
	if len(cfg.Monitors) != 2 || cfg.FindMonitor("x").Aside == nil || cfg.FindMonitor("y").Aside != nil || len(aside) != 2 {
		t.Fatalf("%+v\n%s", aside, f.Bytes())
	}
	for _, l := range strings.Split(strings.TrimSuffix(string(f.Bytes()), "\r\n"), "\r\n") {
		if strings.ContainsAny(l, "\r\n") {
			t.Fatalf("mixed line ends: %q", l)
		}
	}
}

func TestLoadUsablePausedStaysPaused(t *testing.T) {
	src := "$FILE revision=1 master=a\nx IN MQTT mq roundtrip=yes disabled=yes\n"
	if _, cfg, _, _ := LoadUsable("m.conf", []byte(src), olderRelease()); cfg == nil || !cfg.FindMonitor("x").Disabled {
		t.Fatal("a paused check must stay paused")
	}
}

// A file with thousands of unreadable records is judged in a few passes.
func TestLoadUsableManyUnreadable(t *testing.T) {
	var b strings.Builder
	b.WriteString("$FILE revision=1 master=a\n")
	for i := range 3000 {
		fmt.Fprintf(&b, "m%d IN MQTT mq%d.example.com roundtrip=yes\n", i, i)
	}
	_, cfg, aside, d := LoadUsable("m.conf", []byte(b.String()), olderRelease())
	if cfg == nil || len(aside) != 3000 {
		t.Fatal(len(aside), len(d))
	}
}

// A variable that only the machine with the file may read is this machine's
// matter: the rest of the file runs, and the advice is not to upgrade.
func TestLoadUsableVariableOfAnotherMachine(t *testing.T) {
	src := "$FILE revision=1 master=a\nx IN HTTP https://example.com/ bearer=${env:TOKEN}\ny IN HTTP https://example.org/\n"
	_, cfg, aside, d := LoadUsable("m.conf", []byte(src), Options{})
	if cfg == nil || len(aside) != 1 || cfg.FindMonitor("y").Aside != nil {
		t.Fatal(aside, d)
	}
	if a := cfg.FindMonitor("x").Aside.Advice(); strings.Contains(a, "upgrade") || !strings.Contains(a, "--allow-env") {
		t.Fatal(a)
	}
}
