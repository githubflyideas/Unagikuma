package notify

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func sendDefault(ch Channel) Attempt {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return (&Sender{}).Send(ctx, ch, aProblem("en"))
}

// A channel with proxy= goes through it, and only that channel does.
func TestChannelProxy(t *testing.T) {
	var mu sync.Mutex
	var gotURL, gotAuth, gotBody string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotURL, gotAuth, gotBody = r.URL.String(), r.Header.Get("Proxy-Authorization"), string(b)
		mu.Unlock()
		io.WriteString(w, `{"ok":true}`)
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	pu.User = url.UserPassword("pxuser", "PX-secret-9f3a")

	ch := Channel{Name: "w", Kind: "webhook", Opts: map[string]string{"url": "http://hooks.example.invalid/in/abc", "proxy": pu.String()}}
	a := sendDefault(ch)
	mu.Lock()
	defer mu.Unlock()
	if !a.OK || gotURL != "http://hooks.example.invalid/in/abc" || !strings.Contains(gotBody, "pay") {
		t.Fatalf("ok=%v error=%q url=%q", a.OK, a.Error, gotURL)
	}
	if !strings.HasPrefix(gotAuth, "Basic ") {
		t.Fatalf("the proxy's own login was not sent: %q", gotAuth)
	}
	// Without it the address is not reachable at all: the proxy was what got it there.
	delete(ch.Opts, "proxy")
	if a := sendDefault(ch); a.OK {
		t.Fatal("reached an address that does not exist")
	}
}

// A proxy that is down is a failure to try again, and its password stays out of the error.
func TestChannelProxyDownKeepsItsPasswordOut(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.Listener.Addr().String()
	srv.Close()
	a := sendDefault(Channel{Name: "w", Kind: "webhook", Opts: map[string]string{"url": "http://hooks.example.invalid/in", "proxy": "http://u:PX-secret-9f3a@" + addr}})
	if a.OK || a.Permanent || a.Error == "" || strings.Contains(a.Error, "PX-secret-9f3a") {
		t.Fatalf("%+v", a)
	}
}

// A service with a certificate from a private CA: refused by default, taken
// with ca-file=, and with insecure=yes.
func TestChannelCAFileAndInsecure(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"ok":true}`) }))
	defer srv.Close()
	dir := t.TempDir()
	caPath := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.pem")
	os.WriteFile(other, []byte("not a certificate"), 0o600)
	base := func() Channel {
		return Channel{Name: "w", Kind: "webhook", Opts: map[string]string{"url": srv.URL + "/in"}}
	}
	if a := sendDefault(base()); a.OK || a.Permanent || !strings.Contains(a.Error, "certificate") {
		t.Fatalf("an unknown CA was taken: %+v", a)
	}
	for name, set := range map[string]map[string]string{
		"ca-file":  {"ca-file": caPath},
		"insecure": {"insecure": "yes"},
	} {
		ch := base()
		for k, v := range set {
			ch.Opts[k] = v
		}
		if a := sendDefault(ch); !a.OK {
			t.Errorf("%s: %+v", name, a)
		}
	}
	ch := base()
	ch.Opts["insecure"] = "no"
	if a := sendDefault(ch); a.OK {
		t.Error("insecure=no skipped the check")
	}
	for name, path := range map[string]string{"missing": filepath.Join(dir, "none.pem"), "no certificate": other} {
		ch := base()
		ch.Opts["ca-file"] = path
		if a := sendDefault(ch); a.OK || !a.Permanent || !strings.Contains(a.Error, "ca-file") {
			t.Errorf("%s: %+v", name, a)
		}
	}
}

func TestNetworkOptionsAreChecked(t *testing.T) {
	for _, c := range []struct {
		kind string
		opts map[string]string
		ok   bool
	}{
		{"webhook", map[string]string{"url": "https://x", "proxy": "http://p:3128"}, true},
		{"webhook", map[string]string{"url": "https://x", "proxy": "socks5://p:1080", "insecure": "yes", "ca-file": "/x.pem"}, true},
		{"webhook", map[string]string{"url": "https://x", "proxy": "env"}, true},
		{"webhook", map[string]string{"url": "https://x", "proxy": "p:3128"}, false},
		{"webhook", map[string]string{"url": "https://x", "proxy": "ftp://p"}, false},
		{"webhook", map[string]string{"url": "https://x", "insecure": "maybe"}, false},
		{"slack", map[string]string{"url": "https://hooks.slack.com/a", "proxy": "http://p:3128"}, true},
		{"gmail-api", map[string]string{"client-id": "a", "client-secret": "b", "refresh-token": "c", "from": "a@b.com", "to": "c@d.com", "proxy": "http://p:3128"}, true},
		{"email", map[string]string{"host": "h", "from": "a@b.com", "to": "c@d.com", "proxy": "http://p:3128"}, false}, // SMTP does not go through one
		{"log", map[string]string{"proxy": "http://p:3128"}, false},
	} {
		err := ValidateChannel(c.kind, c.opts)
		if (err == nil) != c.ok {
			t.Errorf("%s %v: %v, want ok=%v", c.kind, c.opts, err, c.ok)
		}
	}
	// The form lists them for the kinds that send over HTTP only.
	for _, k := range Kinds() {
		has := false
		for _, f := range k.Fields {
			has = has || f.Key == "proxy"
		}
		if want := hasNetworkOptions(strings.TrimPrefix(k.Kind, "webhook:")); has != want {
			t.Errorf("%s: proxy field %v, want %v", k.Kind, has, want)
		}
	}
	if !isSecretField("webhook", "proxy") {
		t.Error("a proxy can carry a password")
	}
}

// A sender without a client of its own (the agent's) reuses the transport
// made for a channel: one per channel setting, not one per message, each
// keeping its own idle connections.
func TestChannelTransportReusedWithoutClient(t *testing.T) {
	ch := Channel{Name: "w", Kind: "webhook", Opts: map[string]string{"url": "https://hooks.example.invalid/in", "insecure": "yes"}}
	before := countTransports()
	var first *http.Transport
	for i := 0; i < 50; i++ {
		s, err := (&Sender{}).withNetwork(ch)
		if err != nil {
			t.Fatal(err)
		}
		tr := s.Client.Transport.(*http.Transport)
		if first == nil {
			first = tr
		} else if tr != first {
			t.Fatal("a new transport for the same channel setting")
		}
	}
	if n := countTransports() - before; n > 1 {
		t.Fatalf("%d transports kept for one channel setting", n)
	}
}

func countTransports() int {
	transports.Lock()
	defer transports.Unlock()
	return len(transports.m)
}

// Many channel settings over a long run do not keep a transport each.
func TestChannelTransportsBounded(t *testing.T) {
	for i := 0; i < 3*maxTransports; i++ {
		ch := Channel{Name: "w", Kind: "webhook", Opts: map[string]string{"url": "https://hooks.example.invalid/in", "proxy": fmt.Sprintf("http://127.0.0.1:%d", 1000+i)}}
		if _, err := (&Sender{}).withNetwork(ch); err != nil {
			t.Fatal(err)
		}
	}
	if n := countTransports(); n > maxTransports {
		t.Fatalf("%d transports kept, limit %d", n, maxTransports)
	}
}
