package importer

import (
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// The monitors of one service each keep what Uptime Kuma asked, and every
// password goes into a secret: want is what the record must hold, none
// what it must not.
func TestKumaServices(t *testing.T) {
	for _, c := range []struct {
		name   string
		m      string // the monitor's JSON, without its name
		typ    string // "" when it must be left out, with a reason
		target string
		want   map[string]string
		pass   string // the secret kept
		paused bool
		why    string
	}{
		{"mqtt", `"type":"mqtt","hostname":"mqtts://b.example","port":8883,"mqttUsername":"u","mqttPassword":"PW","mqttTopic":"sensors/1","mqttSuccessMessage":"online"`, "MQTT", "b.example:8883", map[string]string{"user": "u", "tls": "yes", "topic": "sensors/1", "keyword": "online"}, "PW", false, ""},
		{"mqtt json", `"type":"mqtt","hostname":"b.example","port":1883,"mqttTopic":"s/+","mqttCheckType":"json-query","mqttSuccessMessage":"x","jsonPath":"$.t","jsonPathOperator":"<","expectedValue":"30"`, "MQTT", "b.example:1883", map[string]string{"topic": "s/+", "json-path": "$.t", "json-expect-num": "<30"}, "", false, ""},
		{"mqtt ws", `"type":"mqtt","hostname":"wss://b.example","port":443`, "", "", nil, "", false, "wss://"},
		{"steam", `"type":"steam","hostname":"g.example","port":27015`, "STEAM", "g.example:27015", nil, "", false, ""},
		{"minecraft", `"type":"gamedig","game":"minecraft","hostname":"g.example","port":25565`, "MINECRAFT", "g.example:25565", nil, "", false, ""},
		{"another game", `"type":"gamedig","game":"quake3","hostname":"g.example","port":27960`, "", "", nil, "", false, "quake3"},
		{"smtp tls", `"type":"smtp","hostname":"m.example","port":465,"smtpSecurity":"secure"`, "SMTP", "m.example:465", map[string]string{"tls": "yes"}, "", false, ""},
		{"radius", `"type":"radius","hostname":"r.example","radiusSecret":"PW"`, "RADIUS", "r.example", nil, "PW", true, "does not log in"},
		{"radius no secret", `"type":"radius","hostname":"r.example"`, "", "", nil, "", false, "shared secret"},
		{"tailscale", `"type":"tailscale-ping","hostname":"node1"`, "TAILSCALE", "node1", nil, "", false, "tailscale"},
		{"manual down", `"type":"manual","manual_status":0`, "MANUAL", "", map[string]string{"status": "down"}, "", false, ""},
		{"system service", `"type":"system-service","system_service_name":"nginx"`, "SERVICE", "nginx", nil, "", false, "service manager"},

		{"mongodb", `"type":"mongodb","databaseConnectionString":"mongodb://mon:P%40W@m1.example:27018/shop?authSource=users&tls=true","databaseQuery":"{\"ping\": 1}"`, "MONGODB", "m1.example:27018", map[string]string{"user": "mon", "auth-source": "users", "tls": "yes"}, "P@W", false, ""},
		{"mongodb set", `"type":"mongodb","databaseConnectionString":"mongodb://mon:PW@m1.example:27017,m2.example:27017/?replicaSet=rs0"`, "MONGODB", "m1.example:27017", map[string]string{"user": "mon"}, "PW", false, "first one"},
		{"mongodb command", `"type":"mongodb","databaseConnectionString":"mongodb://m1.example","databaseQuery":"{\"dbStats\":1}"`, "MONGODB", "m1.example", map[string]string{"command": `{"dbStats":1}`}, "", false, ""},
		{"mongodb command judged", `"type":"mongodb","databaseConnectionString":"mongodb://m1.example/shop","databaseQuery":"{\"dbStats\":1}","jsonPath":"$.ok","expectedValue":"1"`, "MONGODB", "m1.example", map[string]string{"command": `{"dbStats":1}`, "database": "shop", "json-path": "$.ok", "json-expect": "1"}, "", false, ""},
		{"mongodb command that writes", `"type":"mongodb","databaseConnectionString":"mongodb://m1.example","databaseQuery":"{\"insert\":\"t\",\"documents\":[{\"a\":1}]}"`, "MONGODB", "m1.example", nil, "", true, "only commands that read"},
		{"mongodb srv", `"type":"mongodb","databaseConnectionString":"mongodb+srv://mon:PW@c.example/"`, "", "", nil, "", false, "DNS"},

		{"sql server", `"type":"sqlserver","databaseConnectionString":"Server=db.example,1433;Database=shop;User Id=sa;Password='P;W=''1';Encrypt=true;TrustServerCertificate=Yes"`, "MSSQL", "db.example:1433", map[string]string{"user": "sa", "database": "shop"}, "P;W='1", false, ""},
		{"sql server verified", `"type":"sqlserver","databaseConnectionString":"data source=tcp:db.example;uid=sa;pwd=PW","databaseQuery":"SELECT count(*) FROM t"`, "MSSQL", "db.example", map[string]string{"user": "sa", "ssl": "yes"}, "PW", false, "query"},
		{"sql server instance", `"type":"sqlserver","databaseConnectionString":"Server=db.example\\SHOP;User Id=sa;Password=PW;Encrypt=false"`, "MSSQL", "db.example", map[string]string{"user": "sa"}, "PW", true, "instance SHOP"},
		{"sql server windows login", `"type":"sqlserver","databaseConnectionString":"Server=db.example;Integrated Security=true"`, "MSSQL", "db.example", nil, "", true, "Windows"},
		{"sql server nothing", `"type":"sqlserver","databaseConnectionString":"nonsense"`, "", "", nil, "", false, "no server"},

		{"kafka", `"type":"kafka-producer","kafkaProducerBrokers":["k1.example:9094","k2.example:9094"],"kafkaProducerTopic":"orders","kafkaProducerSsl":1,"kafkaProducerSaslOptions":{"mechanism":"scram-sha-512","username":"u","password":"PW"}`, "KAFKA", "k1.example:9094", map[string]string{"user": "u", "mechanism": "scram-sha-512", "topic": "orders", "tls": "yes", "cluster": "k2.example:9094"}, "PW", false, "reads it back"},
		{"kafka as text", `"type":"kafka-producer","kafkaProducerBrokers":"[\"k1.example:9092\"]","kafkaProducerTopic":"orders","kafkaProducerSaslOptions":"{\"mechanism\":\"None\"}"`, "KAFKA", "k1.example:9092", map[string]string{"topic": "orders", "roundtrip": "yes"}, "", false, "reads it back"},
		{"kafka message", `"type":"kafka-producer","kafkaProducerBrokers":["k1.example:9092"],"kafkaProducerTopic":"beat","kafkaProducerMessage":"{\"ok\":true}","kafkaProducerAllowAutoTopicCreation":true`, "KAFKA", "k1.example:9092", map[string]string{"topic": "beat", "roundtrip": "yes", "message": `{"ok":true}`}, "", false, "create the topic"},
		{"kafka aws", `"type":"kafka-producer","kafkaProducerBrokers":["k"],"kafkaProducerSaslOptions":{"mechanism":"aws"}`, "", "", nil, "", false, "aws"},
		{"rabbitmq", `"type":"rabbitmq","rabbitmqNodes":["https://r1.example:15672/","https://r2.example:15672/"],"rabbitmqUsername":"u","rabbitmqPassword":"PW"`, "HTTP", "https://r1.example:15672/api/health/checks/alarms/", nil, "u:PW", false, "first one"},
		{"websocket", `"type":"websocket-upgrade","url":"wss://w.example/live?x=1"`, "WEBSOCKET", "w.example:443", map[string]string{"tls": "yes", "path": "/live?x=1"}, "", false, ""},

		{"snmp", `"type":"snmp","hostname":"s.example","port":161,"snmpOid":".1.3.6.1.2.1.1.3.0","snmpVersion":"2c","radiusPassword":"PW","jsonPathOperator":">=","expectedValue":"5"`, "SNMP", "s.example", map[string]string{"oid": "1.3.6.1.2.1.1.3.0", "expect-num": ">= 5"}, "PW", false, ""},
		{"snmp text", `"type":"snmp","hostname":"s.example","snmpOid":"1.3.6","jsonPathOperator":"==","expectedValue":"up"`, "SNMP", "s.example", map[string]string{"oid": "1.3.6", "expect": "up"}, "", false, ""},
		{"snmp contains", `"type":"snmp","hostname":"s.example","snmpOid":"1.3.6","jsonPathOperator":"contains","expectedValue":"up"`, "SNMP", "s.example", map[string]string{"oid": "1.3.6"}, "", true, "contains up"},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := `{"version":"1.23.0","notificationList":[],"monitorList":[{"id":1,"name":"m1","interval":60,"active":true,` + c.m + `}]}`
			if !json.Valid([]byte(data)) {
				t.Fatal("the test's JSON is not valid")
			}
			res, err := Kuma([]byte(data), nil, Options{Now: testNow})
			if err != nil {
				t.Fatal(err)
			}
			noSecretsInText(t, res)
			it := res.Items[0]
			if !strings.Contains(it.Why+" "+it.Todo, c.why) || (c.why == "" && it.Why != "") {
				t.Errorf("the report says %q, want %q", it.Why, c.why)
			}
			if c.typ == "" {
				if it.Status != StatusLeftOut || it.Todo == "" {
					t.Errorf("status %v, todo %q", it.Status, it.Todo)
				}
				return
			}
			_, cfg := apply(t, soaLine, res)
			var m *config.Monitor
			for _, x := range cfg.Monitors {
				if x.Name == "m1" {
					m = x
				}
			}
			if m == nil {
				t.Fatalf("not imported: %s", it.Why)
			}
			target := m.Target
			if m.UDP != nil {
				target = net.JoinHostPort(m.UDP.Host, strconv.Itoa(m.UDP.Port))
			}
			if m.Written != c.typ || (target != c.target && !strings.HasPrefix(target, c.target+":")) {
				t.Errorf("%s %s, want %s %s", m.Written, target, c.typ, c.target)
			}
			for k, v := range c.want {
				if m.Opts[k] != v {
					t.Errorf("%s = %q, want %q (%v)", k, m.Opts[k], v, m.Opts)
				}
			}
			for _, k := range []string{"tls", "ssl", "database", "mechanism", "auth-source", "expect", "expect-num"} {
				if c.want[k] == "" && m.Opts[k] != "" {
					t.Errorf("unexpected %s=%s", k, m.Opts[k])
				}
			}
			var kept []string
			for _, v := range res.Secrets {
				kept = append(kept, v)
			}
			if got := strings.Join(kept, "|"); got != c.pass {
				t.Errorf("secrets %q, want %q", got, c.pass)
			}
			if paused := strings.Contains(it.Why, "It was imported paused"); paused != c.paused {
				t.Errorf("kept paused %v, want %v", paused, c.paused)
			}
			// Imported again, it is found, not added a second time.
			again, err := Kuma([]byte(data), cfg, Options{Now: testNow})
			if err != nil || again.Monitors != 0 {
				t.Errorf("imported again: %d monitors, %v", again.Monitors, err)
			}
		})
	}
}
