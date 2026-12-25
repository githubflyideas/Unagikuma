//go:build live

package probe

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const livePW = "Unagi-Test-1"

// liveWant runs one check and compares the vote, whether it is degraded and
// a part of the detail.
func liveWant(t *testing.T, name string, s Spec, vote Vote, degraded bool, detail string) Result {
	t.Helper()
	if s.Timeout == 0 {
		s.Timeout = 5 * time.Second
	}
	start := time.Now()
	r := Run(context.Background(), s)
	t.Logf("%-34s %-5v %-13s %5d ms  %s", name, r.Vote, r.Reason, time.Since(start).Milliseconds(), r.Detail)
	if r.Vote != vote || r.Degraded != degraded || !strings.Contains(r.Detail, detail) {
		t.Errorf("%s: %v degraded=%v %q, want %v %v %q", name, r.Vote, r.Degraded, r.Detail, vote, degraded, detail)
	}
	if strings.Contains(r.Detail, livePW) {
		t.Errorf("%s: the password is in the result", name)
	}
	return r
}

func liveDocker(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("docker %v: %v %s", args, err, out)
	}
}

func with(base map[string]string, kv ...string) map[string]string {
	m := map[string]string{}
	for k, v := range base {
		m[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		if m[kv[i]] = kv[i+1]; kv[i+1] == "" {
			delete(m, kv[i])
		}
	}
	return m
}

// The three brokers of scripts/live/kafka-cluster.sh, one of which is
// stopped and started again.
func TestLiveKafkaCluster(t *testing.T) {
	const b1, b2, b3 = "127.0.0.1:19421", "127.0.0.1:19422", "127.0.0.1:19423"
	base := map[string]string{"proto": "kafka", "user": "mon", "password": livePW}
	at := func(target string, kv ...string) Spec {
		return Spec{Name: "k", Type: "TCP", Target: target, Opts: with(base, kv...)}
	}
	settle := func(what string, brokers string) {
		t.Helper()
		for range 60 {
			if r := Run(context.Background(), Spec{Name: "k", Type: "TCP", Target: b1, Opts: base, Timeout: 3 * time.Second}); strings.Contains(r.Detail, brokers) {
				time.Sleep(2 * time.Second)
				return
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("%s: the cluster never counted %s", what, brokers)
	}
	liveDocker(t, "start", "live-kc1", "live-kc2", "live-kc3")
	settle("start", "3 brokers")

	liveWant(t, "all: one broker", at(b1), VoteOK, false, "3 brokers")
	liveWant(t, "all: cluster=", at(b1, "cluster", b2+","+b3), VoteOK, false, "")
	liveWant(t, "all: message", at(b1, "topic", "strict", "roundtrip", "yes", "cluster", b2+","+b3), VoteOK, false, "")

	liveDocker(t, "stop", "-t", "2", "live-kc2")
	settle("one down", "2 brokers")
	liveWant(t, "one down: another broker", at(b1, "topic", "orders", "roundtrip", "yes", "cluster", b2+","+b3), VoteOK, true, "2 of the 3 brokers named")
	liveWant(t, "one down: this one, alone", at(b2), VoteFail, false, "")
	liveWant(t, "one down: this one, cluster=", at(b2, "cluster", b1+","+b3), VoteOK, true, "no answer from "+b2)
	liveWant(t, "one down: its only copy", at(b1, "topic", "two", "cluster", b2+","+b3), VoteFail, false, "")

	// Back, and it leads nothing until Kafka hands leaders back, minutes
	// later: healthy, and a message can only go to the others.
	liveDocker(t, "start", "live-kc2")
	settle("back", "3 brokers")
	time.Sleep(5 * time.Second)
	liveWant(t, "back: message through it", at(b2, "topic", "orders", "roundtrip", "yes"), VoteOK, true, "no message was sent")
	liveWant(t, "back: message with cluster=", at(b2, "topic", "orders", "roundtrip", "yes", "cluster", b1+","+b3), VoteOK, false, "")
	liveWant(t, "wrong password", at(b1, "password", "x", "cluster", b2+","+b3), VoteFail, false, "")
}

// The two databases and the listener in front of them that
// scripts/live/oracle-cluster.sh starts, over TCP and over TLS.
// SSL_CERT_FILE names the authority the script made.
func TestLiveOracleCluster(t *testing.T) {
	a, b := os.Getenv("LIVE_ORA_A"), os.Getenv("LIVE_ORA_B")
	if a == "" || b == "" {
		t.Skip("LIVE_ORA_A and LIVE_ORA_B are not set: see scripts/live/oracle-cluster.sh")
	}
	const scan, scanTLS, node, nodeTLS = "127.0.0.1:1525", "127.0.0.1:2485", "127.0.0.1:1522", "127.0.0.1:2484"
	base := map[string]string{"proto": "oracle", "service": "shop", "user": "mon", "password": livePW}
	at := func(target string, kv ...string) Spec {
		return Spec{Name: "o", Type: "TCP", Target: target, Opts: with(base, kv...)}
	}
	liveWant(t, "node", at(node), VoteOK, false, "login and SELECT 1 ok")
	liveWant(t, "node, TLS", at(nodeTLS, "tls", "yes"), VoteOK, false, "login and SELECT 1 ok")
	liveWant(t, "node, TLS, listener only", at(nodeTLS, "tls", "yes", "user", "", "password", ""), VoteOK, false, "listener accepted")
	liveWant(t, "node, TLS, wrong password", at(nodeTLS, "tls", "yes", "password", "x"), VoteFail, false, "ORA-01017")
	liveWant(t, "node, TLS, unknown name", at(nodeTLS, "tls", "yes", "servername", "other.example"), VoteFail, false, "certificate")

	// Each database has a service of its own, and "shop" is on both: the
	// listener picks the one with less to do.
	both := a + ":1521," + b + ":1521"
	liveWant(t, "listener, service of both", at(scan, "cluster", both), VoteOK, false, "login and SELECT 1 ok")
	for _, n := range []struct{ service, addr, other string }{{"shop1", a, b}, {"shop2", b, a}} {
		r := liveWant(t, "listener, "+n.service, at(scan, "service", n.service, "cluster", both), VoteOK, false, "login and SELECT 1 ok")
		if r.Evidence == nil || r.Evidence.Peer != n.addr+":1521" {
			t.Errorf("%s: signed in at %+v, want %s", n.service, r.Evidence, n.addr)
		}
		liveWant(t, "listener, "+n.service+" not listed", at(scan, "service", n.service, "cluster", n.other+":1521"), VoteFail, false, n.addr+":1521: add that address to cluster=")
	}
	liveWant(t, "listener, TLS on both ways", at(scanTLS, "service", "shop1", "tls", "yes", "servername", "localhost", "cluster", a+":2484"), VoteOK, false, "login and SELECT 1 ok")
	liveWant(t, "listener, unknown service", at(scan, "service", "NOTHERE", "cluster", both), VoteFail, false, "ORA-12514")
}

// The registries of the world, asked through the proxies that
// scripts/live/proxies.sh starts: squid with a password, tinyproxy, and
// microsocks with a password.
func TestLiveDomainProxy(t *testing.T) {
	const squid, tiny, socks = "127.0.0.1:3130", "127.0.0.1:3131", "127.0.0.1:3132"
	at := func(name, proxy string, kv ...string) Spec {
		return Spec{Name: "d", Type: "DOMAIN", Target: name, Timeout: 15 * time.Second, Opts: with(map[string]string{"proxy": proxy}, kv...)}
	}
	liveWant(t, "squid", at("github.com", "http://mon:geheim@"+squid), VoteOK, false, "expires")
	liveWant(t, "tinyproxy", at("wikipedia.org", "http://"+tiny), VoteOK, false, "expires")
	liveWant(t, "socks5", at("github.com", "socks5://mon:geheim@"+socks), VoteOK, false, "expires")
	liveWant(t, "squid, wrong password", at("github.com", "http://mon:falsch@"+squid), VoteAbstain, false, "user and password")
	liveWant(t, "socks5, wrong password", at("github.com", "socks5://mon:falsch@"+socks), VoteAbstain, false, "")
	liveWant(t, "no proxy there", at("github.com", "http://127.0.0.1:1"), VoteAbstain, false, "")
	liveWant(t, "not registered", at("no-such-name-7f3a9.com", "http://"+tiny), VoteFail, false, "not registered")
	// Where port 43 is closed, WHOIS goes through the same proxies to a
	// server in this test: the way is real, the registry is not.
	whois := serve(t, func(c net.Conn) {
		q, _ := bufio.NewReader(c).ReadString('\n')
		fmt.Fprintf(c, "Domain Name: %s\r\nRegistry Expiry Date: %s\r\n", strings.TrimSpace(q), time.Now().AddDate(1, 0, 0).UTC().Format(time.RFC3339))
	})
	for name, proxy := range map[string]string{"squid": "http://mon:geheim@" + squid, "tinyproxy": "http://" + tiny, "socks5": "socks5://mon:geheim@" + socks} {
		liveWant(t, "WHOIS here through "+name, at("example.cn", proxy, "whois", whois), VoteOK, false, "expires")
	}
	if w := os.Getenv("LIVE_WHOIS"); w != "" { // where port 43 is open: LIVE_WHOIS=whois.verisign-grs.com
		liveWant(t, "WHOIS through squid", at("github.com", "http://mon:geheim@"+squid, "rdap", "http://127.0.0.1:1/", "whois", w), VoteOK, false, "expires")
	}
}
