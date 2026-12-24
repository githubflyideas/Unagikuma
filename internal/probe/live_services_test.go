//go:build live

package probe

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The other service checks against the real services that
// scripts/live/services.sh starts: what a healthy one answers must pass,
// and a wrong password, a wrong name or a closed port must not.
func TestLiveServices(t *testing.T) {
	const pw, dir = "Unagi-Test-1", "/tmp/live/services/"
	type o = map[string]string
	key, err := os.ReadFile(dir + "userkey")
	if err != nil {
		t.Skip("start scripts/live/services.sh first")
	}
	v3 := o{"template": "snmp", "version": "3", "user": "mon", "auth": "sha", "auth-pass": pw, "priv": "aes", "priv-pass": pw, "oid": "1.3.6.1.2.1.1.6.0"}
	with := func(base o, kv ...string) o {
		out := o{}
		for k, v := range base {
			out[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i]] = kv[i+1]
		}
		return out
	}
	for _, c := range []struct {
		name, typ, target string
		opts              o
		pass              bool
		detail            string
	}{
		{"mqtt", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "mon", "password": pw}, true, ""},
		{"mqtt wrong password", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "mon", "password": "x"}, false, ""},
		{"mqtt no password", "TCP", "127.0.0.1:18830", o{"proto": "mqtt"}, false, ""},
		{"mqtt kept message", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "mon", "password": pw, "topic": "live/temperature", "crit": "> 30"}, true, "kept by the broker: 21.5"},
		{"mqtt json", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "mon", "password": pw, "topic": "live/json", "json-path": "$.t", "json-expect-num": "> 20"}, true, "21.5"},
		{"mqtt keyword", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "mon", "password": pw, "topic": "live/temperature", "keyword": "online"}, false, "does not contain"},
		{"mqtt the broker's own", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "mon", "password": pw, "topic": "$SYS/broker/version", "keyword": "mosquitto"}, true, ""},
		{"mqtt nothing comes", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "mon", "password": pw, "topic": "live/silent/here"}, false, "no message"},
		{"mqtt round trip", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "mon", "password": pw, "topic": "live/check", "roundtrip": "yes"}, true, "sent and received"},
		{"mqtt round trip not allowed", "TCP", "127.0.0.1:18830", o{"proto": "mqtt", "user": "ro", "password": pw, "topic": "live/check", "roundtrip": "yes"}, false, "did not deliver"},
		{"smtp", "TCP", "127.0.0.1:1025", o{"proto": "smtp"}, true, ""},
		{"smtp login", "TCP", "127.0.0.1:1025", o{"proto": "smtp", "user": "mon", "password": pw}, true, ""},
		{"smtp wrong password", "TCP", "127.0.0.1:1025", o{"proto": "smtp", "user": "mon", "password": "x"}, false, ""},
		{"websocket", "TCP", "127.0.0.1:8025", o{"proto": "websocket", "path": "/api/events"}, true, ""},
		{"websocket wrong path", "TCP", "127.0.0.1:8025", o{"proto": "websocket", "path": "/api/v1/info"}, false, ""},
		{"grpc", "TCP", "127.0.0.1:2379", o{"proto": "grpc"}, true, ""},
		{"grpc no such service", "TCP", "127.0.0.1:2379", o{"proto": "grpc", "service": "none.v1.None"}, false, ""},
		{"ssh", "TCP", "127.0.0.1:10022", o{"proto": "ssh"}, true, "OpenSSH"},
		{"sftp key", "TCP", "127.0.0.1:10022", o{"proto": "sftp", "user": "root", "key": string(key)}, true, ""},
		{"sftp wrong password", "TCP", "127.0.0.1:10022", o{"proto": "sftp", "user": "root", "password": "x"}, false, ""},
		{"sftp other host key", "TCP", "127.0.0.1:10022", o{"proto": "sftp", "user": "root", "key": string(key), "fingerprint": "SHA256:" + strings.Repeat("A", 43)}, false, ""},
		{"ssh is not sftp's web server", "TCP", "127.0.0.1:8025", o{"proto": "ssh"}, false, ""},

		{"radius", "UDP", "127.0.0.1:18120", o{"template": "radius", "secret": "radius-secret"}, true, ""},
		{"radius wrong secret", "UDP", "127.0.0.1:18120", o{"template": "radius", "secret": "x"}, false, ""},
		{"sip", "UDP", "127.0.0.1:15060", o{"template": "sip"}, true, "SIP"},
		{"dns", "UDP", "127.0.0.1:1053", o{"template": "dns", "query": "www.live.test", "expect": "192.0.2.10", "aa": "yes", "min-answers": "2"}, true, ""},
		{"dns mx", "UDP", "127.0.0.1:1053", o{"template": "dns", "query": "live.test", "qtype": "MX", "expect": "mail.live.test"}, true, ""},
		{"dns txt", "UDP", "127.0.0.1:1053", o{"template": "dns", "query": "t.live.test", "qtype": "TXT", "expect": "v=live"}, true, ""},
		{"dns no such name", "UDP", "127.0.0.1:1053", o{"template": "dns", "query": "none.live.test"}, false, ""},
		{"dns no such name expected", "UDP", "127.0.0.1:1053", o{"template": "dns", "query": "none.live.test", "rcode": "NXDOMAIN"}, true, ""},
		{"dns other address", "UDP", "127.0.0.1:1053", o{"template": "dns", "query": "www.live.test", "expect": "192.0.2.99"}, false, ""},
		{"ntp", "UDP", "127.0.0.1:1123", o{"template": "ntp"}, true, ""},
		{"ntp stratum", "UDP", "127.0.0.1:1123", o{"template": "ntp", "max-stratum": "3"}, false, ""},
		{"snmp 1", "UDP", "127.0.0.1:1161", o{"template": "snmp", "version": "1", "community": "live", "oid": "1.3.6.1.2.1.1.6.0", "expect": "rack 7"}, true, ""},
		{"snmp 2c", "UDP", "127.0.0.1:1161", o{"template": "snmp", "community": "live", "oid": "1.3.6.1.2.1.1.6.0", "expect": "rack 7"}, true, ""},
		{"snmp 2c other text", "UDP", "127.0.0.1:1161", o{"template": "snmp", "community": "live", "oid": "1.3.6.1.2.1.1.6.0", "expect": "rack 8"}, false, ""},
		{"snmp wrong community", "UDP", "127.0.0.1:1161", o{"template": "snmp", "community": "x", "oid": "1.3.6.1.2.1.1.6.0"}, false, ""},
		{"snmp no such object", "UDP", "127.0.0.1:1161", o{"template": "snmp", "community": "live", "oid": "1.3.6.1.2.1.99.6.0"}, false, ""},
		{"snmp 3", "UDP", "127.0.0.1:1161", with(v3, "expect", "rack 7"), true, ""},
		{"snmp 3 wrong password", "UDP", "127.0.0.1:1161", with(v3, "auth-pass", "Unagi-Test-2"), false, ""},
		{"snmp 3 wrong privacy", "UDP", "127.0.0.1:1161", with(v3, "priv-pass", "Unagi-Test-2"), false, ""},
		{"snmp 3 discovery", "UDP", "127.0.0.1:1161", o{"template": "snmp", "version": "3-discovery"}, true, ""},
		{"closed port", "UDP", "127.0.0.1:1162", o{"template": "snmp"}, false, ""},
		{"docker", "DOCKER", "live-etcd", o{}, true, ""},
		{"docker no such container", "DOCKER", "live-none", o{}, false, ""},
	} {
		spec := Spec{Type: c.typ, Target: c.target, Opts: c.opts, Timeout: 2 * time.Second}
		if err := Validate(spec); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		r := run(t, spec)
		if (r.Vote == VoteOK) != c.pass || !strings.Contains(r.Detail, c.detail) {
			t.Errorf("%s: %s/%s %s", c.name, r.Vote, r.Reason, r.Detail)
		}
		if strings.Contains(r.Detail, pw) || strings.Contains(r.Detail, "radius-secret") {
			t.Errorf("%s: a secret is in the result", c.name)
		}
		t.Logf("%-28s %-14s %5.0f ms  %s", c.name, r.Reason, r.Metrics["latency_ms"], r.Detail)
	}
}
