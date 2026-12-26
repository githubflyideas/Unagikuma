package probe

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

// A service that repeats what it was sent (a debug page, a proxy's error
// page) repeats the login too: as it was written, or in the Authorization
// header, where it is only base64. None of it stays in the result,
// however the login was given: as an option, or in the address, where a
// token often stands alone (https://token@host).
func TestALoginThatIsRepeatedIsNotRecorded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintf(w, "refused %s / %s\nAuthorization: %s\n", user, pass, r.Header.Get("Authorization"))
	}))
	defer srv.Close()
	at := func(login string) string { return strings.Replace(srv.URL, "http://", "http://"+login+"@", 1) }
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for name, c := range map[string]struct {
		spec   Spec
		hidden []string
	}{
		"token in the address":    {Spec{Target: at("ghp_token77")}, []string{"ghp_token77", b64("ghp_token77:")}},
		"password in the address": {Spec{Target: at("probe:s3cret%2F77")}, []string{"s3cret/77", "s3cret%2F77", b64("probe:s3cret/77")}},
		"option":                  {Spec{Target: srv.URL, Opts: map[string]string{"basic": "probe:s3cret77"}}, []string{"s3cret77", b64("probe:s3cret77")}},
		"option, token alone":     {Spec{Target: srv.URL, Opts: map[string]string{"basic": "ghp_token77:"}}, []string{"ghp_token77", b64("ghp_token77:")}},
	} {
		c.spec.Type = "HTTP"
		r := run(t, c.spec)
		all, _ := json.Marshal(r)
		text := string(all) + r.Detail + string(r.Evidence.Request) + string(r.Evidence.Response)
		if !strings.Contains(string(r.Evidence.Response), "refused") {
			t.Fatalf("%s: the reply is not recorded: %q", name, r.Evidence.Response)
		}
		for _, h := range c.hidden {
			if strings.Contains(text, h) {
				t.Errorf("%s: %q is in the result: %q", name, h, r.Evidence.Response)
			}
		}
	}
	// The reply is kept up to a length: a secret that is cut there leaves
	// no half of itself.
	long := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pass, _ := r.BasicAuth()
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, strings.Repeat("-", len(r.URL.Query().Get("n"))), pass)
	}))
	defer long.Close()
	seen := 0
	for n := range evidenceCap {
		r := run(t, Spec{Type: "HTTP", Target: long.URL + "/?n=" + strings.Repeat("x", n), Opts: map[string]string{"basic": "u:Zq9#kW7!vT3$"}})
		if strings.Contains(string(r.Evidence.Response), "***") {
			seen++
		}
		if strings.Contains(string(r.Evidence.Response), "Zq9") {
			t.Fatalf("after %d signs a part of the password is recorded: …%q", n, r.Evidence.Response[len(r.Evidence.Response)-20:])
		}
	}
	if seen < 100 {
		t.Fatalf("the password was in the reply only %d times", seen)
	}
	// A proxy's token has no password either.
	if got := strings.Join(credentials(map[string]string{"proxy": "http://tok_77@proxy:3128"}), " "); !strings.Contains(got, "tok_77") {
		t.Errorf("the token of a proxy is not hidden: %q", got)
	}
}

// What a check says is whole characters, wherever it is cut.
func TestDetailsAreWholeCharacters(t *testing.T) {
	for i := range 8 {
		s := strings.Repeat("a", i) + strings.Repeat("数据库拒绝连接🚀", 40)
		if d := oneLine(s); !utf8.ValidString(d) || len(d) > 300 || len(d) < 290 {
			t.Errorf("a detail of %d bytes, valid %v: …%q", len(d), utf8.ValidString(d), d[len(d)-8:])
		}
		q := "SELECT count(*) FROM " + s
		if r := queryNumber(Result{}, opts{"query": q}, "", true, 1); !utf8.ValidString(r.Detail) || strings.Contains(r.Detail, "\uFFFD") {
			t.Errorf("the detail of a query: %q", r.Detail)
		}
	}
}
