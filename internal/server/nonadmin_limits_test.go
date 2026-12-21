package server

import (
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/probe"
)

// TestNonAdministratorLimits: a test run, a saved configuration and a diff
// do not give a non-administrator what the administrator keeps.
func TestNonAdministratorLimits(t *testing.T) {
	admin := newEnv(t, usersBind+"vault IN HTTP http://h.example/ basic=u:SECRETPW group=ops\n", nil)
	admin.setup()
	admin.register()
	admin.do("PUT", "/api/v1/secrets/smtp", map[string]any{"value": "REALSMTPPW"}, nil)
	admin.do("POST", "/api/v1/users", map[string]any{"username": "ops", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil)
	ops := admin.loginAs("ops", "secret123")
	probe := func(c *env, target string, opts map[string]string) (int, map[string]any) {
		var out map[string]any
		opts["group"] = "ops"
		code := c.do("POST", "/api/v1/probe", map[string]any{"record": map[string]any{"name": "p", "type": "HTTP", "target": target, "opts": opts}}, &out)
		return code, out
	}
	for name, tc := range map[string]struct {
		target string
		opts   map[string]string
	}{
		"secret in the address": {"http://192.0.2.1/?k=${secret:smtp}", map[string]string{}},
		"secret in a header":    {"http://192.0.2.1/", map[string]string{"header.X-K": "${secret:smtp}"}},
		"this machine":          {"http://127.0.0.1:1/", map[string]string{}},
		"metadata guard lifted": {"http://169.254.169.254/", map[string]string{"allow-metadata": "yes"}},
	} {
		if c, _ := probe(ops, tc.target, tc.opts); c != 403 {
			t.Errorf("%s: an operator's test answered %d", name, c)
		}
	}
	if c, out := probe(admin, "http://127.0.0.1:1/", map[string]string{}); c != 200 || out["evidence"] == nil && out["vote"] == nil {
		t.Errorf("the administrator's own test: %d %v", c, out)
	}
	// The whole configuration is the administrator's to replace; its diff hides secrets from others.
	if c := ops.do("PUT", "/api/v1/config", map[string]any{"text": usersBind}, nil); c != 403 {
		t.Errorf("config PUT by an operator: %d", c)
	}
	var d struct{ Unified string }
	admin.do("PUT", "/api/v1/monitors/vault", map[string]any{"record": map[string]any{"type": "HTTP", "target": "http://h.example/", "opts": map[string]string{"basic": "u:NEWPW", "group": "ops"}}}, nil)
	ops.do("GET", "/api/v1/config/diff?from=1&to=current", nil, &d)
	if strings.Contains(d.Unified, "SECRETPW") || strings.Contains(d.Unified, "NEWPW") {
		t.Errorf("the diff shows a password: %s", d.Unified)
	}
}

func TestNonAdminMetricsDiscoveryRedacted(t *testing.T) {
	mk := func() probe.Result {
		return probe.Result{
			Evidence: &probe.Evidence{Decoded: []probe.Field{{Name: "metrics.labels", Value: "proxy=a"}}},
			Metrics:  map[string]float64{"http.status": 200, "app.secret_queue": 7, "app.other_metric": 99, "value": 7},
		}
	}
	// Operator without field=: all app.* enumeration is stripped.
	r1 := mk()
	redactProbeResult(&r1, false, map[string]string{"app": "metrics"})
	if r1.Evidence != nil || r1.Metrics["app.secret_queue"] != 0 || r1.Metrics["app.other_metric"] != 0 || r1.Metrics["http.status"] != 200 {
		t.Fatalf("operator without field: %+v", r1)
	}
	// Operator with field=secret_queue: only the explicitly requested metric remains.
	r2 := mk()
	redactProbeResult(&r2, false, map[string]string{"app": "metrics", "field": "secret_queue"})
	if _, hasOther := r2.Metrics["app.other_metric"]; hasOther || r2.Metrics["app.secret_queue"] != 7 {
		t.Fatalf("operator with field: %+v", r2)
	}
	// Administrator keeps full discovery.
	r3 := mk()
	redactProbeResult(&r3, true, map[string]string{"app": "metrics"})
	if r3.Evidence == nil || r3.Metrics["app.other_metric"] != 99 {
		t.Fatalf("admin: %+v", r3)
	}
}
