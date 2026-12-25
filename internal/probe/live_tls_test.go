//go:build live

package probe

import (
	"testing"
	"time"
)

// The servers scripts/live/tls.sh starts, whose certificate for localhost
// comes from an authority that SSL_CERT_FILE names. Each is signed in to
// over TLS that is checked, and refused under a name it has no certificate
// for: there the password must not have been sent.
func TestLiveTLS(t *testing.T) {
	user := map[string]string{"user": "mon", "password": livePW}
	for _, c := range []struct {
		name, port string
		opts       map[string]string
		detail     string
	}{
		{"redis", "16380", with(nil, "proto", "redis", "password", livePW, "tls", "yes"), "PONG"},
		{"postgres", "15433", with(user, "proto", "postgres", "ssl", "yes", "database", "postgres"), "SELECT 1"},
		{"mysql", "13307", with(user, "proto", "mysql", "ssl", "yes"), "login and ping ok"},
		{"mqtt", "18883", with(user, "proto", "mqtt", "tls", "yes"), ""},
		{"amqp", "15671", with(user, "proto", "amqp", "tls", "yes"), ""},
		{"kafka", "19431", with(user, "proto", "kafka", "tls", "yes", "topic", "orders", "roundtrip", "yes"), "written and read"},
		{"mongodb", "27019", with(user, "proto", "mongodb", "tls", "yes"), ""},
	} {
		at := func(host string, kv ...string) Spec {
			return Spec{Name: c.name, Type: "TCP", Target: host + ":" + c.port, Opts: with(c.opts, kv...), Timeout: 5 * time.Second}
		}
		liveWant(t, c.name, at("localhost"), VoteOK, false, c.detail)
		liveWant(t, c.name+", wrong password", at("localhost", "password", "x"), VoteFail, false, "")
		liveWant(t, c.name+", other name", at("127.0.0.1"), VoteFail, false, "certificate")
	}
}
