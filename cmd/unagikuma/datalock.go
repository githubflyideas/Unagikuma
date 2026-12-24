package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/githubflyideas/unagikuma/internal/app"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Several installations on one machine: each is a directory of its own.
// Starting the program in another directory (or with another --data)
// gives another installation; its port is found by itself.

var heldLock *os.File // the data directory's lock, held until exit

// closeDataLock releases the data directory so another server can start.
func closeDataLock() {
	if heldLock != nil {
		_ = heldLock.Close()
		heldLock = nil
	}
}

const (
	lockFile     = "unagikuma.lock"
	portFile     = app.PortFile // the port this installation found for itself
	portPrevFile = app.PortPrevFile
	portMissFile = app.PortMissFile
	defaultPort  = 8077
	lastAutoPort = 8099
)

// homeWait is how long a start waits for this installation's own port: the
// program that is just ending, or a restart, holds it for a moment. A
// variable for tests.
var homeWait = 5 * time.Second

// listenAuto takes the address the person asked for (explicit: exactly
// that, or an error), or else this installation's own port.
//
// The first start takes the first free port from 8077 on and remembers it:
// nobody has the address yet. From then on the port belongs to the
// installation. Nodes, push jobs, bookmarks and proxies have it, so when
// another program holds it at a start, the console answers on another one
// for now, the checks run, and home is the port to go back to; nothing is
// saved. Moving for good, as this did before, cut off a whole cluster
// without a word.
func listenAuto(data, addr string, explicit bool) (l net.Listener, home int, err error) {
	if explicit {
		if l, err = net.Listen("tcp", addr); err != nil && portTaken(err) {
			err = fmt.Errorf("port %s is already in use: stop the other program or choose another address with --listen", addr)
		}
		return l, 0, err
	}
	host := ""
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	at := func(p int) (net.Listener, error) { return net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(p))) }
	saved := func(name string) int {
		if p := readPortFile(filepath.Join(data, name)); p > 0 && p < 65536 {
			return p
		}
		return 0
	}
	remember := func(name string, p int) {
		_ = os.WriteFile(filepath.Join(data, name), []byte(strconv.Itoa(p)+"\n"), 0o600)
	}
	wanted, before := saved(portFile), saved(portPrevFile)
	if wanted == 0 && fileExists(filepath.Join(data, "core.db")) {
		wanted = defaultPort // it has run before, on the port nobody wrote down
	}
	if wanted > 0 {
		for end := time.Now().Add(homeWait); ; time.Sleep(200 * time.Millisecond) {
			if l, err = at(wanted); err == nil {
				// A change that worked needs no way back.
				remember(portFile, wanted)
				_ = os.Remove(filepath.Join(data, portPrevFile))
				_ = os.Remove(filepath.Join(data, portMissFile))
				return l, 0, nil
			}
			if !portTaken(err) || time.Now().After(end) {
				break
			}
		}
		// A port just changed in the web UI that cannot be had: nobody has
		// the new address, so the one before stays.
		if before > 0 {
			if l, perr := at(before); perr == nil {
				remember(portFile, before)
				remember(portMissFile, wanted)
				_ = os.Remove(filepath.Join(data, portPrevFile))
				return l, 0, nil
			}
		}
	}
	for i := 0; i <= lastAutoPort-defaultPort; i++ {
		p := defaultPort + i
		if wanted > 0 {
			// From the far end: the near ports are those that other
			// installations here chose for good.
			p = lastAutoPort - i
		}
		if l, err = at(p); err == nil {
			if wanted == 0 {
				remember(portFile, p)
			}
			return l, wanted, nil
		}
	}
	if !portTaken(err) {
		return nil, 0, err
	}
	return nil, 0, fmt.Errorf("ports %d to %d are all in use: choose an address with --listen", defaultPort, lastAutoPort)
}

// homeRetry is how often a server on another port tries its own again. A
// variable for tests.
var homeRetry = 5 * time.Second

// returnHome serves on this installation's own port too, as soon as the
// program that holds it is gone. The port in use meanwhile stays open until
// the next start: the browser that is on it, and the nodes that were told
// about it, are not cut off. wanted is 0 once the port was given up in the
// web UI.
func returnHome(ctx context.Context, addr string, wanted func() int, serve func(net.Listener)) {
	t := time.NewTicker(homeRetry)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if wanted() == 0 {
			return
		}
		if l, err := net.Listen("tcp", addr); err == nil {
			serve(l)
			return
		}
	}
}

// portTaken reports whether a listen failed because the port is not to be
// had, not because the address is wrong. Windows also refuses the ports it
// reserves for itself (access denied).
func portTaken(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.EACCES) || errors.Is(err, wsaAddrInUse) || errors.Is(err, wsaAccess)
}

// The Windows socket errors, which syscall does not map to the two above.
const (
	wsaAccess    = syscall.Errno(10013)
	wsaAddrInUse = syscall.Errno(10048)
)

func readPortFile(p string) int {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
