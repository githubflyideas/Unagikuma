//go:build live

package probe

import (
	"strings"
	"testing"
)

// The checks that sign in and read a value, against the real services that
// scripts/live/deep.sh starts in containers. Both sides are held to: what
// must succeed, with its number, and what must be refused, with its reason.
func TestLiveDeep(t *testing.T) {
	const pw = "Unagi-Test-1"
	type o = map[string]string
	for _, c := range []struct {
		name, target string
		opts         o
		reason       string // "" for a check that must pass
		value        float64
		detail       string
	}{
		{"rabbitmq answers", "127.0.0.1:5673", o{"proto": "amqp"}, "", -1, "connection.start"},
		{"rabbitmq login", "127.0.0.1:5673", o{"proto": "amqp", "user": "root", "password": pw}, "", -1, "login ok"},
		{"rabbitmq queue", "127.0.0.1:5673", o{"proto": "amqp", "user": "root", "password": pw, "queue": "orders"}, "", 3, "3 messages ready"},
		{"rabbitmq consumers", "127.0.0.1:5673", o{"proto": "amqp", "user": "root", "password": pw, "queue": "orders", "field": "consumers"}, "", 0, "0 consumers"},
		{"rabbitmq vhost", "127.0.0.1:5673", o{"proto": "amqp", "user": "root", "password": pw, "vhost": "shop"}, "", -1, "shop"},
		{"rabbitmq wrong password", "127.0.0.1:5673", o{"proto": "amqp", "user": "root", "password": "x"}, ReasonAuthError, -1, "refused the login"},
		{"rabbitmq no vhost", "127.0.0.1:5673", o{"proto": "amqp", "user": "root", "password": pw, "vhost": "none"}, ReasonAuthError, -1, "none"},
		{"rabbitmq vhost not allowed", "127.0.0.1:5673", o{"proto": "amqp", "user": "ro", "password": pw, "vhost": "shop"}, ReasonAuthError, -1, "shop"},
		{"rabbitmq no queue", "127.0.0.1:5673", o{"proto": "amqp", "user": "root", "password": pw, "queue": "none"}, ReasonAssertFailed, -1, "none"},

		{"kafka 3 answers", "127.0.0.1:9391", o{"proto": "kafka"}, "", -1, "ApiVersions"},
		{"kafka 3 plain", "127.0.0.1:9391", o{"proto": "kafka", "user": "mon", "password": pw}, "", 1, "1 brokers"},
		{"kafka 3 scram 256", "127.0.0.1:9391", o{"proto": "kafka", "user": "scr", "password": pw, "mechanism": "scram-sha-256"}, "", 1, "1 brokers"},
		{"kafka 3 scram 512", "127.0.0.1:9391", o{"proto": "kafka", "user": "scr", "password": pw, "mechanism": "scram-sha-512", "topic": "orders"}, "", 0, "6 partitions"},
		{"kafka 3 wrong password", "127.0.0.1:9391", o{"proto": "kafka", "user": "mon", "password": "x"}, ReasonAuthError, -1, "refused the sign-in"},
		{"kafka 3 scram wrong", "127.0.0.1:9391", o{"proto": "kafka", "user": "scr", "password": "x", "mechanism": "scram-sha-256"}, ReasonAuthError, -1, "refused the sign-in"},
		{"kafka 3 no topic", "127.0.0.1:9391", o{"proto": "kafka", "user": "mon", "password": pw, "topic": "not-there"}, ReasonAssertFailed, -1, "no topic not-there"},
		{"kafka 3 still no topic", "127.0.0.1:9391", o{"proto": "kafka", "user": "mon", "password": pw, "topic": "not-there"}, ReasonAssertFailed, -1, "no topic not-there"}, // asking did not create it
		{"kafka 3 not signed in", "127.0.0.1:9391", o{"proto": "kafka", "topic": "orders"}, ReasonAuthError, -1, "sign-in"},
		{"kafka 4 plain", "127.0.0.1:9411", o{"proto": "kafka", "user": "mon", "password": pw, "topic": "orders", "field": "partitions"}, "", 6, "6 partitions"},
		{"kafka 4 scram", "127.0.0.1:9411", o{"proto": "kafka", "user": "scr", "password": pw, "mechanism": "scram-sha-512", "field": "offline"}, "", 0, "all topics"},

		{"mongodb 8 answers", "127.0.0.1:27018", o{"proto": "mongodb"}, "", -1, "hello ok"},
		{"mongodb 8 login", "127.0.0.1:27018", o{"proto": "mongodb", "user": "mon", "password": pw}, "", -1, "login ok, standalone"},
		{"mongodb 8 role", "127.0.0.1:27018", o{"proto": "mongodb", "user": "mon", "password": pw, "role": "primary"}, ReasonAssertFailed, -1, "standalone, expected primary"},
		{"mongodb 8 field", "127.0.0.1:27018", o{"proto": "mongodb", "user": "mon", "password": pw, "field": "globalLock.activeClients.total"}, "", 0, "activeClients.total"},
		{"mongodb 8 count", "127.0.0.1:27018", o{"proto": "mongodb", "user": "mon", "password": pw, "database": "shop", "collection": "orders", "filter": `{"status":"failed"}`}, "", 2, "2 documents"},
		{"mongodb 8 other database", "127.0.0.1:27018", o{"proto": "mongodb", "user": "app", "password": pw, "auth-source": "shop", "database": "shop", "collection": "orders", "filter": `{"n":{"$gte":2}}`}, "", 2, "2 documents"},
		{"mongodb 8 not allowed", "127.0.0.1:27018", o{"proto": "mongodb", "user": "app", "password": pw, "auth-source": "shop", "field": "connections.current"}, ReasonNoData, -1, "clusterMonitor"},
		{"mongodb 8 wrong password", "127.0.0.1:27018", o{"proto": "mongodb", "user": "mon", "password": "x"}, ReasonAuthError, -1, "refused the login"},
		{"mongodb 8 no field", "127.0.0.1:27018", o{"proto": "mongodb", "user": "mon", "password": pw, "field": "no.such"}, ReasonNoData, -1, "no.such"},
		{"mongodb 4 sha1", "127.0.0.1:27014", o{"proto": "mongodb", "user": "old", "password": pw, "field": "asserts.msg"}, "", 0, "asserts.msg"},
		{"mongodb 4 sha1 wrong", "127.0.0.1:27014", o{"proto": "mongodb", "user": "old", "password": "x"}, ReasonAuthError, -1, "refused the login"},

		{"mssql answers", "127.0.0.1:1434", o{"proto": "mssql"}, "", -1, "SQL Server 16."},
		{"mssql login", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw}, "", -1, "SELECT 1 ok"},
		{"mssql query", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "query": "SELECT count(*) FROM sys.databases"}, "", 4, "= 4"},
		{"mssql decimal", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "query": "SELECT CAST(-12.50 AS decimal(9,3))"}, "", -12.5, "= -12.5"},
		{"mssql money", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "query": "SELECT CAST(3.07 AS money)"}, "", 3.07, "= 3.07"},
		{"mssql float", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "query": "SELECT CAST(0.25 AS real)"}, "", 0.25, "= 0.25"},
		{"mssql text number", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "query": "SELECT N'42' AS n, 'x' AS y, NULL AS z, getdate(), newid(), CAST('a' AS nvarchar(max)), CAST('<a/>' AS xml)"}, "", 42, "= 42"},
		{"mssql null", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "query": "SELECT CAST(NULL AS bigint)"}, ReasonNoData, -1, "NULL"},
		{"mssql rows", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "query": "SELECT database_id FROM sys.databases"}, ReasonNoData, -1, "more than one row"},
		{"mssql no table", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "query": "SELECT n FROM nothing"}, ReasonNoData, -1, "nothing"},
		{"mssql wrong password", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": "x"}, ReasonAuthError, -1, "refused the login"},
		{"mssql no database", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "database": "none"}, ReasonAssertFailed, -1, "none"},
		{"mssql verified certificate", "127.0.0.1:1434", o{"proto": "mssql", "user": "sa", "password": pw, "ssl": "yes"}, ReasonTLS, -1, "certificate"},
	} {
		r := run(t, Spec{Type: "TCP", Target: c.target, Opts: c.opts})
		ok := r.Vote == VoteOK
		switch {
		case c.reason == "" && !ok, c.reason != "" && (ok || r.Reason != c.reason):
			t.Errorf("%s: %s %s", c.name, r.Reason, r.Detail)
		case !strings.Contains(r.Detail, c.detail):
			t.Errorf("%s: detail %q lacks %q", c.name, r.Detail, c.detail)
		}
		if c.value >= 0 && c.reason == "" && r.Metrics["value"] != c.value || c.value < -1 && r.Metrics["value"] != c.value {
			t.Errorf("%s: value %v, want %v (%s)", c.name, r.Metrics["value"], c.value, r.Detail)
		}
		if strings.Contains(r.Detail, pw) {
			t.Errorf("%s: the password is in the result", c.name)
		}
		t.Logf("%-28s %-14s %5.0f ms  %s", c.name, r.Reason, r.Metrics["latency_ms"], r.Detail)
	}
}
