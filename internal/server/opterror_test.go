package server

import (
	"net/http"
	"strings"
	"testing"
)

// noisyConf has a warning of its own before anything a test adds: a
// refused save must talk about the monitor being saved, not about it.
const noisyConf = "$FILE revision=2026122401\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\nr1 IN DNS 10.9.9.9\nup IN TCP 10.9.9.8:80\n"

type refusal struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Option      string `json:"option"`
	Location    *Location
	Diagnostics []struct {
		Message string `json:"message"`
	} `json:"diagnostics"`
}

func (e *env) refused(t *testing.T, lang, path string, record map[string]any) refusal {
	t.Helper()
	var r refusal
	if code := e.do("POST", path, map[string]any{"record": record}, &r, "Accept-Language", lang); code != http.StatusBadRequest {
		t.Fatalf("%v: answered %d, want 400: %+v", record, code, r)
	}
	return r
}

// A refused monitor names the option at fault, in the caller's language,
// and never quotes a warning about another monitor.
func TestRefusedMonitorNamesItsOption(t *testing.T) {
	e := newEnv(t, noisyConf, nil)
	e.setup()
	rec := func(typ, target string, opts map[string]string) map[string]any {
		return map[string]any{"name": "x", "type": typ, "target": target, "opts": opts}
	}
	for _, c := range []struct {
		record map[string]any
		option string
		zh     string
	}{
		{rec("RADIUS", "10.0.0.5", nil), "secret", "必填项"},
		{rec("SFTP", "10.0.0.5", map[string]string{"user": "u"}), "password", "必填项"},
		{rec("SFTP", "10.0.0.5", nil), "user", "必填项"},
		{rec("COMPOSITE", "", nil), "members", "必填项"},
		{rec("SNMP", "10.0.0.5", map[string]string{"version": "3"}), "user", "必填项"},
		{rec("SNMP", "10.0.0.5", map[string]string{"version": "3", "user": "u", "auth": "sha", "auth-pass": "short"}), "auth-pass", "不得少于"},
		{rec("PING", "10.0.0.5", map[string]string{"count": "99"}), "count", "1 到 20"},
		{rec("SNMP", "10.0.0.5", map[string]string{"user": "u"}), "user", "version=3"},
		{rec("MSSQL", "10.0.0.5", map[string]string{"database": "app"}), "database", "user="},
		{rec("AMQP", "10.0.0.5", map[string]string{"change": "50%"}), "change", "queue="},
		{rec("TCP", "10.0.0.5:80", map[string]string{"timeout": "1h"}), "timeout", "100ms 到 10m"},
		{rec("TCP", "10.0.0.5:80", map[string]string{"attempts": "0"}), "attempts", "1 到 100"},
		{rec("TCP", "10.0.0.5:80", map[string]string{"family": "5"}), "family", "4, 6"},
		{rec("HTTP", "http://10.0.0.5/", map[string]string{"expect": "ok"}), "expect", "200-299"},
		{rec("HTTP", "http://10.0.0.5/", map[string]string{"keyword-regex": "a("}), "keyword-regex", "取值无效"},
		{rec("UDP", "10.0.0.5:9999", map[string]string{"accept-from": "any"}), "accept-from", "same-ip"},
		{rec("PING", "10.0.0.5", map[string]string{"loss": "lots"}), "loss", "20%"},
		{rec("SNMP", "10.0.0.5", map[string]string{"oid": "x.y"}), "oid", "1.3.6.1"},
		{rec("HTTP", "http://10.0.0.5/", map[string]string{"basic": "nocolon"}), "basic", "user:"},
		{rec("POSTGRES", "10.0.0.5", map[string]string{"user": "u", "query": "DELETE FROM t"}), "query", "只读的 SELECT"},
		{rec("ORACLE", "10.0.0.5", map[string]string{"user": "u", "password": "p", "query": "SELECT n FROM t@other"}), "query", "只读的 SELECT"},
		{rec("DOMAIN", "nodot", nil), "target", "example.com"},
		{rec("HTTP", "example.com", nil), "target", "https://example.com"},
		{rec("UDP", "10.0.0.5", nil), "target", "10.0.0.1:ntp"},
		{rec("DOCKER", "a/b", nil), "target", "web"},
		{rec("TCP", "", nil), "target", "必填项"},
	} {
		for _, path := range []string{"/api/v1/monitors", "/api/v1/probe"} {
			if path == "/api/v1/probe" && c.record["type"] == "COMPOSITE" {
				continue
			}
			r := e.refused(t, "zh", path, c.record)
			if r.Option != c.option || !strings.Contains(r.Message, c.zh) {
				t.Errorf("%s %v: option %q message %q, want %q and %q", path, c.record, r.Option, r.Message, c.option, c.zh)
			}
			if strings.Contains(r.Message, "reflection") || strings.Contains(r.Message, "/") && !strings.Contains(c.zh, "/") {
				t.Errorf("%s %v: the message quotes a path or another monitor: %q", path, c.record, r.Message)
			}
			if len(r.Diagnostics) == 0 {
				t.Errorf("%s %v: the diagnostics are gone", path, c.record)
			}
		}
	}
}

// The first error, not the first diagnostic, is what a refused file is
// reported by: message, place and quota code.
func TestRefusedConfigReportsTheErrorNotAWarning(t *testing.T) {
	e := newEnv(t, noisyConf, nil)
	e.setup()
	var r struct {
		Message  string    `json:"message"`
		Location *Location `json:"location"`
	}
	text := noisyConf + "bad IN TCP 10.0.0.1:80 family=9\n"
	if code := e.do("PUT", "/api/v1/config", map[string]string{"text": text}, &r); code != 400 {
		t.Fatalf("answered %d", code)
	}
	if !strings.Contains(r.Message, "family") || r.Location == nil || r.Location.Line != 6 {
		t.Errorf("message %q location %+v, want the family error on line 6", r.Message, r.Location)
	}
}

// The schema the form is built from.
func TestMonitorSchema(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	var s struct {
		Types    map[string][]map[string]any `json:"types"`
		Defaults map[string]string           `json:"defaults"`
	}
	if code := e.do("GET", "/api/v1/monitor_schema", nil, &s); code != 200 {
		t.Fatalf("answered %d", code)
	}
	var opts map[string][]string
	e.do("GET", "/api/v1/monitor_options", nil, &opts)
	if len(s.Types) != 35 || len(opts) != 35 {
		t.Fatalf("%d types in the schema, %d in the options", len(s.Types), len(opts))
	}
	for typ, list := range s.Types {
		if len(list) != len(opts[typ]) {
			t.Errorf("%s: %d options described, %d listed", typ, len(list), len(opts[typ]))
		}
	}
	for _, k := range []string{"interval", "timeout", "retry", "attempts", "recover-attempts", "cert-days", "cert-critical-days", "loss", "grace"} {
		if s.Defaults[k] == "" {
			t.Errorf("no default for %s: %v", k, s.Defaults)
		}
	}
}
