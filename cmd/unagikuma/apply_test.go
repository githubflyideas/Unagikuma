package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeServer answers what "unagikuma apply" asks of a server and records it.
type fakeServer struct {
	mu       sync.Mutex
	srv      *httptest.Server
	validate string // the JSON answer to POST /api/v1/config/validate
	put      string // the JSON answer to PUT /api/v1/config
	putCode  int
	puts     []map[string]string
	auth     []string
}

func newFakeServer(t *testing.T, validate string) *fakeServer {
	f := &fakeServer{validate: validate, put: `{"serial":2026113005,"etag":"x"}`, putCode: 200}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/config/validate":
			io.WriteString(w, f.validate)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/config":
			var m map[string]string
			_ = json.Unmarshal(body, &m)
			f.puts = append(f.puts, m)
			w.WriteHeader(f.putCode)
			io.WriteString(w, f.put)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func runApplyTest(t *testing.T, f *fakeServer, token string, args ...string) (out, errOut string, err error) {
	t.Helper()
	var o, e bytes.Buffer
	env := map[string]string{"UNAGIKUMA_SERVER": f.srv.URL, "UNAGIKUMA_TOKEN": token}
	err = applyCommand(args, &o, &e, func(k string) string { return env[k] })
	return o.String(), e.String(), err
}

const changesAdded = `{"diagnostics":[],"diff":"+ www","changes":[{"kind":"added","record":"www","type":"MONITOR"},{"kind":"changed","record":"db","type":"MONITOR","fields":["target","title"]},{"kind":"removed","record":"old","type":"CHANNEL"}]}`

func TestApplyAppliesWhatChanges(t *testing.T) {
	f := newFakeServer(t, changesAdded)
	file := writeTemp(t, "monitors.conf", "$FILE revision=1\nwww IN TCP 10.0.0.1:80\n")
	out, _, err := runApplyTest(t, f, "uk_good", "--message", "release 7", file)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"+ www (MONITOR)", "~ db (MONITOR): target, title", "- old (CHANNEL)", "1 added, 1 changed, 1 removed", "revision 2026113005"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if len(f.puts) != 1 || f.puts[0]["message"] != "release 7" || !strings.Contains(f.puts[0]["text"], "www IN TCP") {
		t.Fatalf("the put: %+v", f.puts)
	}
	for _, a := range f.auth {
		if a != "Bearer uk_good" {
			t.Fatalf("authorization %q", a)
		}
	}
}

func TestApplyDryRunAndNothingToChangeSendNothing(t *testing.T) {
	file := writeTemp(t, "monitors.conf", "$FILE revision=1\n")
	f := newFakeServer(t, changesAdded)
	out, _, err := runApplyTest(t, f, "t", "--dry-run", "--diff", file)
	if err != nil || len(f.puts) != 0 || !strings.Contains(out, "nothing was applied") || !strings.Contains(out, "+ www") {
		t.Fatalf("dry run: %v %+v\n%s", err, f.puts, out)
	}
	f = newFakeServer(t, `{"diagnostics":[],"diff":"","changes":[]}`)
	out, _, err = runApplyTest(t, f, "t", file)
	if err != nil || len(f.puts) != 0 || !strings.Contains(out, "nothing to change") {
		t.Fatalf("no change: %v %+v\n%s", err, f.puts, out)
	}
	// --force applies it anyway.
	if _, _, err := runApplyTest(t, f, "t", "--force", file); err != nil || len(f.puts) != 1 {
		t.Fatalf("force: %v %+v", err, f.puts)
	}
}

func TestApplyRefusesAFileThatFailsTheCheck(t *testing.T) {
	file := writeTemp(t, "monitors.conf", "x")
	f := newFakeServer(t, `{"diagnostics":[{"pos":{"line":3,"col":9},"severity":"error","code":"unknown_type","message":"unknown record type"}],"diff":"","changes":[]}`)
	_, errOut, err := runApplyTest(t, f, "t", file)
	if err == nil || len(f.puts) != 0 || !strings.Contains(errOut, ":3:9: error: unknown record type") {
		t.Fatalf("%v %+v\n%s", err, f.puts, errOut)
	}
	// A warning passes, unless --strict.
	f = newFakeServer(t, `{"diagnostics":[{"pos":{"line":2,"col":1},"severity":"warning","code":"w","message":"careful"}],"diff":"","changes":[{"kind":"added","record":"a","type":"MONITOR"}]}`)
	if _, _, err := runApplyTest(t, f, "t", file); err != nil || len(f.puts) != 1 {
		t.Fatalf("warning: %v %+v", err, f.puts)
	}
	f2 := newFakeServer(t, f.validate)
	if _, _, err := runApplyTest(t, f2, "t", "--strict", file); err == nil || len(f2.puts) != 0 {
		t.Fatalf("--strict: %v %+v", err, f2.puts)
	}
}

func TestApplyTellsWhyTheServerRefused(t *testing.T) {
	file := writeTemp(t, "monitors.conf", "x")
	f := newFakeServer(t, changesAdded)
	f.putCode, f.put = 409, `{"code":"conflict","message":"this server is a node of a cluster and runs its master's configuration"}`
	_, _, err := runApplyTest(t, f, "t", file)
	if err == nil || !strings.Contains(err.Error(), "(409)") || !strings.Contains(err.Error(), "node of a cluster") {
		t.Fatalf("%v", err)
	}
	f.putCode, f.put = 402, `{"code":"quota_exceeded","message":"monitor limit"}`
	if _, _, err := runApplyTest(t, f, "t", file); err == nil || !strings.Contains(err.Error(), "limit of the licence") {
		t.Fatalf("%v", err)
	}
}

func TestApplyNeedsAServerAndAToken(t *testing.T) {
	file := writeTemp(t, "monitors.conf", "x")
	var o, e bytes.Buffer
	none := func(string) string { return "" }
	if err := applyCommand([]string{file}, &o, &e, none); err == nil || !strings.Contains(err.Error(), "no server") {
		t.Fatalf("%v", err)
	}
	env := map[string]string{"UNAGIKUMA_SERVER": "http://127.0.0.1:1"}
	if err := applyCommand([]string{file}, &o, &e, func(k string) string { return env[k] }); err == nil || !strings.Contains(err.Error(), "no token") {
		t.Fatalf("%v", err)
	}
	env["UNAGIKUMA_SERVER"] = "ftp://x"
	env["UNAGIKUMA_TOKEN"] = "t"
	if err := applyCommand([]string{file}, &o, &e, func(k string) string { return env[k] }); err == nil || !strings.Contains(err.Error(), "not an http") {
		t.Fatalf("%v", err)
	}
	// No file, or two: a usage error with the usage printed.
	o.Reset()
	e.Reset()
	err := applyCommand(nil, &o, &e, none)
	var ue usageError
	if !errors.As(err, &ue) || !strings.Contains(e.String(), "Usage:") {
		t.Fatalf("%v %q", err, e.String())
	}
}

func TestApplyNeverFollowsARedirectWithTheToken(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the redirect was followed, with %q", r.Header.Get("Authorization"))
	}))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusMovedPermanently)
	}))
	defer redir.Close()
	file := writeTemp(t, "monitors.conf", "x")
	var o, e bytes.Buffer
	env := map[string]string{"UNAGIKUMA_SERVER": redir.URL, "UNAGIKUMA_TOKEN": "secret"}
	err := applyCommand([]string{file}, &o, &e, func(k string) string { return env[k] })
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("%v", err)
	}
}

func TestApplyReadsATokenFile(t *testing.T) {
	f := newFakeServer(t, changesAdded)
	file := writeTemp(t, "monitors.conf", "x")
	tok := writeTemp(t, "token", "uk_fromfile\n")
	if _, _, err := runApplyTest(t, f, "", "--token-file", tok, file); err != nil {
		t.Fatal(err)
	}
	if f.auth[0] != "Bearer uk_fromfile" {
		t.Fatalf("authorization %q", f.auth[0])
	}
}
