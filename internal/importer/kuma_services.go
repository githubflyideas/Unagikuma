package importer

import (
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/probe"
)

// The Uptime Kuma monitors of one service each: brokers, databases, game
// servers and the like. What Uptime Kuma judged and the check here does
// not is said in the report; where that is the point of the monitor, it is
// kept paused.

type kumaServices struct {
	DBQuery        string     `json:"databaseQuery"`
	MQTTUser       string     `json:"mqttUsername"`
	MQTTPass       string     `json:"mqttPassword"`
	MQTTTopic      string     `json:"mqttTopic"`
	MQTTExpect     string     `json:"mqttSuccessMessage"`
	MQTTCheck      string     `json:"mqttCheckType"`
	RadiusSecret   string     `json:"radiusSecret"`
	Game           string     `json:"game"`
	KafkaTopic     string     `json:"kafkaProducerTopic"`
	KafkaMessage   string     `json:"kafkaProducerMessage"`
	KafkaCreates   flag       `json:"kafkaProducerAllowAutoTopicCreation"`
	KafkaBrokers   stringList `json:"kafkaProducerBrokers"`
	KafkaSSL       flag       `json:"kafkaProducerSsl"`
	KafkaSASL      kafkaSASL  `json:"kafkaProducerSaslOptions"`
	RabbitNodes    stringList `json:"rabbitmqNodes"`
	RabbitUser     string     `json:"rabbitmqUsername"`
	RabbitPass     string     `json:"rabbitmqPassword"`
	SMTPSecurity   string     `json:"smtpSecurity"`
	ManualStatus   *int64     `json:"manual_status"`
	SystemService  string     `json:"system_service_name"`
	WSIgnoreAccept flag       `json:"wsIgnoreSecWebsocketAcceptHeader"`
}

type kafkaSASL struct {
	Mechanism string `json:"mechanism"`
	User      string `json:"username"`
	Pass      string `json:"password"`
}

// stringList is an array of texts, also when the backup holds it as text.
type stringList []string

func (l *stringList) UnmarshalJSON(b []byte) error {
	var text string
	if json.Unmarshal(b, &text) == nil {
		b = []byte(text)
	}
	var out []string
	_ = json.Unmarshal(b, &out) // anything else is no list
	*l = out
	return nil
}

func (s *kafkaSASL) UnmarshalJSON(b []byte) error {
	var text string
	if json.Unmarshal(b, &text) == nil {
		b = []byte(text)
	}
	type plain kafkaSASL
	_ = json.Unmarshal(b, (*plain)(s))
	return nil
}

// kumaDBServices reads the columns of a database for them.
func kumaDBServices(r row) kumaServices {
	s := kumaServices{DBQuery: r.str("database_query"), MQTTUser: r.str("mqtt_username"), MQTTPass: r.str("mqtt_password"), MQTTTopic: r.str("mqtt_topic"),
		MQTTExpect: r.str("mqtt_success_message"), MQTTCheck: r.str("mqtt_check_type"), KafkaMessage: r.str("kafka_producer_message"), KafkaCreates: flag(r.bool("kafka_producer_allow_auto_topic_creation")),
		RadiusSecret: r.str("radius_secret"), Game: r.str("game"), KafkaTopic: r.str("kafka_producer_topic"), KafkaSSL: flag(r.bool("kafka_producer_ssl")),
		RabbitUser: r.str("rabbitmq_username"), RabbitPass: r.str("rabbitmq_password"), SMTPSecurity: r.str("smtp_security"),
		ManualStatus: r.optInt("manual_status"), SystemService: r.str("system_service_name"), WSIgnoreAccept: flag(r.bool("ws_ignore_sec_websocket_accept_header"))}
	_ = s.KafkaBrokers.UnmarshalJSON([]byte(r.str("kafka_producer_brokers")))
	_ = s.RabbitNodes.UnmarshalJSON([]byte(r.str("rabbitmq_nodes")))
	_ = s.KafkaSASL.UnmarshalJSON([]byte(r.str("kafka_producer_sasl_options")))
	return s
}

func hostPort(host string, port int) string {
	if port <= 0 {
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// password adds a credential, kept as a secret.
func (b *kumaSpec) password(key, v string) {
	if v != "" {
		b.add(key, b.k.secret(b.name, key, v))
	}
}

// service fills in the monitor of one service; ok is false when it is not
// imported, known when the type is one of these.
func (b *kumaSpec) service() (ok, known bool) {
	m := b.m
	if m.Hostname == "" && (m.Type == "steam" || m.Type == "gamedig" || m.Type == "radius" || m.Type == "mqtt" || m.Type == "smtp" || m.Type == "tailscale-ping") {
		return b.drop("It names no host.", "Add it by hand with the address to check."), true
	}
	switch m.Type {
	case "mqtt":
		return b.mqtt(), true
	case "steam":
		b.target("STEAM", hostPort(m.Hostname, m.Port))
	case "gamedig":
		if m.Game != "minecraft" {
			return b.drop("Unagikuma does not query this game ("+m.Game+").", "Check the server's port with a TCP or UDP monitor, or with a STEAM monitor if the game answers Steam queries."), true
		}
		b.target("MINECRAFT", hostPort(m.Hostname, m.Port))
	case "smtp":
		b.target("SMTP", hostPort(m.Hostname, m.Port))
		switch strings.ToLower(m.SMTPSecurity) {
		case "secure":
			b.add("tls", "yes")
		case "starttls":
			b.it.attention("It greets the mail server without STARTTLS.", "")
		}
	case "radius":
		if m.RadiusSecret == "" {
			return b.drop("It has no shared secret.", "Add a RADIUS monitor by hand with the shared secret."), true
		}
		b.target("RADIUS", hostPort(m.Hostname, m.Port))
		b.password("secret", m.RadiusSecret)
		b.degraded("It checks that the server answers with the shared secret; it does not log in as a user.", "")
	case "tailscale-ping":
		b.target("TAILSCALE", m.Hostname)
		b.it.attention("It runs tailscale ping on the machine that makes the check, as Uptime Kuma did.", "That machine needs tailscale and a connection to your tailnet.")
	case "mongodb":
		return b.mongodb(), true
	case "sqlserver":
		return b.sqlserver(), true
	case "kafka-producer":
		return b.kafka(), true
	case "rabbitmq":
		return b.rabbitmq(), true
	case "websocket-upgrade":
		return b.websocket(), true
	case "manual":
		status := "up"
		if m.ManualStatus != nil && *m.ManualStatus == 0 {
			status = "down"
		}
		b.target("MANUAL", "")
		b.add("status", status)
	case "system-service":
		if m.SystemService == "" {
			return b.drop("It names no service.", "Add a SERVICE monitor by hand."), true
		}
		b.target("SERVICE", m.SystemService)
		b.it.attention("It asks the service manager of the machine that makes the check.", "If Uptime Kuma ran on another machine, run a probe node there.")
	default:
		return false, false
	}
	return true, true
}

func (b *kumaSpec) mqtt() bool {
	m := b.m
	host, tls := m.Hostname, false
	if scheme, rest, found := strings.Cut(host, "://"); found {
		switch strings.ToLower(scheme) {
		case "mqtt", "tcp":
		case "mqtts", "ssl", "tls":
			tls = true
		default:
			return b.drop("It reaches the broker over "+scheme+"://, which the MQTT check does not speak.", "Add an MQTT monitor by hand for the broker's own port.")
		}
		host = strings.TrimSuffix(rest, "/")
	}
	b.target("MQTT", hostPort(host, m.Port))
	b.add("user", m.MQTTUser)
	b.password("password", m.MQTTPass)
	if tls {
		b.add("tls", "yes")
	}
	if m.MQTTTopic != "" {
		b.add("topic", m.MQTTTopic)
		if m.MQTTCheck == "json-query" {
			b.add("json-path", m.JSONPath)
			b.jsonCompare()
		} else {
			b.add("keyword", m.MQTTExpect)
		}
	}
	return true
}

func (b *kumaSpec) mongodb() bool {
	m := b.m
	u, err := url.Parse(m.DBConn)
	switch {
	case m.DBConn == "":
		return b.drop("Its connection string is empty.", "Add it by hand.")
	case err != nil && strings.Contains(m.DBConn, ","): // several members: a port before the comma is no port to the parser
		u, err = url.Parse(firstHost(m.DBConn))
	}
	if err != nil || u.Host == "" {
		return b.drop("Its connection string could not be read.", "Add it by hand.")
	}
	if u.Scheme == "mongodb+srv" {
		return b.drop("Its connection string finds the servers through DNS (mongodb+srv), which the MongoDB check does not do.", "Add a MONGODB monitor for each member by hand, with tls=yes.")
	}
	host := u.Host
	if first, _, several := strings.Cut(host, ","); several || strings.Contains(m.DBConn, ",") {
		host = first
		b.it.attention("Its connection string names several members; the first one is checked.", "Add a monitor for each of the others: every member has a state of its own.")
	}
	b.target("MONGODB", host)
	q := u.Query()
	if u.User != nil && u.User.Username() != "" {
		b.add("user", u.User.Username())
		p, _ := u.User.Password()
		b.password("password", p)
		source := q.Get("authSource")
		if source == "" {
			source = strings.Trim(u.Path, "/")
		}
		if source != "" && source != "admin" {
			b.add("auth-source", source)
		}
	}
	if q.Get("tls") == "true" || q.Get("ssl") == "true" {
		b.add("tls", "yes")
		if q.Get("tlsInsecure") == "true" || q.Get("tlsAllowInvalidCertificates") == "true" {
			b.add("insecure", "yes")
		}
	}
	if c := strings.Join(strings.Fields(m.DBQuery), ""); c != "" && !strings.HasPrefix(strings.ReplaceAll(c, `"`, ""), "{ping:") {
		opts := map[string]string{"proto": "mongodb", "command": m.DBQuery}
		if probe.Validate(probe.Spec{Type: "TCP", Target: "db:27017", Opts: opts}) != nil {
			b.degraded("It signs in; the command Uptime Kuma ran is not carried over: only commands that read are run.", "Set field= for a number of serverStatus, collection= and filter= to count documents, or a command= that reads.")
			return true
		}
		b.add("command", m.DBQuery)
		if db := strings.Trim(u.Path, "/"); db != "" {
			b.add("database", db)
		}
		if m.JSONPath != "" {
			b.add("json-path", m.JSONPath)
			b.jsonCompare()
		}
	}
	return true
}

// firstHost keeps the first member of a connection string.
func firstHost(conn string) string {
	i := strings.Index(conn, "://") + 3
	rest := conn[i:]
	if at := strings.LastIndex(rest[:cutAt(rest, "/?")], "@"); at >= 0 {
		i += at + 1
		rest = rest[at+1:]
	}
	end := cutAt(rest, "/?")
	hosts, _, _ := strings.Cut(rest[:end], ",")
	return conn[:i] + hosts + rest[end:]
}

func cutAt(s, chars string) int {
	if i := strings.IndexAny(s, chars); i >= 0 {
		return i
	}
	return len(s)
}

// connPairs reads "Key=value;Key='a;b'" (ADO.NET), keys in lower case.
func connPairs(s string) map[string]string {
	out := map[string]string{}
	for len(s) > 0 {
		k, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		rest = strings.TrimLeft(rest, " ")
		var v string
		if rest != "" && (rest[0] == '\'' || rest[0] == '"') {
			q := rest[0]
			i := 1
			for ; i < len(rest); i++ {
				if rest[i] == q {
					if i+1 < len(rest) && rest[i+1] == q {
						i++
					} else {
						break
					}
				}
				v += string(rest[i])
			}
			rest = rest[min(i+1, len(rest)):]
			_, s, _ = strings.Cut(rest, ";")
		} else {
			v, s, _ = strings.Cut(rest, ";")
			v = strings.TrimSpace(v)
		}
		out[strings.ToLower(strings.TrimSpace(k))] = v
	}
	return out
}

func firstOf(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}

func (b *kumaSpec) sqlserver() bool {
	m := b.m
	c := connPairs(m.DBConn)
	server := strings.TrimPrefix(firstOf(c, "server", "data source", "address", "addr", "network address"), "tcp:")
	if server == "" {
		return b.drop("Its connection string names no server.", "Add it by hand.")
	}
	host, port, _ := strings.Cut(server, ",")
	host, port = strings.TrimSpace(host), strings.TrimSpace(port)
	if h, instance, named := strings.Cut(host, `\`); named {
		host = h
		if port == "" {
			b.degraded("It names the instance "+instance+", whose port only the server knows; the check asks the default port 1433.", "Set the port the instance listens on.")
		}
	}
	if port != "" {
		host = net.JoinHostPort(strings.Trim(host, "[]"), port)
	}
	b.target("MSSQL", host)
	user := firstOf(c, "user id", "uid", "user")
	if user == "" {
		b.degraded("It has no SQL Server login (Windows authentication is not supported): the check ends at the server's greeting.", "Set user= and password= of a SQL Server login.")
		return true
	}
	b.add("user", user)
	b.password("password", firstOf(c, "password", "pwd"))
	b.add("database", firstOf(c, "database", "initial catalog"))
	yes := func(v string, dflt bool) bool {
		switch strings.ToLower(v) {
		case "":
			return dflt
		case "true", "yes", "1", "mandatory", "strict":
			return true
		}
		return false
	}
	if yes(c["encrypt"], true) && !yes(c["trustservercertificate"], false) {
		b.add("ssl", "yes")
	}
	if q := strings.Join(strings.Fields(strings.TrimSuffix(strings.TrimSpace(m.DBQuery), ";")), " "); q != "" && !strings.EqualFold(q, "select 1") {
		b.it.attention("It signs in and runs SELECT 1; the query Uptime Kuma ran is not carried over.", "Set query= to a SELECT that returns one number to have it judged.")
	}
	return true
}

func (b *kumaSpec) kafka() bool {
	m := b.m
	if len(m.KafkaBrokers) == 0 || m.KafkaBrokers[0] == "" {
		return b.drop("It names no broker.", "Add it by hand.")
	}
	b.target("KAFKA", m.KafkaBrokers[0])
	if len(m.KafkaBrokers) > 1 {
		// The check judges the cluster, as Uptime Kuma's client does.
		var others []string
		for _, a := range m.KafkaBrokers[1:] {
			if a = strings.TrimSpace(a); a != "" && !strings.Contains(a, ":") {
				a += ":9092"
			}
			if a != "" && len(others) < 16 {
				others = append(others, a)
			}
		}
		b.add("cluster", strings.Join(others, ","))
	}
	switch mech := strings.ToLower(m.KafkaSASL.Mechanism); mech {
	case "", "none":
	case "plain", "scram-sha-256", "scram-sha-512":
		b.add("user", m.KafkaSASL.User)
		b.password("password", m.KafkaSASL.Pass)
		if mech != "plain" {
			b.add("mechanism", mech)
		}
	default:
		return b.drop("It signs in with "+mech+", which the Kafka check does not speak.", "Give the check an account with PLAIN or SCRAM, and add it by hand.")
	}
	b.add("topic", m.KafkaTopic)
	if m.KafkaSSL {
		b.add("tls", "yes")
	}
	if m.KafkaTopic == "" {
		return true
	}
	b.add("roundtrip", "yes")
	b.add("message", m.KafkaMessage)
	b.it.attention("It writes the message to the topic, as Uptime Kuma did, and reads it back.", "The account needs to read the topic as well. Without that, remove roundtrip= and the check asks for the topic and its leaders only.")
	if m.KafkaCreates {
		b.it.attention("Uptime Kuma let the broker create the topic; this check does not, and fails while it does not exist.", "")
	}
	return true
}

// rabbitmq keeps Uptime Kuma's question: whether a node has an alarm, asked
// of the management API.
func (b *kumaSpec) rabbitmq() bool {
	m := b.m
	if len(m.RabbitNodes) == 0 {
		return b.drop("It names no node.", "Add it by hand.")
	}
	u, err := url.Parse(m.RabbitNodes[0])
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return b.drop("The address of its node could not be read.", "Add it by hand.")
	}
	u.User = nil
	b.target("HTTP", strings.TrimSuffix(u.String(), "/")+"/api/health/checks/alarms/")
	b.it.Type = "RabbitMQ"
	if m.RabbitUser != "" {
		b.add("basic", b.k.secret(b.name, "basic", m.RabbitUser+":"+m.RabbitPass))
	}
	if len(m.RabbitNodes) > 1 {
		b.it.attention("It names several nodes; the first one is checked.", "Add a monitor for each of the others.")
	}
	return true
}

func (b *kumaSpec) websocket() bool {
	m := b.m
	u, err := url.Parse(m.URL)
	if err != nil || u.Host == "" || (u.Scheme != "ws" && u.Scheme != "wss") {
		return b.drop("Its address could not be read.", "Add a WEBSOCKET monitor by hand.")
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), map[string]string{"ws": "80", "wss": "443"}[u.Scheme])
	}
	b.target("WEBSOCKET", host)
	if p := u.RequestURI(); p != "/" {
		b.add("path", p)
	}
	if u.Scheme == "wss" {
		b.add("tls", "yes")
	}
	if m.WSIgnoreAccept {
		b.it.attention("Uptime Kuma accepted a wrong Sec-WebSocket-Accept answer; this check does not.", "")
	}
	return true
}
