package importer

import (
	"strings"
	"testing"
)

func nagiosImport(t *testing.T, cfg string) *Result {
	t.Helper()
	cfg = strings.ReplaceAll(strings.ReplaceAll(cfg, "{ ", "{\n "), " }", "\n}")
	res, err := Nagios([]byte(cfg), nil, Options{Now: testNow, Resources: map[string]string{"USER1": "/usr/lib/nagios/plugins"}})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func item(res *Result, source string) *Item {
	for i := range res.Items {
		if res.Items[i].Kind == "monitor" && res.Items[i].Source == source {
			return &res.Items[i]
		}
	}
	return nil
}

const soaOnly = "$FILE revision=2026110901 interval=1h\n"

// A check_http is an HTTP check: a command whose name has "ping" in it is not a ping.
func TestNagiosNameWithPingIsNotAPing(t *testing.T) {
	res := nagiosImport(t, `
define command { command_name check_http_shipping
 command_line $USER1$/check_http -H $HOSTADDRESS$ -u /ship }
define host { host_name shop1
 address 10.0.0.3
 check_command check_http_shipping }
`)
	if it := item(res, "shop1"); it == nil || it.Type != "HTTP" || it.Target != "http://10.0.0.3/ship" {
		t.Fatalf("%+v", it)
	}
}

// A check_command that cannot be converted is never turned into a check of
// another type: it is kept as an invalid script check, paused, with the
// reason, and the report lists it.
func TestNagiosUnconvertibleIsKeptPaused(t *testing.T) {
	res := nagiosImport(t, `
define host { host_name web1
 address 192.0.2.10
 check_command check_http!-u /health }
define host { host_name web2
 address 192.0.2.11
 check_command check_http!-u /health }
define host { host_name db1
 address 10.0.0.9
 check_command check-host-alive }
define service { host_name db1
 service_description MySQL
 check_command check_tcp!3306 }
define service { host_name db1
 service_description Custom
 check_command check_my_thing }
`)
	for _, c := range []struct{ source, call string }{
		{"web1", "check_http!-u /health"}, {"web2", "check_http!-u /health"},
		{"db1 / MySQL", "check_tcp!3306"}, {"db1 / Custom", "check_my_thing"},
	} {
		it := item(res, c.source)
		if it == nil || it.Type != "Not converted (paused)" || it.Target != c.call || it.Status != StatusAttention || !strings.Contains(it.Why, "is not defined") || !strings.Contains(it.Why, "does not check anything") {
			t.Fatalf("%s: %+v", c.source, it)
		}
	}
	if res.Monitors != 5 {
		t.Fatalf("each one is its own monitor, none merged: %d\n%s", res.Monitors, res.Report(ReportOptions{}))
	}
	// It is a real record, paused, in a configuration that loads.
	text, cfg := apply(t, soaOnly, res)
	for _, name := range []string{"web1", "web2", "db1-mysql", "db1-custom"} {
		m := cfg.FindMonitor(name)
		if m == nil || !m.Disabled || m.Type == "HTTP" || m.Type == "PING" || m.Type == "TCP" {
			t.Fatalf("%s: %+v\n%s", name, m, text)
		}
	}
	if !strings.Contains(res.Report(ReportOptions{}), "check_my_thing") {
		t.Fatalf("the report does not name it:\n%s", res.Report(ReportOptions{}))
	}
}

// The time a Nagios plugin allows is carried: -t (10 s when not given), -c
// as the point where a slow answer is a failure, -w as slow.
func TestNagiosTiming(t *testing.T) {
	res := nagiosImport(t, `
define command { command_name check_http
 command_line $USER1$/check_http -I $HOSTADDRESS$ $ARG1$ }
define command { command_name check_tcp
 command_line $USER1$/check_tcp -H $HOSTADDRESS$ -p $ARG1$ $ARG2$ }
define host { host_name web1
 address 192.0.2.10
 check_command check-host-alive }
define service { host_name web1
 service_description Plain
 check_command check_http!-u /a }
define service { host_name web1
 service_description Timed
 check_command check_http!-u /b -t 20 -w 2 -c 5 }
define service { host_name web1
 service_description Port
 check_command check_tcp!22!-t 3 }
`)
	_, cfg := apply(t, soaOnly, res)
	for _, c := range []struct{ name, timeout, degraded string }{
		{"web1-plain", "10s", ""}, {"web1-timed", "5s", "2s"}, {"web1-port", "3s", ""},
	} {
		m := cfg.FindMonitor(c.name)
		if m == nil || m.Timeout.String() != map[string]string{"10s": "10s", "5s": "5s", "3s": "3s"}[c.timeout] {
			t.Fatalf("%s: %+v", c.name, m)
		}
		if c.degraded != "" && m.Degraded.String() != "2s" {
			t.Fatalf("%s degraded: %v", c.name, m.Degraded)
		}
	}
}

// Options of the plugin that the check here does not honour are named, so a
// monitor that checks less is not passed off as the same check.
func TestNagiosOptionsNotCarriedAreNamed(t *testing.T) {
	res := nagiosImport(t, `
define command { command_name check_http
 command_line $USER1$/check_http -I $HOSTADDRESS$ $ARG1$ }
define command { command_name check_tcp
 command_line $USER1$/check_tcp -H $HOSTADDRESS$ -p $ARG1$ $ARG2$ }
define host { host_name web1
 address 192.0.2.10
 check_command check-host-alive }
define service { host_name web1
 service_description Agent
 check_command check_http!-A myagent -R PONG }
define service { host_name web1
 service_description Banner
 check_command check_tcp!25!-e 220 }
define service { host_name web1
 service_description Clean
 check_command check_http!-u /ok }
`)
	if it := item(res, "web1 / Agent"); it == nil || it.Status != StatusAttention || !strings.Contains(it.Why, "-A") || !strings.Contains(it.Why, "-R") {
		t.Fatalf("%+v", it)
	}
	if it := item(res, "web1 / Banner"); it == nil || !strings.Contains(it.Why, "-e") {
		t.Fatalf("%+v", it)
	}
	if it := item(res, "web1 / Clean"); it == nil || it.Status != StatusImported {
		t.Fatalf("a call with nothing left over is plain: %+v", it)
	}
}
