package server

import (
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

func TestP0SecretAndExecHelpers(t *testing.T) {
	for _, k := range []string{"header.Authorization", "auth-pass", "priv-pass", "key", "apikey"} {
		if !isSecretKey(k) {
			t.Errorf("isSecretKey(%q) = false, want true", k)
		}
	}
	// SNMPv3 auth selects the hash algorithm (md5/sha), not a secret.
	if isSecretKey("auth") {
		t.Error("isSecretKey(\"auth\") should be false for SNMPv3 algorithm name")
	}

	// keepHidden preserves path edits on userinfo URLs for the same host.
	spec := config.RecordSpec{Target: "https://***@api.example.com/v2/health"}
	if !keepHidden(&spec, nil, "https://user:s3cr3t@api.example.com/v1/health") {
		t.Fatal("expected userinfo restoration on same host")
	}
	if spec.Target != "https://user:s3cr3t@api.example.com/v2/health" {
		t.Fatalf("got target %q", spec.Target)
	}
	// Different host must NOT inherit stored URL credentials.
	evil := config.RecordSpec{Target: "https://***@evil.example.net/steal"}
	if keepHidden(&evil, nil, "https://user:s3cr3t@api.example.com/v1/health") {
		t.Fatal("restored userinfo across different host")
	}
	if evil.Target != "https://***@evil.example.net/steal" {
		t.Fatalf("unexpected target mutation: %q", evil.Target)
	}

	// Scrubbed query token is restored when unchanged.
	qcur := "https://api.example.com/hook?token=supersecret123"
	qspec := config.RecordSpec{Target: "https://api.example.com/hook?token=***"}
	if !keepHidden(&qspec, nil, qcur) || qspec.Target != qcur {
		t.Fatalf("query secret not restored cleanly: %q", qspec.Target)
	}

	// execDefs distinguishes Type, manager, count and Region.
	base := &config.Config{Monitors: []*config.Monitor{{
		Name: "svc", Type: "SERVICE", Target: "nginx", Region: "eu",
		Opts: map[string]string{"manager": "systemd", "count": "1"},
	}}}
	changed := &config.Config{Monitors: []*config.Monitor{{
		Name: "svc", Type: "SERVICE", Target: "nginx", Region: "us",
		Opts: map[string]string{"manager": "pm2", "count": "2"},
	}}}
	if execDefs(base)["svc"] == execDefs(changed)["svc"] {
		t.Fatal("execDefs ignored manager/count/region change")
	}

	// redactProbeResult scrubs secret-looking query values from Detail for non-admins.
	res := probe.Result{Detail: "GET https://api.example.com?token=leaked999 failed"}
	redactProbeResult(&res, false, nil)
	if res.Detail == "GET https://api.example.com?token=leaked999 failed" {
		t.Fatalf("res.Detail was not scrubbed: %q", res.Detail)
	}
}

// TestP0HandlerGuards verifies the P0 security boundaries end-to-end through
// the HTTP handlers for a group-restricted non-admin operator.
func TestP0HandlerGuards(t *testing.T) {
	admin := newEnv(t, testBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("PUT", "/api/v1/secrets/tok", map[string]string{"value": "top-secret-val"}, nil); c != 204 {
		t.Fatalf("create secret: %d", c)
	}
	if c := admin.do("POST", "/api/v1/users", map[string]any{
		"username": "op",
		"password": "secret123",
		"role":     "operator",
		"groups":   []string{"ops"},
	}, nil); c != 200 {
		t.Fatalf("create operator: %d", c)
	}

	// Admin monitors: inline credentials in ops, an unrelated monitor in db,
	// and an ops monitor inheriting ${secret:tok} from a $DEFAULT block.
	if c := admin.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{
		"name":   "api",
		"type":   "HTTP",
		"target": "http://192.168.1.50/v1/health",
		"opts":   map[string]string{"bearer": "inline-secret-token", "group": "ops"},
	}}, nil); c != 200 {
		t.Fatalf("add api: %d", c)
	}
	if c := admin.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{
		"name":   "db-secret",
		"type":   "HTTP",
		"target": "http://192.168.1.60/health",
		"opts":   map[string]string{"group": "db"},
	}}, nil); c != 200 {
		t.Fatalf("add db-secret: %d", c)
	}

	op := admin.loginAs("op", "secret123")

	// 1. Operator cannot keep a hidden bearer secret while redirecting target host.
	if c := op.do("PUT", "/api/v1/monitors/api", map[string]any{"record": map[string]any{
		"name":   "api",
		"type":   "HTTP",
		"target": "http://203.0.113.9/steal",
		"opts":   map[string]string{"bearer": "***", "group": "ops"},
	}}, nil); c != 403 {
		t.Fatalf("operator redirected hidden bearer to another host: got %d, want 403", c)
	}

	// 2. Operator cannot keep a hidden bearer secret while attaching a proxy.
	if c := op.do("PUT", "/api/v1/monitors/api", map[string]any{"record": map[string]any{
		"name":   "api",
		"type":   "HTTP",
		"target": "http://192.168.1.50/v1/health",
		"opts":   map[string]string{"bearer": "***", "proxy": "http://203.0.113.9:3128", "group": "ops"},
	}}, nil); c != 403 {
		t.Fatalf("operator added proxy alongside hidden bearer: got %d, want 403", c)
	}

	// 3. Editing only the path on the same endpoint succeeds and retains the stored bearer.
	if c := op.do("PUT", "/api/v1/monitors/api", map[string]any{"record": map[string]any{
		"name":   "api",
		"type":   "HTTP",
		"target": "http://192.168.1.50/v2/health",
		"opts":   map[string]string{"bearer": "***", "group": "ops"},
	}}, nil); c != 200 {
		t.Fatalf("operator same-endpoint path edit with hidden bearer: got %d, want 200", c)
	}
	if m := admin.app.EffectiveConfig().FindMonitor("api"); m == nil || m.Opts["bearer"] != "inline-secret-token" || m.Target != "http://192.168.1.50/v2/health" {
		t.Fatalf("stored monitor corrupted after same-endpoint update: %+v", m)
	}

	// 4. probeOnce returns 404 when an operator probes a monitor name outside their group.
	if c := op.do("POST", "/api/v1/probe", map[string]any{"record": map[string]any{
		"name":   "db-secret",
		"type":   "HTTP",
		"target": "http://192.168.1.51/",
		"opts":   map[string]string{"group": "ops"},
	}}, nil); c != 403 {
		t.Fatalf("operator probed invisible monitor name: got %d, want 403", c)
	}

	// 6. probeOnce blocks direct ${secret:...} reference from non-admin.
	if c := op.do("POST", "/api/v1/probe", map[string]any{"record": map[string]any{
		"name":   "adhoc",
		"type":   "HTTP",
		"target": "http://192.168.1.51/",
		"opts":   map[string]string{"bearer": "${secret:tok}", "group": "ops"},
	}}, nil); c != 403 {
		t.Fatalf("operator probed explicit secret ref: got %d, want 403", c)
	}

	// 7. COMPOSITE monitor creation and update reject members outside operator's allowed groups.
	if c := op.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{
		"name": "comp-bad",
		"type": "COMPOSITE",
		"opts": map[string]string{"members": "api,db-secret", "group": "ops"},
	}}, nil); c != 403 {
		t.Fatalf("operator created COMPOSITE referencing cross-group member: got %d, want 403", c)
	}
	var compErr map[string]any
	if c := op.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{
		"name": "comp-ok",
		"type": "COMPOSITE",
		"opts": map[string]string{"members": "api", "group": "ops"},
	}}, &compErr); c != 200 {
		t.Fatalf("operator created valid COMPOSITE: got %d %v, want 200", c, compErr)
	}
	if c := op.do("PUT", "/api/v1/monitors/comp-ok", map[string]any{"record": map[string]any{
		"name": "comp-ok",
		"type": "COMPOSITE",
		"opts": map[string]string{"members": "api,db-secret", "group": "ops"},
	}}, nil); c != 403 {
		t.Fatalf("operator updated COMPOSITE with cross-group member: got %d, want 403", c)
	}
	if c := admin.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{
		"name": "comp-admin",
		"type": "COMPOSITE",
		"opts": map[string]string{"members": "api,db-secret"},
	}}, nil); c != 200 {
		t.Fatalf("admin created cross-group COMPOSITE: got %d, want 200", c)
	}

	var cfg struct{ Text string }
	if c := admin.do("GET", "/api/v1/config", nil, &cfg); c != 200 {
		t.Fatalf("get config: %d", c)
	}
	withDef := cfg.Text + "\n$DEFAULT header=\"Authorization: Bearer ${secret:tok}\"\ninherited IN HTTP http://192.168.1.55/health group=ops\n$DEFAULT\n"
	if c := admin.do("PUT", "/api/v1/config", map[string]any{"text": withDef}, nil); c != 200 {
		t.Fatalf("put config with default secret: %d", c)
	}

	// 5. probeOnce blocks probing a monitor that inherits ${secret:tok} via $DEFAULT.
	if c := op.do("POST", "/api/v1/probe", map[string]any{"record": map[string]any{
		"name":   "inherited",
		"type":   "HTTP",
		"target": "http://203.0.113.9/exfil",
		"opts":   map[string]string{"group": "ops"},
	}}, nil); c != 403 {
		t.Fatalf("operator probed monitor inheriting $DEFAULT secret: got %d, want 403", c)
	}
}
