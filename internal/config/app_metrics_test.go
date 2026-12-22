package config

import "testing"

func TestAppMetricsTarget(t *testing.T) {
	src := `@ IN SOA t. admin.localhost. ( 2026102801 1h 1h 5m 1 )
m1 IN APP http://10.0.0.5:8404/metrics app=metrics field=http_requests_total warn=100
m2 IN APP 10.0.0.5:9100 app=metrics
m3 IN APP metrics.internal app=metrics
`
	_, cfg, diags := load(t, src)
	if HasErrors(diags) {
		t.Fatalf("build errors: %v", diags)
	}
	want := map[string]string{
		"m1": "http://10.0.0.5:8404/metrics",
		"m2": "http://10.0.0.5:9100/metrics",
		"m3": "http://metrics.internal:80/metrics",
	}
	for name, url := range want {
		m := cfg.FindMonitor(name)
		if m == nil || m.Type != "HTTP" || m.Written != "APP" || m.Target != url || m.Opts["app"] != "metrics" {
			t.Errorf("%s: got %+v, want HTTP/APP %s", name, m, url)
		}
	}
}
