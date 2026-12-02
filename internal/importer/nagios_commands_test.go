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

// A check_http stays an HTTP check: a command whose name has "ping" in it
// is not a ping, and a command the files do not define is read as the
// standard one Nagios ships with.
func TestNagiosHTTPIsNotImportedAsPing(t *testing.T) {
	t.Run("name with ping inside", func(t *testing.T) {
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
	})
	t.Run("host check, command not in the files", func(t *testing.T) {
		res := nagiosImport(t, `
define host { host_name web1
 address 192.0.2.10
 check_command check_http!-u /health }
`)
		it := item(res, "web1")
		if it == nil || it.Type != "HTTP" || it.Target != "http://192.0.2.10/health" || it.Status != StatusAttention || !strings.Contains(it.Why, "standard Nagios definition") {
			t.Fatalf("%+v", it)
		}
	})
	t.Run("service, command not in the files", func(t *testing.T) {
		res := nagiosImport(t, `
define host { host_name web1
 address 192.0.2.10
 check_command check-host-alive }
define service { host_name web1
 service_description HTTP
 check_command check_http }
`)
		if it := item(res, "web1 / HTTP"); it == nil || it.Type != "HTTP" || it.Target != "http://192.0.2.10/" {
			t.Fatalf("%+v", it)
		}
		if it := item(res, "web1"); it == nil || it.Type != "Ping" {
			t.Fatalf("host: %+v", it)
		}
	})
	t.Run("tcp with a port", func(t *testing.T) {
		res := nagiosImport(t, `
define service { host_name db1
 service_description MySQL
 check_command check_tcp!3306 }
define host { host_name db1
 address 10.0.0.9 }
`)
		if it := item(res, "db1 / MySQL"); it == nil || it.Type != "TCP port" || it.Target != "10.0.0.9:3306" {
			t.Fatalf("%+v", it)
		}
	})
	t.Run("an unknown command is still left out", func(t *testing.T) {
		res := nagiosImport(t, `
define host { host_name web1
 address 192.0.2.10
 check_command check-host-alive }
define service { host_name web1
 service_description Custom
 check_command check_my_thing }
`)
		if it := item(res, "web1 / Custom"); it == nil || it.Status != StatusLeftOut || !strings.Contains(it.Why, "not defined") {
			t.Fatalf("%+v", it)
		}
	})
}
