package hostlist

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// serveOnInterface starts a test server on a non-loopback address of this
// machine: Fetch refuses loopback by design, so an httptest server (which
// binds 127.0.0.1) can never be fetched. Skips when the machine has no
// suitable address or cannot listen on it.
func serveOnInterface(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skipf("no interface addresses: %v", err)
	}
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(ipnet.IP)
		if !ok || refused(ip) {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
		if err != nil {
			continue
		}
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/__hostlist_test_ping" {
				fmt.Fprint(w, "pong")
				return
			}
			handler(w, r)
		})}
		go srv.Serve(ln)
		t.Cleanup(func() { srv.Close() })
		base := "http://" + ln.Addr().String()
		// Some sandboxes intercept non-loopback TCP: only run when a plain
		// request really reaches this handler.
		probe := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
		resp, err := probe.Get(base + "/__hostlist_test_ping")
		if err != nil {
			srv.Close()
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "pong" {
			srv.Close()
			t.Skip("non-loopback TCP is intercepted in this environment")
		}
		return base
	}
	t.Skip("no non-loopback interface address to serve on")
	return ""
}

func TestFetchReadsAList(t *testing.T) {
	var gotAccept, gotUA, gotAuth, gotHeader string
	base := serveOnInterface(t, func(w http.ResponseWriter, r *http.Request) {
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		gotAuth = r.Header.Get("Authorization")
		gotHeader = r.Header.Get("X-Api-Key")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"hosts":[]}`)
	})
	for _, c := range []struct {
		auth       Auth
		wantAuth   string
		wantHeader string
	}{
		{Auth{}, "", ""},
		{Auth{Kind: "none"}, "", ""},
		{Auth{Kind: "basic", User: "admin", Password: "s3cret"}, "Basic YWRtaW46czNjcmV0", ""},
		{Auth{Kind: "bearer", Token: "tok123"}, "Bearer tok123", ""},
		{Auth{Kind: "header", Name: "X-Api-Key", Value: "key456"}, "", "key456"},
	} {
		gotAuth, gotHeader = "", ""
		b, err := Fetch(t.Context(), base+"/export?token=hidden", c.auth)
		if err != nil {
			t.Fatalf("Fetch(%+v): %v", c.auth, err)
		}
		if string(b) != `{"hosts":[]}` {
			t.Errorf("body = %q", b)
		}
		if gotAuth != c.wantAuth || gotHeader != c.wantHeader {
			t.Errorf("Fetch(%+v) sent auth=%q header=%q, want %q/%q",
				c.auth, gotAuth, gotHeader, c.wantAuth, c.wantHeader)
		}
	}
	if gotAccept != "application/json" || gotUA != "unagikuma-hostlist" {
		t.Errorf("Accept/User-Agent = %q/%q", gotAccept, gotUA)
	}
}

func TestFetchDoesNotFollowRedirects(t *testing.T) {
	hits := 0
	base := serveOnInterface(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		}
		fmt.Fprint(w, `{"hosts":[]}`)
	})
	_, err := Fetch(t.Context(), base+"/old", Auth{})
	if err == nil || !strings.Contains(err.Error(), "redirected") {
		t.Fatalf("redirect error = %v", err)
	}
	if hits != 1 {
		t.Errorf("redirect target was fetched (%d hits)", hits)
	}
}

func TestFetchStatusAndSize(t *testing.T) {
	base := serveOnInterface(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gone":
			http.Error(w, "no", http.StatusNotFound)
		case "/big":
			w.Write(make([]byte, MaxBytes+1))
		case "/exact":
			w.Write(make([]byte, MaxBytes))
		}
	})
	// The error names the status, never the link (its path may be secret).
	_, err := Fetch(t.Context(), base+"/gone?key=SECRET", Auth{})
	if err == nil || !strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("404 error = %v", err)
	}
	if _, err := Fetch(t.Context(), base+"/big", Auth{}); err == nil ||
		!strings.Contains(err.Error(), "larger than 2 MB") {
		t.Errorf("oversize error = %v", err)
	}
	b, err := Fetch(t.Context(), base+"/exact", Auth{})
	if err != nil || len(b) != MaxBytes {
		t.Errorf("exactly MaxBytes: %d bytes, %v", len(b), err)
	}
}

func TestFetchRejectsBadLinksAndAuth(t *testing.T) {
	cases := []struct {
		url     string
		auth    Auth
		wantErr string
	}{
		{"", Auth{}, "the address must be an http:// or https:// link"},
		{"example.com/list", Auth{}, "the address must be an http:// or https:// link"},
		{"ftp://10.0.0.1/list", Auth{}, "the address must be an http:// or https:// link"},
		{"http:///list", Auth{}, "the address must be an http:// or https:// link"},
		{"http://user:pass@10.0.0.1/list", Auth{},
			"the address must not carry a user name or password: give them separately"},
		{"http://127.0.0.1/list", Auth{}, "this address is not allowed"},
		{"http://[::1]/list", Auth{}, "this address is not allowed"},
		{"http://169.254.169.254/latest/meta-data", Auth{}, "this address is not allowed"},
		{"http://[fd00:ec2::254]/", Auth{}, "this address is not allowed"},
		{"http://100.100.100.200/", Auth{}, "this address is not allowed"},
		{"http://[ff02::1]/", Auth{}, "this address is not allowed"},
		{"http://0.0.0.0/", Auth{}, "this address is not allowed"},
		{"http://10.0.0.1/list", Auth{Kind: "oauth"}, "unknown way to sign in"},
		{"http://10.0.0.1/list", Auth{Kind: "bearer", Token: "a\r\nInjected: 1"}, "the token is not valid"},
		{"http://10.0.0.1/list", Auth{Kind: "header", Name: "Bad Name", Value: "v"}, "the header is not valid"},
		{"http://10.0.0.1/list", Auth{Kind: "header", Name: "", Value: "v"}, "the header is not valid"},
		{"http://10.0.0.1/list", Auth{Kind: "header", Name: strings.Repeat("h", 65), Value: "v"},
			"the header is not valid"},
		{"http://10.0.0.1/list", Auth{Kind: "header", Name: "X-Key", Value: "a\nb"}, "the header is not valid"},
	}
	for _, c := range cases {
		if _, err := Fetch(t.Context(), c.url, c.auth); err == nil || err.Error() != c.wantErr {
			t.Errorf("Fetch(%q, %+v) error = %v, want %q", c.url, c.auth, err, c.wantErr)
		}
	}
}

func TestFetchRefusesNamesThatResolveHere(t *testing.T) {
	// The literal-IP check is not the whole defence: a name resolving to
	// this machine is refused at dial time.
	_, err := Fetch(t.Context(), "http://localhost:9/list?key=SECRET", Auth{})
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("localhost fetch error = %v", err)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error carries the link: %v", err)
	}
}

func TestFetchUnreachableSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	_, err := Fetch(ctx, "http://10.255.255.1:65000/list?key=SECRET", Auth{})
	if err == nil {
		t.Fatal("unreachable source was fetched")
	}
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "10.255") {
		t.Errorf("error carries the link: %v", err)
	}
}

func TestClientShape(t *testing.T) {
	c := client()
	if c.Timeout != 10*time.Second {
		t.Errorf("client timeout = %v", c.Timeout)
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil || !tr.DisableKeepAlives {
		t.Fatalf("transport = %+v", c.Transport)
	}
	// Redirects are handed back to Fetch, never followed by the client.
	req, _ := http.NewRequest(http.MethodGet, "http://example.com/", nil)
	if err := c.CheckRedirect(req, nil); err != http.ErrUseLastResponse {
		t.Errorf("CheckRedirect = %v", err)
	}
	// The dialer refuses this machine even when asked directly.
	if _, err := tr.DialContext(t.Context(), "tcp", "127.0.0.1:9"); err == nil ||
		!strings.Contains(err.Error(), "not allowed") {
		t.Errorf("dial loopback error = %v", err)
	}
}

func TestRefusedTable(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "0.0.0.0", "::",
		"169.254.169.254", "fe80::1", "224.0.0.1", "ff02::1",
		"100.100.100.200", "fd00:ec2::254"} {
		if !refused(netip.MustParseAddr(s)) {
			t.Errorf("refused(%s) = false", s)
		}
	}
	// Private and public addresses are the normal case: a list usually
	// lives on the LAN or at a provider.
	for _, s := range []string{"10.0.0.1", "172.16.0.5", "192.168.1.1",
		"8.8.8.8", "2001:db8::1", "fd00::1"} {
		if refused(netip.MustParseAddr(s)) {
			t.Errorf("refused(%s) = true", s)
		}
	}
}

func TestMaskTable(t *testing.T) {
	for in, want := range map[string]string{
		"https://dcasset.example.com:8443/export/SECRET?t=1": "https://dcasset.example.com:8443/…",
		"http://10.0.0.5/list":                               "http://10.0.0.5/…",
		"https://user:pass@example.com/x":                    "https://example.com/…",
		"http://[2001:db8::1]:8080/x":                        "http://[2001:db8::1]:8080/…",
		"":                                                   "",
		"not a url":                                          "",
		"/relative/path":                                     "",
		"https://":                                           "",
	} {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
}
