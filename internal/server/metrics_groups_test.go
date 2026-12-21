package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// The exposition format keeps every metric family in one block, HELP and
// TYPE first: strict scrapers (OpenMetrics, promtool) refuse a family that
// starts again after another one.
func TestMetricsFamiliesAreContiguous(t *testing.T) {
	e := newEnv(t, `@ IN SOA unagikuma. admin.localhost. ( 2026102301 1s 500ms 300ms 2 )
web IN HTTP http://192.168.1.10/ group=public
db  IN TCP 10.0.0.5:5432
dns IN PING 10.0.0.53
`, nil)
	e.setup()
	var tok struct{ Token string }
	if c := e.do("POST", "/api/v1/tokens", map[string]any{"name": "prom", "scopes": []string{"read"}}, &tok); c != 200 {
		t.Fatalf("token: %d", c)
	}
	req, _ := http.NewRequest("GET", e.ts.URL+"/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	family := func(line string) string {
		if rest, ok := strings.CutPrefix(line, "# HELP "); ok {
			return strings.Fields(rest)[0]
		}
		if rest, ok := strings.CutPrefix(line, "# TYPE "); ok {
			return strings.Fields(rest)[0]
		}
		name := strings.FieldsFunc(line, func(r rune) bool { return r == '{' || r == ' ' })[0]
		for _, suf := range []string{"_bucket", "_sum", "_count"} {
			name = strings.TrimSuffix(name, suf)
		}
		return name
	}
	done := map[string]bool{}
	cur := ""
	typed := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := family(line)
		if f != cur {
			if done[f] {
				t.Fatalf("family %s starts again after %s:\n%s", f, cur, b)
			}
			if cur != "" {
				done[cur] = true
			}
			cur = f
		}
		if strings.HasPrefix(line, "# TYPE ") {
			typed[f] = true
		} else if !strings.HasPrefix(line, "#") && !typed[f] && !strings.HasPrefix(f, "go_") {
			t.Fatalf("sample of %s before its TYPE line", f)
		}
	}
	if !done["unagikuma_monitor_up"] && cur != "unagikuma_monitor_up" {
		t.Fatal("no monitor_up family")
	}
}
