package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
	"golang.org/x/net/proxy"
)

// How a domain's registry is reached. Every other check tests the path it
// names, so the environment's proxy is never used for it. A registry lookup
// tests no path: it goes out the way everything of this server goes out,
// through HTTPS_PROXY (with NO_PROXY) when that is set. proxy= names a
// proxy of the monitor's own, and proxy=none goes without any.

const (
	proxyNone, proxyEnv = "none", "env"
	proxyLookup         = time.Second // for asking what a name stands for before a proxy is
)

func validateRegistryProxy(p string) error {
	if p == "" || p == proxyNone || p == proxyEnv {
		return nil
	}
	u, err := url.Parse(p)
	if err == nil && u.Hostname() != "" {
		switch u.Scheme {
		case "http", "https", "socks5", "socks5h":
			return nil
		}
	}
	return errors.New("proxy must be a URL like http://proxy:3128 or socks5://proxy:1080, env, or none")
}

// registryNet reaches registries for one check.
type registryNet struct {
	o     opts
	own   *url.URL                         // proxy=
	env   func(*url.URL) (*url.URL, error) // the environment's, nil with proxy= or none
	envAt string                           // the address of the one in use: the operator's word, not a peer's
	used  string                           // what the result names, without a password
}

func newRegistryNet(o opts) *registryNet {
	n := &registryNet{o: o}
	switch p := o.str("proxy", proxyEnv); p {
	case proxyNone:
	case "", proxyEnv:
		n.env = httpproxy.FromEnvironment().ProxyFunc()
	default:
		n.own, _ = url.Parse(p)
	}
	return n
}

// proxyFor is the proxy a registry is asked through, nil for none. What a
// proxy connects to is out of the reach of the guard on the dial, so the
// guard judges the name here: as written, and as it resolves where this
// machine can tell. A network whose names only the proxy knows is fine.
func (n *registryNet) proxyFor(ctx context.Context, u *url.URL) (*url.URL, error) {
	via := n.own
	if n.env != nil {
		var err error
		if via, err = n.env(u); err != nil {
			return nil, errors.New("HTTPS_PROXY is not a usable address")
		}
	}
	if via == nil {
		return nil, nil
	}
	lctx, cancel := context.WithTimeout(ctx, proxyLookup)
	defer cancel()
	var dns *net.DNSError
	if _, err := resolve(lctx, u.Hostname(), n.o); err != nil && !errors.As(err, &dns) && lctx.Err() == nil {
		return nil, err
	}
	if n.env != nil {
		n.envAt = proxyAddr(via)
	}
	n.used = via.Scheme + "://" + via.Host
	return via, nil
}

func proxyAddr(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
		if port == "" {
			port = "1080"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// dial connects to a registry or to the proxy in front of it.
func (n *registryNet) dial(ctx context.Context, _, addr string) (net.Conn, error) {
	if n.envAt != "" && strings.EqualFold(addr, n.envAt) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}
	return dialGuarded(ctx, addr, n.o)
}

func (n *registryNet) client() *http.Client {
	return &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 10 * time.Second,
		DialContext:         n.dial,
		Proxy:               func(r *http.Request) (*url.URL, error) { return n.proxyFor(r.Context(), r.URL) },
		OnProxyConnectResponse: func(_ context.Context, _ *url.URL, req *http.Request, resp *http.Response) error {
			if resp.StatusCode != http.StatusOK {
				return proxyRefused(req.Host, resp)
			}
			return nil
		},
	}}
}

func proxyRefused(addr string, resp *http.Response) error {
	if resp.StatusCode == http.StatusProxyAuthRequired {
		return errors.New("the proxy asks for a user and password, or does not accept the ones in proxy= (HTTP 407)")
	}
	return fmt.Errorf("the proxy refused to connect to %s: HTTP %d", addr, resp.StatusCode)
}

// connect opens a connection for WHOIS: straight, or through the proxy,
// which many allow for port 443 alone.
func (n *registryNet) connect(ctx context.Context, addr string) (net.Conn, error) {
	via, err := n.proxyFor(ctx, &url.URL{Scheme: "https", Host: addr})
	if err != nil {
		return nil, err
	}
	if via == nil {
		return dialGuarded(ctx, addr, n.o)
	}
	conn, err := n.dial(ctx, "tcp", proxyAddr(via))
	if err != nil {
		return nil, fmt.Errorf("proxy: %v", rootErr(err))
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if out, err := throughProxy(ctx, conn, via, addr); err == nil {
		return out, nil
	} else {
		_ = conn.Close()
		return nil, err
	}
}

// throughProxy asks the proxy at the other end of conn for addr.
func throughProxy(ctx context.Context, conn net.Conn, via *url.URL, addr string) (net.Conn, error) {
	pass, _ := via.User.Password()
	if strings.HasPrefix(via.Scheme, "socks5") {
		var auth *proxy.Auth
		if via.User != nil {
			auth = &proxy.Auth{User: via.User.Username(), Password: pass}
		}
		d, err := proxy.SOCKS5("tcp", proxyAddr(via), auth, dialed{conn})
		if err != nil {
			return nil, err
		}
		c, err := d.(proxy.ContextDialer).DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("the proxy refused to connect to %s: %v", addr, rootErr(err))
		}
		return c, nil
	}
	if via.Scheme == "https" {
		tc := tls.Client(conn, &tls.Config{ServerName: via.Hostname(), MinVersion: tls.VersionTLS12})
		if err := tc.HandshakeContext(ctx); err != nil {
			return nil, fmt.Errorf("proxy: %v", rootErr(err))
		}
		conn = tc
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr, Header: http.Header{"User-Agent": {"unagikuma"}}}
	if via.User != nil {
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(via.User.Username()+":"+pass)))
	}
	if err := req.Write(conn); err != nil {
		return nil, fmt.Errorf("proxy: %v", rootErr(err))
	}
	// The head of the answer, and not a byte more: what follows is WHOIS.
	br := bufio.NewReaderSize(io.LimitReader(conn, 64<<10), 4096)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		return nil, errors.New("the proxy did not answer as an HTTP proxy")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, proxyRefused(addr, resp)
	}
	return &buffered{Conn: conn, br: br}, nil
}

// buffered is a connection of which some bytes were read ahead. A WHOIS
// server speaks only after it was asked, so there are none as a rule.
type buffered struct {
	net.Conn
	br *bufio.Reader
}

func (b *buffered) Read(p []byte) (int, error) {
	if b.br.Buffered() > 0 {
		return b.br.Read(p[:min(len(p), b.br.Buffered())])
	}
	return b.Conn.Read(p)
}

// dialed hands a connection that is open already to a dialer that wants to
// open one.
type dialed struct{ conn net.Conn }

func (d dialed) Dial(string, string) (net.Conn, error) { return d.conn, nil }
func (d dialed) DialContext(context.Context, string, string) (net.Conn, error) {
	return d.conn, nil
}
