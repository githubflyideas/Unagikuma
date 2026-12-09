package probe

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// With NoLocal set, a name that resolves to this machine is refused
// before any connection, however the check is written.
func TestNoLocalRefusesNameResolvingHere(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	defer func(f func(context.Context, string, string) ([]netip.Addr, error)) { lookupNetIP = f }(lookupNetIP)
	lookupNetIP = func(_ context.Context, _, _ string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	r := Run(context.Background(), Spec{Type: "HTTP", Target: "http://elsewhere.example:" + port + "/",
		Opts: map[string]string{NoLocal: "yes"}, Timeout: 3 * time.Second})
	if hits.Load() != 0 || r.Vote == VoteOK {
		t.Fatalf("connected here anyway: hits=%d result=%+v", hits.Load(), r)
	}
	// Without the guard the same name is checked as written.
	r = Run(context.Background(), Spec{Type: "HTTP", Target: "http://elsewhere.example:" + port + "/",
		Timeout: 3 * time.Second})
	if hits.Load() != 1 || r.Vote != VoteOK {
		t.Fatalf("unguarded check: hits=%d result=%+v", hits.Load(), r)
	}
}

// With NoLocal set, a redirect onto this machine is refused at the
// second hop; the first hop, on the local network, is checked.
func TestNoLocalRefusesRedirectHere(t *testing.T) {
	lan := lanIPv4(t)
	var secretHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:"+strconv.Itoa(r.Context().Value(portKey{}).(int))+"/secret", http.StatusFound)
	})
	mux.HandleFunc("/secret", func(w http.ResponseWriter, r *http.Request) {
		secretHits.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: mux, BaseContext: func(net.Listener) context.Context {
		return context.WithValue(context.Background(), portKey{}, port)
	}}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	target := "http://" + net.JoinHostPort(lan, strconv.Itoa(port)) + "/start"
	if c, err := net.DialTimeout("tcp", net.JoinHostPort(lan, strconv.Itoa(port)), time.Second); err != nil {
		t.Skipf("the LAN address is not reachable from here: %v", err)
	} else {
		_ = c.Close()
	}
	r := Run(context.Background(), Spec{Type: "HTTP", Target: target,
		Opts: map[string]string{NoLocal: "yes"}, Timeout: 3 * time.Second})
	if secretHits.Load() != 0 || r.Vote == VoteOK {
		t.Fatalf("redirect reached this machine: hits=%d result=%+v", secretHits.Load(), r)
	}
	r = Run(context.Background(), Spec{Type: "HTTP", Target: target, Timeout: 3 * time.Second})
	if secretHits.Load() != 1 || r.Vote != VoteOK {
		t.Fatalf("unguarded redirect: hits=%d result=%+v", secretHits.Load(), r)
	}
}

type portKey struct{}

func lanIPv4(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip("no interface addresses")
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.IsPrivate() {
			return n.IP.String()
		}
	}
	t.Skip("no private address to start the redirect from")
	return ""
}

// A DOMAIN check's own servers and a DOCKER check's socket are on this
// machine or named by the record: NoLocal refuses both before dialling.
func TestNoLocalRefusesDomainServersAndDocker(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"events":[{"eventAction":"expiration","eventDate":"2030-01-01T00:00:00Z"}]}`))
	}))
	defer srv.Close()
	r := Run(context.Background(), Spec{Type: "DOMAIN", Target: "example.com",
		Opts: map[string]string{NoLocal: "yes", "rdap": srv.URL + "/"}, Timeout: 3 * time.Second})
	if hits.Load() != 0 || r.Vote == VoteOK {
		t.Fatalf("rdap reached this machine: hits=%d result=%+v", hits.Load(), r)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			hits.Add(1)
			_ = c.Close()
		}
	}()
	r = Run(context.Background(), Spec{Type: "DOMAIN", Target: "example.com",
		Opts: map[string]string{NoLocal: "yes", "whois": ln.Addr().String()}, Timeout: 3 * time.Second})
	if hits.Load() != 0 || r.Vote == VoteOK {
		t.Fatalf("whois reached this machine: hits=%d result=%+v", hits.Load(), r)
	}
	r = Run(context.Background(), Spec{Type: "DOCKER", Target: "web",
		Opts: map[string]string{NoLocal: "yes"}, Timeout: 3 * time.Second})
	if r.Vote == VoteOK || !(strings.Contains(r.Detail, "does not aim at it") || strings.Contains(r.Detail, "Docker socket")) {
		t.Fatalf("docker under NoLocal: %+v", r)
	}
}
