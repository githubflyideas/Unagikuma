package config

import "testing"

// A service whose TLS has a port of its own is asked there when the
// target names none: 8883 for MQTT and 5671 for AMQP (IANA: secure-mqtt,
// amqps), 443 for wss (RFC 6455), 465 for mail over implicit TLS
// (RFC 8314). Its plain port never answers a TLS handshake. A service
// without a second port keeps its one, and a port that is written stands.
func TestPortOfAServiceOverTLS(t *testing.T) {
	for _, c := range []struct{ rec, want string }{
		{"MQTT broker", "broker:1883"}, {"MQTT broker tls=yes", "broker:8883"}, {"MQTT broker tls=on", "broker:8883"}, {"MQTT broker tls=no", "broker:1883"},
		{"AMQP broker tls=yes", "broker:5671"}, {"WEBSOCKET chat.example.com", "chat.example.com:80"}, {"WEBSOCKET chat.example.com tls=yes", "chat.example.com:443"},
		{"SMTP mx.example.com", "mx.example.com:25"}, {"SMTP mx.example.com tls=yes", "mx.example.com:465"},
		{"MQTT broker:1883 tls=yes", "broker:1883"}, {"SMTP mx.example.com:2465 tls=yes", "mx.example.com:2465"}, {"MQTT [2001:db8::1] tls=yes", "[2001:db8::1]:8883"},
		{"REDIS db tls=yes", "db:6379"}, {"KAFKA k tls=yes", "k:9092"}, {"MONGODB m tls=yes", "m:27017"},
	} {
		_, cfg, diags := load(t, "x IN "+c.rec+"\n")
		m := cfg.FindMonitor("x")
		if m == nil || m.Target != c.want {
			t.Errorf("%s: %+v, want %s (%v)", c.rec, m, c.want, diags)
		}
	}
}
