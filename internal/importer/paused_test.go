package importer

import (
	"strings"
	"testing"
)

// Every imported monitor starts paused, whatever the source said: an
// import never starts checking or alerting on its own. A monitor that
// checks less than the original did is also named in the report.
func TestGatusLessStrictIsPaused(t *testing.T) {
	r, err := Gatus([]byte(`endpoints:
  - name: api
    url: https://api.example.com/health
    interval: 30s
    conditions:
      - "[STATUS] == 200"
      - "[RESPONSE_TIME] < 300"
  - name: site
    url: https://www.example.com/
    conditions:
      - "[STATUS] == 200"
    alerts:
      - type: slack
`), nil, Options{Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	_, cfg := apply(t, soaOnly, r)
	if m := cfg.FindMonitor("api"); m == nil || !m.Disabled {
		t.Fatalf("a dropped condition: %+v\n%s", m, r.Report(ReportOptions{}))
	}
	if m := cfg.FindMonitor("site"); m == nil || !m.Disabled {
		t.Fatalf("every import starts paused, alerts-only included: %+v", m)
	}
	if !strings.Contains(r.Report(ReportOptions{}), "starts paused") {
		t.Fatalf("the report does not say all start paused:\n%s", r.Report(ReportOptions{}))
	}
	if !strings.Contains(r.Report(ReportOptions{}), "imported paused") {
		t.Fatalf("the report does not say so:\n%s", r.Report(ReportOptions{}))
	}
}

func TestKumaApproximationsArePaused(t *testing.T) {
	data := []byte(`{"version":"1.23.0","monitorList":[
	 {"id":1,"name":"ts","type":"tailscale-ping","hostname":"node1","interval":60,"active":true},
	 {"id":2,"name":"web","type":"http","url":"https://example.com/","interval":60,"active":true},
	 {"id":3,"name":"login","type":"http","url":"https://example.com/a","interval":60,"active":true,"authMethod":"ntlm"}],
	 "notificationList":[],"maintenanceList":[{"id":1,"title":"Off window","active":false,"strategy":"manual"}]}`)
	r, err := Kuma(data, nil, Options{Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	_, cfg := apply(t, soaOnly, r)
	if m := cfg.FindMonitor("ts"); m == nil || !m.Disabled {
		t.Fatalf("tailscale-ping is not a ping: %+v", m)
	}
	if m := cfg.FindMonitor("login"); m == nil || !m.Disabled {
		t.Fatalf("a login that was not carried over: %+v", m)
	}
	if m := cfg.FindMonitor("web"); m == nil || !m.Disabled {
		t.Fatalf("a plain http check also starts paused: %+v", m)
	}
	for _, it := range r.Items {
		if it.Source == "Off window" && it.Status != StatusLeftOut {
			t.Fatalf("a window that was turned off must not become active: %+v", it)
		}
	}
}
