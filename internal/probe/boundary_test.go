package probe

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestHTTPBodyReadFailure(t *testing.T) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write([]byte("end"))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, header, body string
		want               Vote
	}{
		{"complete", "Content-Length: 3", "end", VoteOK},
		{"short", "Content-Length: 4", "end", VoteFail},
		{"unfinished chunked", "Transfer-Encoding: chunked", "3\r\nend\r\n", VoteFail},
		{"complete gzip", "Content-Encoding: gzip", buf.String(), VoteOK},
		{"short gzip", "Content-Encoding: gzip", buf.String()[:buf.Len()-5], VoteFail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				c, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer c.Close()
				fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nConnection: close\r\n%s\r\n\r\n%s", tc.header, tc.body)
			}))
			defer s.Close()
			r := Run(context.Background(), Spec{Type: "HTTP", Target: s.URL, Opts: map[string]string{"keyword": "end"}, Timeout: 2 * time.Second})
			if r.Vote != tc.want || r.Metrics["http.status"] != 200 || r.Evidence == nil || tc.want == VoteFail && r.Reason != ReasonProtoError {
				t.Fatalf("vote=%s reason=%s detail=%s", r.Vote, r.Reason, r.Detail)
			}
		})
	}
}

func TestPingLossThresholdEquality(t *testing.T) {
	for _, lost := range []int{5, 6, 7} {
		r := pingVerdict(make([]time.Duration, 20-lost), 20, "", opts{"loss": "30%"})
		if (r.Vote == VoteFail) != (lost > 6) || r.Metrics["ping.loss"] != float64(lost)/20 {
			t.Errorf("lost=%d vote=%s loss=%v", lost, r.Vote, r.Metrics["ping.loss"])
		}
	}
}

// A host= override applies SNI to the initial HTTPS target only; following a
// redirect to another HTTPS host must send the redirect target's own SNI.
func TestHTTPHostSNIScopedToInitialTargetOnRedirect(t *testing.T) {
	var destSNI string
	dest := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			destSNI = r.TLS.ServerName
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer dest.Close()

	_, destPort, err := net.SplitHostPort(dest.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	redirectURL := "https://localhost:" + destPort + "/final"

	var firstSNI string
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			firstSNI = r.TLS.ServerName
		}
		http.Redirect(w, r, redirectURL, http.StatusFound)
	}))
	defer first.Close()

	r := Run(context.Background(), Spec{
		Type:    "http",
		Target:  first.URL,
		Timeout: 5 * time.Second,
		Opts: map[string]string{
			"host":     "vhost.example",
			"insecure": "yes",
		},
	})
	if r.Vote != VoteOK {
		t.Fatalf("expected OK across redirect, got %s (%s): %s", r.Vote, r.Reason, r.Detail)
	}
	if firstSNI != "vhost.example" {
		t.Fatalf("initial target SNI = %q, want vhost.example", firstSNI)
	}
	if destSNI != "localhost" {
		t.Fatalf("redirect target SNI = %q, want localhost (host= leaked across redirect)", destSNI)
	}
}

// Credentials the monitor was given go to its own origin only: a redirect
// to another port or host, or from HTTPS down to HTTP on the same host,
// arrives without Authorization or the monitor's own headers.
func TestHTTPRedirectDropsCredentialsOffOrigin(t *testing.T) {
	var gotAuth, gotHdr string
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotHdr = r.Header.Get("Authorization"), r.Header.Get("X-Api-Key")
		w.WriteHeader(http.StatusOK)
	}))
	defer plain.Close()
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("the first request went without its credentials")
		}
		http.Redirect(w, r, plain.URL+"/next", http.StatusFound)
	}))
	defer first.Close()
	for name, opts := range map[string]map[string]string{
		"basic":  {"basic": "alice:s3cret", "insecure": "yes", "header.X-Api-Key": "k1"},
		"bearer": {"bearer": "tok-123", "insecure": "yes", "header.X-Api-Key": "k1"},
	} {
		gotAuth, gotHdr = "", ""
		r := Run(context.Background(), Spec{Type: "http", Target: first.URL, Timeout: 5 * time.Second, Opts: opts})
		if r.Vote != VoteOK {
			t.Fatalf("%s: %s %s", name, r.Vote, r.Detail)
		}
		if gotAuth != "" || gotHdr != "" {
			t.Errorf("%s: HTTPS→HTTP redirect on the same host carried Authorization %q and X-Api-Key %q", name, gotAuth, gotHdr)
		}
	}
}

// With proxy=, host= names the first target only: a redirect through the
// proxy to another HTTPS host is verified against that host's own name.
func TestHTTPHostSNIScopedThroughProxy(t *testing.T) {
	var mu sync.Mutex
	var snis []string
	dest := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	dest.TLS = &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		mu.Lock()
		snis = append(snis, "dest:"+h.ServerName)
		mu.Unlock()
		return nil, nil
	}}
	dest.StartTLS()
	defer dest.Close()
	_, destPort, _ := net.SplitHostPort(dest.Listener.Addr().String())
	first := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://localhost:"+destPort+"/final", http.StatusFound)
	}))
	first.TLS = &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		mu.Lock()
		snis = append(snis, "first:"+h.ServerName)
		mu.Unlock()
		return nil, nil
	}}
	first.StartTLS()
	defer first.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		up, err := net.DialTimeout("tcp", r.Host, 2*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		hj, _ := w.(http.Hijacker)
		c, _, err := hj.Hijack()
		if err != nil {
			up.Close()
			return
		}
		_, _ = c.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
		go func() { _, _ = io.Copy(up, c); up.Close() }()
		_, _ = io.Copy(c, up)
		c.Close()
	}))
	defer proxy.Close()
	r := Run(context.Background(), Spec{Type: "http", Target: first.URL, Timeout: 5 * time.Second,
		Opts: map[string]string{"host": "vhost.example", "insecure": "yes", "proxy": proxy.URL}})
	if r.Vote != VoteOK {
		t.Fatalf("expected OK across the redirect, got %s: %s", r.Vote, r.Detail)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"first:vhost.example", "dest:localhost"}
	if !slices.Equal(snis, want) {
		t.Fatalf("server names sent = %v, want %v", snis, want)
	}
}
