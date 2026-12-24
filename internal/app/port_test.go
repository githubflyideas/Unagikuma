package app

import (
	"errors"
	"os"
	"testing"
)

// The port is saved for the next start, only when it may be changed here.
func TestSetPort(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	a.opts.Listen = "127.0.0.1:18765"
	if err := a.SetPort(80); err == nil {
		t.Fatal("a port below 1024 was saved")
	}
	if err := a.SetPort(18766); err != nil {
		t.Fatal(err)
	}
	if pi := a.PortInfo(); pi.Current != 18765 || pi.Next != 18766 {
		t.Fatalf("standing: %+v", pi)
	}
	a.opts.PortFixed = true
	if err := a.SetPort(18767); !errors.Is(err, ErrPortFixed) {
		t.Fatalf("a port set with --listen changed: %v", err)
	}
}

// While another program holds this installation's port the pages say so,
// choosing the port of the day makes it this installation's own, and a
// return to the own port ends it.
func TestPortHeldByAnotherProgram(t *testing.T) {
	a, _, _, _ := newApp(t, testConfig)
	defer a.Store().Close()
	a.opts.Listen = "127.0.0.1:18765"
	a.portHome.Store(18764)
	if err := os.WriteFile(a.dataPath(PortFile), []byte("18764\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pi := a.PortInfo(); pi.Home != 18764 || pi.Current != 18765 || pi.Next != 0 {
		t.Fatalf("%+v", pi)
	}
	a.PortReturned()
	if pi := a.PortInfo(); pi.Home != 0 || pi.Current != 18764 || pi.Next != 0 || a.ListenAddr() != "127.0.0.1:18764" {
		t.Fatalf("%+v", pi)
	}

	a.listen.Store(nil)
	a.portHome.Store(18764)
	if err := a.SetPort(18765); err != nil {
		t.Fatal(err)
	}
	if pi := a.PortInfo(); pi.Home != 0 || pi.Current != 18765 || pi.Next != 0 || readPort(a.dataPath(PortFile)) != 18765 {
		t.Fatalf("%+v", pi)
	}
}

// The port the start could not have reaches the pages and the alert.
func TestPortHomeOption(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/monitors.conf", []byte(testConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{DataDir: dir, Instance: "test", Listen: "127.0.0.1:18765", PortHome: 18764})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	if a.PortInfo().Home != 18764 {
		t.Fatalf("%+v", a.PortInfo())
	}
}
