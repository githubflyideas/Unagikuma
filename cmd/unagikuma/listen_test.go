package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// taken holds a free port, as another program would.
func taken(t *testing.T) (int, func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	return p, func() { l.Close() }
}

func quickHome(t *testing.T) {
	old := homeWait
	homeWait = 300 * time.Millisecond
	t.Cleanup(func() { homeWait = old })
}

func save(t *testing.T, dir, name string, p int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strconv.Itoa(p)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func portOf(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }

// The first start finds a free port and remembers it, 8077 included: a
// second installation started before this one must not take its place.
func TestFirstStartRemembersItsPort(t *testing.T) {
	dir := t.TempDir()
	l, home, err := listenAuto(dir, "127.0.0.1:8077", false)
	if err != nil {
		t.Skip(err) // every port of the range is taken on this machine
	}
	defer l.Close()
	if home != 0 || readPortFile(filepath.Join(dir, portFile)) != portOf(l) {
		t.Fatalf("on %d, remembered %d, home %d", portOf(l), readPortFile(filepath.Join(dir, portFile)), home)
	}
}

// An installation whose port is taken at a start answers elsewhere for now
// and keeps its port: nodes, push jobs and bookmarks have that address, and
// the next start must be on it again.
func TestTakenPortIsNotGivenUp(t *testing.T) {
	quickHome(t)
	dir := t.TempDir()
	p, free := taken(t)
	defer free()
	save(t, dir, portFile, p)
	l, home, err := listenAuto(dir, "127.0.0.1:8077", false)
	if err != nil {
		t.Fatal(err)
	}
	if portOf(l) == p || home != p {
		t.Fatalf("on %d, home %d, want home %d", portOf(l), home, p)
	}
	l.Close()
	if got := readPortFile(filepath.Join(dir, portFile)); got != p {
		t.Fatalf("the port was changed to %d for good", got)
	}
	free()
	l, home, err = listenAuto(dir, "127.0.0.1:8077", false)
	if err != nil || portOf(l) != p || home != 0 {
		t.Fatalf("not back on %d: %v", p, err)
	}
	l.Close()
}

// The program that is just ending holds the port for a moment.
func TestPortFreedDuringTheStartIsUsed(t *testing.T) {
	old := homeWait
	homeWait = 5 * time.Second
	defer func() { homeWait = old }()
	dir := t.TempDir()
	p, free := taken(t)
	save(t, dir, portFile, p)
	time.AfterFunc(400*time.Millisecond, free)
	l, home, err := listenAuto(dir, "127.0.0.1:8077", false)
	if err != nil || portOf(l) != p || home != 0 {
		t.Fatalf("home %d, %v", home, err)
	}
	l.Close()
}

// A port changed in the web UI that cannot be had goes back to the one
// before, for good and with a note; once a change has worked, the port
// before it is forgotten and is not fallen back to months later.
func TestChangedPortThatIsTakenGoesBack(t *testing.T) {
	quickHome(t)
	dir := t.TempDir()
	wanted, free := taken(t)
	defer free()
	before, freeBefore := taken(t)
	freeBefore()
	save(t, dir, portFile, wanted)
	save(t, dir, portPrevFile, before)
	l, home, err := listenAuto(dir, "127.0.0.1:8077", false)
	if err != nil || portOf(l) != before || home != 0 {
		t.Fatalf("home %d, %v", home, err)
	}
	l.Close()
	if readPortFile(filepath.Join(dir, portFile)) != before || readPortFile(filepath.Join(dir, portMissFile)) != wanted {
		t.Fatal("the change that failed is not recorded")
	}

	free()
	save(t, dir, portFile, wanted)
	save(t, dir, portPrevFile, before)
	if l, _, err = listenAuto(dir, "127.0.0.1:8077", false); err != nil || portOf(l) != wanted {
		t.Fatal(err)
	}
	l.Close()
	if fileExists(filepath.Join(dir, portPrevFile)) || fileExists(filepath.Join(dir, portMissFile)) {
		t.Fatal("the port before a change that worked is still kept")
	}
}

// A port given on the command line is that port or an error that names it.
func TestExplicitPortIsExact(t *testing.T) {
	p, free := taken(t)
	defer free()
	addr := "127.0.0.1:" + strconv.Itoa(p)
	if _, _, err := listenAuto(t.TempDir(), addr, true); err == nil || !strings.Contains(err.Error(), "already in use") || !strings.Contains(err.Error(), addr) {
		t.Fatal(err)
	}
}

// An address this machine does not have is not "all ports are in use".
func TestListenErrorIsNamed(t *testing.T) {
	quickHome(t)
	if _, _, err := listenAuto(t.TempDir(), "192.0.2.77:8077", false); err == nil || !strings.Contains(err.Error(), "192.0.2.77") {
		t.Fatal(err)
	}
}
