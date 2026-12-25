package probe

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A credential written in the record as it is (not as ${secret:…}) is kept
// out of what the check records too, even when the service sends it back.
func TestPlainCredentialsAreScrubbed(t *testing.T) {
	const pass = "Hunter2Secret"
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
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				var got []string
				for len(got) < 7 {
					l, err := br.ReadString('\n')
					if err != nil {
						return
					}
					got = append(got, strings.TrimSpace(l))
				}
				c.Write([]byte("-WRONGPASS invalid credentials '" + strings.Join(got, " ") + "'\r\n"))
			}()
		}
	}()
	r := Run(context.Background(), Spec{Type: "TCP", Target: ln.Addr().String(), Opts: map[string]string{"proto": "redis", "user": "app", "password": pass}, Timeout: 2 * time.Second})
	if !strings.Contains(r.Detail, "WRONGPASS") || strings.Contains(r.Detail, pass) {
		t.Errorf("redis: %q", r.Detail)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte("bad key " + req.Header.Get("X-Api-Key") + ", bad user " + req.Header.Get("Authorization")))
	}))
	defer srv.Close()
	for _, o := range []map[string]string{
		{"header.X-Api-Key": pass, "expect": "200"},
		{"basic": "app:" + pass, "expect": "200"},
		{"bearer": pass, "expect": "200"},
	} {
		r = Run(context.Background(), Spec{Type: "HTTP", Target: srv.URL, Opts: o, Timeout: 2 * time.Second})
		got := r.Detail
		if e := r.Evidence; e != nil {
			got += string(e.Request) + string(e.Response)
		}
		if strings.Contains(got, pass) {
			t.Errorf("http %v: %q", o, got)
		}
	}
}
