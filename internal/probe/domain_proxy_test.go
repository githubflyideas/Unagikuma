package probe

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// proxied is a network that only a proxy leads out of: its names resolve
// nowhere but there.
type proxied struct {
	hosts map[string]string // name:port → the real address
	auth  string            // "user:password" wanted, "" for none
	mu    sync.Mutex
	asked []string
}

func (p *proxied) log(s string) { p.mu.Lock(); p.asked = append(p.asked, s); p.mu.Unlock() }
func (p *proxied) seen() string { p.mu.Lock(); defer p.mu.Unlock(); return strings.Join(p.asked, " ") }

func (p *proxied) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.log(r.Method + ":" + r.Host)
	if p.auth != "" && r.Header.Get("Proxy-Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte(p.auth)) {
		w.WriteHeader(http.StatusProxyAuthRequired)
		return
	}
	host := r.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	real, ok := p.hosts[host]
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Method != http.MethodConnect {
		out, err := http.Get("http://" + real + r.URL.Path)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer out.Body.Close()
		w.WriteHeader(out.StatusCode)
		_, _ = io.Copy(w, out.Body)
		return
	}
	up, err := net.Dial("tcp", real)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	c, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
	go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
	_, _ = io.Copy(c, up)
	_ = c.Close()
}

// socks is a SOCKS5 server without sign-in over the same network.
func (p *proxied) socks(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			b := make([]byte, 300)
			_, _ = io.ReadFull(c, b[:2])
			_, _ = io.ReadFull(c, b[:b[1]])
			_, _ = c.Write([]byte{5, 0})
			_, _ = io.ReadFull(c, b[:5])
			n := int(b[4])
			_, _ = io.ReadFull(c, b[5:5+n+2])
			host := fmt.Sprintf("%s:%d", b[5:5+n], binary.BigEndian.Uint16(b[5+n:]))
			p.log("SOCKS:" + host)
			up, err := net.Dial("tcp", p.hosts[host])
			if err != nil {
				_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
				return
			}
			_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
			go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
			_, _ = io.Copy(c, up)
		}()
	}
}

func TestDomainThroughProxy(t *testing.T) {
	expires := time.Now().Add(400 * 24 * time.Hour).UTC().Format(time.RFC3339)
	rdap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns.json":
			fmt.Fprint(w, `{"services":[[["test"],["http://rdap.registry.invalid/"]],[["evil"],["http://169.254.169.254/"]],[["here"],["http://127.0.0.1:9/"]]]}`)
		case "/domain/shop.test":
			fmt.Fprintf(w, `{"events":[{"eventAction":"expiration","eventDate":%q}]}`, expires)
		default:
			http.NotFound(w, r)
		}
	}))
	defer rdap.Close()
	whois, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer whois.Close()
	go func() {
		for {
			c, err := whois.Accept()
			if err != nil {
				return
			}
			q, _ := bufio.NewReader(c).ReadString('\n')
			switch strings.TrimSpace(q) {
			case "old":
				_, _ = io.WriteString(c, "refer: whois.old.invalid\r\n")
			case "shop.old":
				_, _ = io.WriteString(c, "Registry Expiry Date: "+expires+"\r\n")
			}
			_ = c.Close()
		}
	}()
	web := rdap.Listener.Addr().String()
	network := map[string]string{"iana.invalid:80": web, "rdap.registry.invalid:80": web, "whois.iana.invalid:43": whois.Addr().String(), "whois.old.invalid:43": whois.Addr().String()}
	defer func(u, w string) { rdapBootstrapURL, ianaWhois = u, w }(rdapBootstrapURL, ianaWhois)
	rdapBootstrapURL, ianaWhois = "http://iana.invalid/dns.json", "whois.iana.invalid:43"

	check := func(t *testing.T, domain string, opts map[string]string) Result {
		t.Helper()
		bootstrap.Lock()
		bootstrap.services = nil
		bootstrap.Unlock()
		s := Spec{Name: "d", Type: "DOMAIN", Target: domain, Timeout: 5 * time.Second, Opts: opts}
		if err := Validate(s); err != nil {
			t.Fatal(err)
		}
		return Run(context.Background(), s)
	}
	start := func(t *testing.T, auth string) (*proxied, string) {
		p := &proxied{hosts: network, auth: auth}
		srv := httptest.NewServer(p)
		t.Cleanup(srv.Close)
		return p, srv.Listener.Addr().String()
	}
	quiet := func(t *testing.T) {
		for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "ALL_PROXY"} {
			t.Setenv(k, "")
		}
	}
	want := func(t *testing.T, r Result, p *proxied, asked ...string) {
		t.Helper()
		if r.Vote != VoteOK || r.Metrics["domain.days"] < 390 {
			t.Fatalf("%s/%s: %s", r.Vote, r.Reason, r.Detail)
		}
		if !strings.Contains(r.Evidence.Peer, " through ") {
			t.Errorf("the result does not name the proxy: %q", r.Evidence.Peer)
		}
		if got := p.seen(); got != strings.Join(asked, " ") {
			t.Errorf("the proxy was asked for %q", got)
		}
	}

	t.Run("without a proxy nothing is reached", func(t *testing.T) {
		quiet(t)
		if r := check(t, "shop.test", nil); r.Reason != ReasonRegistry {
			t.Errorf("%s: %s", r.Reason, r.Detail)
		}
	})
	t.Run("the environment's", func(t *testing.T) {
		quiet(t)
		p, at := start(t, "")
		t.Setenv("HTTP_PROXY", "http://"+at)
		t.Setenv("HTTPS_PROXY", "http://"+at)
		// NoLocal is what every saved check carries: the proxy an operator
		// set may be on this machine all the same.
		want(t, check(t, "shop.test", map[string]string{NoLocal: "yes"}), p, "GET:iana.invalid", "GET:rdap.registry.invalid")
	})
	t.Run("the environment's, over WHOIS", func(t *testing.T) {
		quiet(t)
		p, at := start(t, "")
		t.Setenv("HTTPS_PROXY", "http://"+at)
		want(t, check(t, "shop.old", nil), p, "CONNECT:whois.iana.invalid:43", "CONNECT:whois.old.invalid:43")
	})
	t.Run("not for NO_PROXY, nor with proxy=none", func(t *testing.T) {
		quiet(t)
		p, at := start(t, "")
		t.Setenv("HTTP_PROXY", "http://"+at)
		t.Setenv("HTTPS_PROXY", "http://"+at)
		check(t, "shop.test", map[string]string{"proxy": "none"})
		t.Setenv("NO_PROXY", "*")
		check(t, "shop.test", nil)
		if p.seen() != "" {
			t.Errorf("the proxy was asked for %q", p.seen())
		}
	})
	t.Run("the monitor's own, with a sign-in", func(t *testing.T) {
		quiet(t)
		p, at := start(t, "mon:s3cret")
		want(t, check(t, "shop.test", map[string]string{"proxy": "http://mon:s3cret@" + at}), p, "GET:iana.invalid", "GET:rdap.registry.invalid")
		r := check(t, "shop.old", map[string]string{"proxy": "http://mon:s3cret@" + at})
		if r.Vote != VoteOK || strings.Contains(r.Evidence.Peer+r.Detail, "s3cret") {
			t.Errorf("%s: %s, %s", r.Reason, r.Detail, r.Evidence.Peer)
		}
		if r = check(t, "shop.old", map[string]string{"proxy": "http://" + at}); r.Reason != ReasonRegistry || !strings.Contains(r.Detail, "407") {
			t.Errorf("%s: %s", r.Reason, r.Detail)
		}
	})
	t.Run("SOCKS", func(t *testing.T) {
		quiet(t)
		p := &proxied{hosts: network}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		go p.socks(l)
		want(t, check(t, "shop.test", map[string]string{"proxy": "socks5://" + l.Addr().String()}), p, "SOCKS:iana.invalid:80", "SOCKS:rdap.registry.invalid:80")
		if r := check(t, "shop.old", map[string]string{"proxy": "socks5://" + l.Addr().String()}); r.Vote != VoteOK {
			t.Errorf("%s: %s", r.Reason, r.Detail)
		}
	})
	t.Run("no way around the guard", func(t *testing.T) {
		quiet(t)
		p, at := start(t, "")
		p.hosts = map[string]string{"iana.invalid:80": web, "169.254.169.254:80": web, "127.0.0.1:9": web}
		own := func(kv ...string) map[string]string {
			o := map[string]string{"proxy": "http://" + at}
			for i := 0; i < len(kv); i += 2 {
				o[kv[i]] = kv[i+1]
			}
			return o
		}
		// What a registry's file names, and what the monitor names.
		check(t, "shop.evil", own())
		check(t, "shop.test", own("rdap", "http://169.254.169.254/"))
		check(t, "shop.test", own("whois", "169.254.169.254:80"))
		if s := p.seen(); strings.Contains(s, "169.254") {
			t.Errorf("the metadata address was asked for through the proxy: %s", s)
		}
		t.Setenv("HTTP_PROXY", "http://"+at)
		check(t, "shop.here", map[string]string{NoLocal: "yes"})
		if s := p.seen(); strings.Contains(s, "127.0.0.1") {
			t.Errorf("this machine was asked for through the proxy: %s", s)
		}
		// A proxy on this machine is refused to a check that may not reach it.
		if r := check(t, "shop.test", own(NoLocal, "yes")); r.Vote == VoteOK {
			t.Error("a check without the right reached a proxy on this machine")
		}
	})
	t.Run("proxies that misbehave", func(t *testing.T) {
		quiet(t)
		for name, peer := range map[string]func(net.Conn){
			"silent": func(c net.Conn) { time.Sleep(3 * time.Second) },
			"no HTTP": func(c net.Conn) {
				_, _ = c.Read(make([]byte, 4096))
				_, _ = io.WriteString(c, "SSH-2.0-x\r\n")
			},
			"endless head": func(c net.Conn) {
				_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n")
				for range 1 << 16 {
					if _, err := io.WriteString(c, "X-A: "+strings.Repeat("a", 1000)+"\r\n"); err != nil {
						return
					}
				}
			},
		} {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				for {
					c, err := l.Accept()
					if err != nil {
						return
					}
					go func() { defer c.Close(); peer(c) }()
				}
			}()
			begin := time.Now()
			r := Run(context.Background(), Spec{Type: "DOMAIN", Target: "shop.old", Timeout: time.Second, Opts: map[string]string{"proxy": "http://" + l.Addr().String(), "whois": "whois.old.invalid"}})
			if r.Reason != ReasonRegistry || time.Since(begin) > 2*time.Second {
				t.Errorf("%s: %s after %s: %s", name, r.Reason, time.Since(begin), r.Detail)
			}
			_ = l.Close()
		}
	})
	for _, bad := range []string{"proxy", "10.0.0.1:3128", "ftp://p:21", "http://", "http://[::1"} {
		if Validate(Spec{Type: "DOMAIN", Target: "example.com", Opts: map[string]string{"proxy": bad}}) == nil {
			t.Errorf("proxy=%s is accepted", bad)
		}
	}
}
