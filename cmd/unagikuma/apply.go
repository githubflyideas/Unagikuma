package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const applyUsage = `Put a monitors.conf on a running Unagikuma: check it, show what it changes, apply it.

Usage:
  unagikuma apply [flags] FILE

One command for a pipeline that keeps monitors.conf in Git. The server checks the
file (the same check as saving in the web UI), raises the revision by itself when
the file's is not higher than the running one, and applies it. A file that changes
nothing is not applied, so running it again is safe.

Flags:
  --server URL       the server, e.g. https://monitor.example.com:8077 (or $UNAGIKUMA_SERVER)
  --token-file FILE  a file holding an API token with the write scope, an administrator's
                     when the file has EXEC checks or ${secret:...} (or $UNAGIKUMA_TOKEN)
  --dry-run          check and show what would change; apply nothing
  --diff             also print the text difference
  --force            apply even when nothing in the configuration changes
  --strict           treat warnings as errors
  --message TEXT     the note kept with the new revision (default: "apply FILE")
  --cacert FILE      trust this CA for an https server (for a private CA)
  --timeout D        give up after this long (default 60s)

On a cluster apply to the master: a member refuses configuration changes.

Exit status: 0 applied, or nothing to change, or --dry-run found it good;
1 the file was refused or the server could not be reached; 2 wrong usage.
`

// runApply is "unagikuma apply".
func runApply(args []string) error {
	err := applyCommand(args, os.Stdout, os.Stderr, os.Getenv)
	if errors.As(err, new(usageError)) {
		os.Exit(2)
	}
	return err
}

// applyCommand is runApply with its output and environment given.
func applyCommand(args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	server := fs.String("server", "", "")
	tokenFile := fs.String("token-file", "", "")
	dry := fs.Bool("dry-run", false, "")
	showDiff := fs.Bool("diff", false, "")
	force := fs.Bool("force", false, "")
	strict := fs.Bool("strict", false, "")
	message := fs.String("message", "", "")
	cacert := fs.String("cacert", "", "")
	timeout := fs.Duration("timeout", 60*time.Second, "")
	valued := map[string]bool{"server": true, "token-file": true, "message": true, "cacert": true, "timeout": true}
	if err := fs.Parse(interleavedFlags(args, valued)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, applyUsage)
			return nil
		}
		fmt.Fprintf(stderr, "unagikuma apply: %v\n\n%s", err, applyUsage)
		return usageError{}
	}
	if fs.NArg() != 1 {
		fmt.Fprint(stderr, applyUsage)
		return usageError{}
	}
	path := fs.Arg(0)

	base := strings.TrimRight(firstNonEmpty(*server, getenv("UNAGIKUMA_SERVER")), "/")
	if base == "" {
		return errors.New("no server: pass --server URL or set UNAGIKUMA_SERVER")
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("the server %q is not an http:// or https:// address", base)
	}
	token := strings.TrimSpace(getenv("UNAGIKUMA_TOKEN"))
	if *tokenFile != "" {
		b, err := os.ReadFile(*tokenFile)
		if err != nil {
			return fmt.Errorf("token file: %w", err)
		}
		token = strings.TrimSpace(string(b))
	}
	if token == "" {
		return errors.New("no token: pass --token-file FILE or set UNAGIKUMA_TOKEN (an API token with the write scope)")
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	client, err := applyClient(u, *cacert, *timeout)
	if err != nil {
		return err
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		fmt.Fprintln(stderr, "warning: the token is sent over plain HTTP; put a TLS reverse proxy in front of the server")
	}
	a := &applier{client: client, base: base, token: token}

	// 1. The server checks the file, in its own context (its secrets, its nodes, its limits).
	var v struct {
		Diagnostics []applyDiag   `json:"diagnostics"`
		Diff        string        `json:"diff"`
		Changes     []applyChange `json:"changes"`
	}
	if err := a.do(http.MethodPost, "/api/v1/config/validate", map[string]any{"text": string(text)}, &v); err != nil {
		return err
	}
	bad := false
	for _, d := range v.Diagnostics {
		fmt.Fprintf(stderr, "%s:%d:%d: %s: %s\n", path, d.Pos.Line, d.Pos.Col, d.Severity, d.Message)
		if d.Severity == "error" || *strict {
			bad = true
		}
	}
	if bad {
		return fmt.Errorf("%s was not applied: it does not pass the check", path)
	}

	// 2. What it changes.
	printChanges(stdout, v.Changes)
	if *showDiff && v.Diff != "" {
		fmt.Fprintln(stdout, v.Diff)
	}
	if *dry {
		fmt.Fprintf(stdout, "dry run: %s is good, nothing was applied\n", path)
		return nil
	}
	if len(v.Changes) == 0 && !*force {
		fmt.Fprintf(stdout, "nothing to change: %s says what the server already runs\n", path)
		return nil
	}

	// 3. Apply it. The server raises the revision if the file's is not higher.
	note := *message
	if note == "" {
		note = "apply " + path
	}
	var saved struct {
		Serial uint32 `json:"serial"`
	}
	if err := a.do(http.MethodPut, "/api/v1/config", map[string]any{"text": string(text), "message": note}, &saved); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "applied %s: revision %d\n", path, saved.Serial)
	return nil
}

// usageError is a wrong command line; the usage has been printed.
type usageError struct{}

func (usageError) Error() string { return "wrong usage" }

type applyDiag struct {
	Pos struct {
		Line int `json:"line"`
		Col  int `json:"col"`
	} `json:"pos"`
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type applyChange struct {
	Kind   string   `json:"kind"`
	Record string   `json:"record"`
	Type   string   `json:"type"`
	Fields []string `json:"fields"`
}

func printChanges(w io.Writer, changes []applyChange) {
	var added, removed, changed int
	for _, c := range changes {
		switch c.Kind {
		case "added":
			added++
			fmt.Fprintf(w, "+ %s (%s)\n", c.Record, c.Type)
		case "removed":
			removed++
			fmt.Fprintf(w, "- %s (%s)\n", c.Record, c.Type)
		default:
			changed++
			if len(c.Fields) > 0 {
				fmt.Fprintf(w, "~ %s (%s): %s\n", c.Record, c.Type, strings.Join(c.Fields, ", "))
			} else {
				fmt.Fprintf(w, "~ %s (%s)\n", c.Record, c.Type)
			}
		}
	}
	fmt.Fprintf(w, "%d added, %d changed, %d removed\n", added, changed, removed)
}

type applier struct {
	client *http.Client
	base   string
	token  string
}

// do sends one JSON request and decodes the answer into out. A failure
// answer becomes an error saying what the server said, with its line.
func (a *applier) do(method, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, a.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach the server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("the server answered with a redirect to %q: give --server the final address (the token is never sent on to another address)", resp.Header.Get("Location"))
	}
	if resp.StatusCode >= 400 {
		var e struct {
			Code        string      `json:"code"`
			Message     string      `json:"message"`
			Diagnostics []applyDiag `json:"diagnostics"`
		}
		_ = json.Unmarshal(data, &e)
		msg := e.Message
		if msg == "" {
			msg = strings.TrimSpace(string(data))
		}
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			msg = "the token was not accepted (" + msg + ")"
		case http.StatusForbidden:
			msg = "the token may not do this: " + msg + " (it needs the write scope, an administrator's for EXEC checks and ${secret:...})"
		case http.StatusPaymentRequired:
			msg = "over a limit of the licence: " + msg
		}
		for _, d := range e.Diagnostics {
			msg += fmt.Sprintf("\n  line %d: %s", d.Pos.Line, d.Message)
		}
		return fmt.Errorf("the server refused it (%d): %s", resp.StatusCode, msg)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("the server's answer cannot be read: %w", err)
		}
	}
	return nil
}

func applyClient(u *url.URL, cacert string, timeout time.Duration) (*http.Client, error) {
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if u.Scheme == "https" {
		cfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if cacert != "" {
			pem, err := os.ReadFile(cacert)
			if err != nil {
				return nil, fmt.Errorf("--cacert: %w", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("--cacert %s holds no certificate", cacert)
			}
			cfg.RootCAs = pool
		}
		tr.TLSClientConfig = cfg
	}
	// A redirect would carry the token somewhere else: never follow one.
	return &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
