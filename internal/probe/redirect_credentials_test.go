package probe

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedirectToAnotherHostKeepsTheMonitorsCredentials(t *testing.T) {
	var got http.Header
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Header.Clone() }))
	defer b.Close()
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(b.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
	}))
	defer a.Close()
	run(t, Spec{Type: "HTTP", Target: a.URL, Opts: map[string]string{"bearer": "SECRET1", "basic": "u:SECRET2", "header.X-Api-Key": "SECRET3"}})
	if got.Get("X-Api-Key") != "" || got.Get("Authorization") != "" {
		t.Fatalf("a credential followed the redirect: %v", got)
	}
}

func TestRedirectToAnotherHostUpdatesTLSServerName(t *testing.T) {
	var gotSNI string
	b := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			gotSNI = r.TLS.ServerName
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer b.Close()
	a := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(b.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
	}))
	defer a.Close()
	res := run(t, Spec{Type: "HTTP", Target: a.URL, Opts: map[string]string{"insecure": "yes"}})
	if res.Vote != VoteOK {
		t.Fatalf("expected VoteOK across redirect, got %s (%s)", res.Vote, res.Detail)
	}
	if gotSNI != "localhost" {
		t.Fatalf("expected TLS ServerName %q after redirect, got %q", "localhost", gotSNI)
	}
}
