package probe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func appServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nginx_status":
			fmt.Fprint(w, "Active connections: 291 \nserver accepts handled requests\n 16630948 16630940 31070465 \nReading: 6 Writing: 179 Waiting: 106 \n")
		case "/metrics":
			fmt.Fprint(w, "haproxy_backend_status{proxy=\"a\",state=\"UP\"} 1\nhaproxy_backend_status{proxy=\"a\",state=\"DOWN\"} 0\nhaproxy_backend_status{proxy=\"b\",state=\"UP\"} 0\nhaproxy_server_status{proxy=\"a\",server=\"s\",state=\"DOWN\"} 2\nhaproxy_frontend_current_sessions{proxy=\"a\"} 5\n"+
				"haproxy_backend_current_queue{proxy=\"a\"} 0\nhaproxy_backend_active_servers{proxy=\"a\"} 2\nhaproxy_frontend_http_requests_total{proxy=\"a\"} 10\n"+
				"haproxy_frontend_http_responses_total{proxy=\"a\",code=\"5xx\"} 1\nhaproxy_backend_connection_errors_total{proxy=\"a\"} 0\n")
		case "/other":
			fmt.Fprint(w, "<html>welcome</html>")
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAppCheck(t *testing.T) {
	srv := appServer(t)
	spec := func(path string, o map[string]string) Spec {
		return Spec{Type: "HTTP", Target: srv.URL + path, Opts: o}
	}
	r := run(t, spec("/nginx_status", map[string]string{"app": "nginx", "warn": "200"}))
	want(t, r, VoteOK, ReasonOK)
	if r.Metrics["value"] != 291 || r.Metrics["app.reading"] != 6 || r.Metrics["value.counter"] != 0 {
		t.Fatalf("metrics %v", r.Metrics)
	}
	if !strings.Contains(r.Detail, "Active connections 291") {
		t.Fatalf("detail %q", r.Detail)
	}
	// A counter field is flagged, so its rate is what the rules judge.
	r = run(t, spec("/nginx_status", map[string]string{"app": "nginx", "field": "requests", "warn": "1000"}))
	if r.Metrics["value"] != 31070465 || r.Metrics["value.counter"] != 1 {
		t.Fatalf("counter field %v", r.Metrics)
	}
	// Not that application's page: it fails and says so.
	r = run(t, spec("/other", map[string]string{"app": "nginx"}))
	want(t, r, VoteFail, ReasonAssertFailed)
	if !strings.Contains(r.Detail, "not the Nginx status page") {
		t.Fatalf("detail %q", r.Detail)
	}
	// A status error page is an HTTP failure, as for any HTTP check.
	want(t, run(t, spec("/missing", map[string]string{"app": "nginx"})), VoteFail, ReasonHTTPStatus)
	// A metrics page, narrowed to one series.
	r = run(t, spec("/metrics", map[string]string{"app": "haproxy", "field": "servers_down", "crit": "1"}))
	if r.Vote != VoteOK || r.Metrics["value"] != 2 {
		t.Fatalf("haproxy %+v", r)
	}
	r = run(t, spec("/metrics", map[string]string{"app": "haproxy", "select": "proxy=a", "field": "backends_up"}))
	if r.Metrics["value"] != 1 {
		t.Fatalf("select %v", r.Metrics)
	}
	// Narrowed to a proxy that is not on the page: no data about it.
	r = run(t, spec("/metrics", map[string]string{"app": "haproxy", "select": "proxy=zz"}))
	want(t, r, VoteAbstain, ReasonNoData)
}

func TestAppValidate(t *testing.T) {
	for _, c := range []struct {
		o  map[string]string
		ok bool
	}{
		{map[string]string{"app": "nginx"}, true},
		{map[string]string{"app": "nginx", "field": "waiting", "warn": "100", "crit": "200"}, true},
		{map[string]string{"app": "nope"}, false},
		{map[string]string{"app": "nginx", "field": "nope"}, false},
		{map[string]string{"field": "active"}, false},                        // field= without app=
		{map[string]string{"app": "nginx", "select": "proxy=a"}, false},      // a text page has no labels
		{map[string]string{"app": "haproxy", "select": "proxy"}, false},      // not label=value
		{map[string]string{"app": "nginx", "json-path": "$.x"}, false},       // two ways to read the number
		{map[string]string{"app": "nginx", "keyword": "x"}, false},           // the page is read by the profile
		{map[string]string{"app": "nginx", "warn": "500Mbps"}, false},        // a count is not a rate
		{map[string]string{"app": "nginx", "warn": "2k"}, true},              // 2000 connections
		{map[string]string{"app": "nginx", "warn": "<0"}, false},             // never below zero
		{map[string]string{"app": "nginx", "crit": "5", "warn": "9"}, false}, // crit nearer than warn
		{map[string]string{"warn": "5"}, false},                              // nothing to judge
	} {
		err := Validate(Spec{Type: "HTTP", Target: "http://127.0.0.1/x", Opts: c.o})
		if (err == nil) != c.ok {
			t.Errorf("%v: ok=%v, err=%v", c.o, c.ok, err)
		}
	}
	if got := OptionsFor("APP"); len(got) < 10 {
		t.Errorf("options for APP: %v", got)
	}
}

// A total nothing has been counted for yet is not on the page; it is 0,
// not a failure (a restarted Traefik lists requests from the first one).
func TestAppCounterNotYetCounted(t *testing.T) {
	page := []byte("traefik_open_connections{entrypoint=\"web\",protocol=\"TCP\"} 0\n")
	r := appAssertions(Result{Vote: VoteOK}, opts{"app": "traefik", "field": "requests"}, page)
	if r.Vote != VoteOK || r.Metrics["value"] != 0 || r.Metrics["value.counter"] != 1 {
		t.Errorf("requests on a fresh page: %+v", r)
	}
	// A quantity that is missing is still a failure.
	r = appAssertions(Result{Vote: VoteOK}, opts{"app": "traefik", "field": "servers"}, page)
	if r.Vote == VoteOK {
		t.Errorf("servers on a page without services passed: %+v", r)
	}
}

// One value is judged as a text or as a number, not both; a port's limits
// need the traffic they judge.
func TestTextOrNumber(t *testing.T) {
	for _, c := range []struct {
		typ string
		o   map[string]string
		ok  bool
	}{
		{"HTTP", map[string]string{"json-path": "$.x", "json-expect": "ok", "warn": "5"}, false},
		{"HTTP", map[string]string{"json-path": "$.x", "json-expect": "ok"}, true},
		{"HTTP", map[string]string{"json-path": "$.x", "json-expect": "5", "json-expect-num": ">3"}, false},
		{"SNMP", map[string]string{"oid": "1.3.6.1.2.1.1.3.0", "expect": "up", "crit": "5"}, false},
		{"SNMP", map[string]string{"oid": "1.3.6.1.2.1.1.3.0", "expect": "5", "warn": "9"}, true},
		{"SNMP", map[string]string{"oid": "1.3.6.1.2.1.1.3.0", "expect": "5", "expect-num": ">5"}, false},
		{"SNMP", map[string]string{"port": "Gi0/1", "warn": "1.5"}, false},
		{"SNMP", map[string]string{"port": "Gi0/1", "value": "util", "warn": "80"}, true},
		{"SNMP", map[string]string{"port": "Gi0/1", "value": "util", "warn": "150"}, false},
		{"SNMP", map[string]string{"oid": "1.3.6.1.2.1.1.3.0", "value": "in"}, false},
	} {
		typ, target := c.typ, "http://127.0.0.1/x"
		if c.typ == "SNMP" {
			typ, target = "UDP", "127.0.0.1:snmp"
		}
		err := Validate(Spec{Type: typ, Target: target, Opts: c.o})
		if (err == nil) != c.ok {
			t.Errorf("%s %v: ok=%v, err=%v", c.typ, c.o, c.ok, err)
		}
	}
}

// A condition joins comparisons of an application's own fields.
func TestConditionOptions(t *testing.T) {
	for _, c := range []struct {
		typ string
		o   map[string]string
		ok  bool
	}{
		{"HTTP", map[string]string{"app": "nginx", "crit": "active>800 and waiting>500"}, true},
		{"HTTP", map[string]string{"app": "nginx", "crit": "active>800 or waiting>500", "warn": "active>400 and requests>50"}, true},
		{"HTTP", map[string]string{"app": "nginx", "crit": "active>800 and waiting>50%"}, false}, // a count has no percentage
		{"HTTP", map[string]string{"app": "nginx", "crit": "active>800 and nope>5"}, false},      // not an nginx field
		{"HTTP", map[string]string{"app": "nginx", "crit": "active>800 and waiting>5 or idle>1"}, false},
		{"HTTP", map[string]string{"app": "nginx", "crit": "active>800"}, false}, // one comparison
		{"HTTP", map[string]string{"app": "minio", "crit": "free_bytes<1GB or drives_offline>0"}, true},
		{"HTTP", map[string]string{"app": "minio", "crit": "free_bytes<80% or drives_offline>0"}, false},
		{"HTTP", map[string]string{"json-path": "$.x", "crit": "a>1 and b>2"}, false}, // a JSON value has no names
		{"TCP", map[string]string{"proto": "redis", "field": "connected_clients", "crit": "connected_clients>500 and blocked_clients>5"}, true},
		{"TCP", map[string]string{"proto": "redis", "field": "connected_clients", "crit": "used_memory>1GB and evicted_keys>10"}, true},
		{"TCP", map[string]string{"proto": "redis", "field": "connected_clients", "crit": "used_memory>1GB and master_last_io>3"}, false},
	} {
		target := "http://127.0.0.1/x"
		if c.typ == "TCP" {
			target = "127.0.0.1:6379"
		}
		err := Validate(Spec{Type: c.typ, Target: target, Opts: c.o})
		if (err == nil) != c.ok {
			t.Errorf("%s %v: ok=%v, err=%v", c.typ, c.o, c.ok, err)
		}
	}
}

func TestAppAutoMetrics(t *testing.T) {
	srv := appServer(t)
	spec := func(path string, o map[string]string) Spec {
		return Spec{Type: "HTTP", Target: srv.URL + path, Opts: o}
	}
	// Discovery mode without field= succeeds and lists discovered metrics.
	r := run(t, spec("/metrics", map[string]string{"app": "metrics"}))
	want(t, r, VoteOK, ReasonOK)
	if r.Metrics["app.haproxy_frontend_current_sessions"] != 5 || r.Metrics["app.haproxy_frontend_http_responses_total"] != 1 {
		t.Fatalf("discovered metrics: %v", r.Metrics)
	}
	// Selecting a counter metric with # TYPE counter sets value.counter=1.
	page := []byte("# TYPE req_total counter\nreq_total{code=\"5xx\"} 3\nreq_total{code=\"2xx\"} 10\n")
	r = appAssertions(Result{Vote: VoteOK}, opts{"app": "metrics", "field": "req_total", "select": "code=5xx"}, page)
	if r.Vote != VoteOK || r.Metrics["value"] != 3 || r.Metrics["value.counter"] != 1 {
		t.Fatalf("auto counter: %+v", r)
	}
	// A missing metric is no data, not a zero.
	r = appAssertions(Result{Vote: VoteOK}, opts{"app": "metrics", "field": "nope"}, page)
	want(t, r, VoteAbstain, ReasonNoData)
	// Validation accepts app=metrics with or without field=, and checks select=.
	for _, c := range []struct {
		o  map[string]string
		ok bool
	}{
		{map[string]string{"app": "metrics"}, true},
		{map[string]string{"app": "metrics", "field": "custom_metric", "warn": "10", "crit": "20", "for": "5m"}, true},
		{map[string]string{"app": "metrics", "select": "code=5xx", "field": "req_total"}, true},
		{map[string]string{"app": "metrics", "select": "bad"}, false},
		{map[string]string{"app": "metrics", "keyword": "x"}, false},
		// A value rule without field= would never fire: refused, not silent.
		{map[string]string{"app": "metrics", "warn": "10"}, false},
		{map[string]string{"app": "metrics", "crit": "10"}, false},
		{map[string]string{"app": "metrics", "change": "10"}, false},
		{map[string]string{"app": "metrics", "field": "not a metric"}, false},
		{map[string]string{"app": "metrics", "field": "9lives"}, false},
	} {
		err := Validate(Spec{Type: "HTTP", Target: "http://127.0.0.1/metrics", Opts: c.o})
		if (err == nil) != c.ok {
			t.Errorf("%v: ok=%v, err=%v", c.o, c.ok, err)
		}
	}
}

// Label values may contain commas: the pairs handed to the editor are a
// JSON array, so a clicked pair survives whole as select=.
func TestAutoMetricsLabelCommas(t *testing.T) {
	page := []byte("queue_depth{queue=\"a,b\",dc=\"eu,west\"} 7\n")
	r := appAssertions(Result{Vote: VoteOK}, opts{"app": "metrics", "field": "queue_depth"}, page)
	if r.Vote != VoteOK || r.Metrics["value"] != 7 {
		t.Fatalf("comma labels: %+v", r)
	}
	var raw string
	for _, f := range r.Evidence.Decoded {
		if f.Name == "metrics.labels" {
			raw = f.Value
		}
	}
	var pairs []string
	if err := json.Unmarshal([]byte(raw), &pairs); err != nil {
		t.Fatalf("metrics.labels is not a JSON array: %q (%v)", raw, err)
	}
	joined := strings.Join(pairs, "|")
	if !strings.Contains(joined, "queue=a,b") || !strings.Contains(joined, "dc=eu,west") {
		t.Fatalf("label pairs broken: %q", joined)
	}
	// And the pair works as select= whole.
	r = appAssertions(Result{Vote: VoteOK}, opts{"app": "metrics", "field": "queue_depth", "select": "queue=a,b"}, page)
	if r.Vote != VoteOK || r.Metrics["value"] != 7 {
		t.Fatalf("select with comma: %+v", r)
	}
}

// Judging a histogram bucket series says the value sums the buckets and
// how to judge one bucket instead; the editor gets the same marking.
func TestAutoMetricsHistogramHonesty(t *testing.T) {
	page := []byte("# TYPE lat histogram\nlat_bucket{le=\"0.1\"} 5\nlat_bucket{le=\"+Inf\"} 9\nlat_count 9\n")
	r := appAssertions(Result{Vote: VoteOK}, opts{"app": "metrics", "field": "lat_bucket"}, page)
	if r.Vote != VoteOK || !strings.Contains(r.Detail, "histogram buckets summed") || !strings.Contains(r.Detail, "select=le=") {
		t.Fatalf("histogram detail: %+v", r)
	}
	marked := false
	for _, f := range r.Evidence.Decoded {
		if f.Name == "metrics.histogram" && strings.Contains(f.Value, "lat_bucket") {
			marked = true
		}
	}
	if !marked {
		t.Fatalf("metrics.histogram marking missing: %+v", r.Evidence)
	}
	// Narrowed to one bucket, the sum is that bucket alone.
	r = appAssertions(Result{Vote: VoteOK}, opts{"app": "metrics", "field": "lat_bucket", "select": "le=0.1"}, page)
	if r.Vote != VoteOK || r.Metrics["value"] != 5 {
		t.Fatalf("one bucket: %+v", r)
	}
}
