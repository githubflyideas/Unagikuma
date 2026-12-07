package server

import (
	"encoding/json"
	"strings"
	"testing"
)

// The audit keeps the fetch (without the secret part of the link or any
// credential) and the import. The black-box eval cannot read the audit of an
// unregistered installation, so this is checked here.
func TestHostlistAudit(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	e.register()
	// A link this machine refuses is still recorded, masked.
	e.do("POST", "/api/v1/hostlist/preview", map[string]any{
		"url":  "http://127.0.0.1:9/export/LINKSECRET0123456789abcdef",
		"auth": map[string]any{"kind": "bearer", "token": "Tok-audit-31"},
	}, nil)
	var pv map[string]any
	if c := e.do("POST", "/api/v1/hostlist/preview", map[string]any{"data": `{"hosts":[{"id":"au1","address":"10.9.5.1"}]}`}, &pv); c != 200 {
		t.Fatalf("preview: %d", c)
	}
	if c := e.do("POST", "/api/v1/hostlist/import", map[string]any{"items": []map[string]any{{"id": "au1", "address": "10.9.5.1", "adds": []map[string]any{{"kind": "ping"}}}}}, nil); c != 200 {
		t.Fatalf("import: %d", c)
	}
	var log struct{ Items []auditItem }
	if c := e.do("GET", "/api/v1/audit?limit=200", nil, &log); c != 200 {
		t.Fatalf("audit: %d", c)
	}
	b, _ := json.Marshal(log.Items)
	all := string(b)
	for _, bad := range []string{"LINKSECRET0123456789abcdef", "Tok-audit-31"} {
		if strings.Contains(all, bad) {
			t.Errorf("the audit holds %q", bad)
		}
	}
	var seen = map[string]*auditItem{}
	for i := range log.Items {
		seen[log.Items[i].Action] = &log.Items[i]
	}
	if p := seen["hostlist.preview"]; p == nil || p.Detail["sha256"] == nil {
		t.Errorf("no preview entry with the digest: %+v", p)
	}
	imp := seen["hostlist.import"]
	if imp == nil || !strings.Contains(all, "au1-ping") {
		t.Fatalf("no import entry: %+v", imp)
	}
	var risk struct {
		Items []struct{ Action, Risk string }
	}
	e.do("GET", "/api/v1/audit?limit=200", nil, &risk)
	for _, it := range risk.Items {
		if it.Action == "hostlist.import" && it.Risk != "high" {
			t.Errorf("the import is not marked high risk: %q", it.Risk)
		}
	}
}
