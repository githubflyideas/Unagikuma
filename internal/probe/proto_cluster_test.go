package probe

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// What only a cluster shows: a broker that leads nothing after a restart,
// one that is gone while the others serve, a listener that sends its
// clients on, and a server that begins TLS anew when it takes over a
// connection. Each was seen on real servers first (scripts/live).

// closedPort is an address of this machine that nobody listens on.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func clusterRun(t *testing.T, target string, o map[string]string) Result {
	t.Helper()
	return run(t, Spec{Type: "TCP", Target: target, Opts: o, Timeout: 2 * time.Second})
}

func brokerThat(t *testing.T, leads bool, k *kafkaLog) func(net.Conn) {
	k.leads = map[int32]bool{}
	if leads {
		k.leads[0], k.leads[1] = true, true
	}
	answer := k.reply(t)
	f := &fakeKafka{metadata: kafkaMeta7(3, 0, "orders", [][3]int{{0, 3, 3}, {1, 3, 3}}), mechs: []string{"PLAIN"}, apis: map[int16]int16{0: 11, 1: 17, 3: 12, 17: 1, 36: 2, 18: 4}}
	f.replyTo = func(api int16, corr, body []byte) []byte {
		if api > 1 {
			return nil
		}
		return answer(api, corr, body)
	}
	return f.serve
}

// After a restart a broker leads nothing for some minutes. That is no
// failure of the cluster, and it is said that no message was sent.
func TestKafkaBrokerThatLeadsNothingIsNotDown(t *testing.T) {
	at := serve(t, brokerThat(t, false, &kafkaLog{}))
	r := clusterRun(t, at, deepOpts("kafka", "topic", "orders", "roundtrip", "yes"))
	if r.Vote != VoteOK || !r.Degraded || !strings.Contains(r.Detail, "no message was sent") || !strings.Contains(r.Detail, "cluster=") {
		t.Fatalf("%v degraded=%v %s", r.Vote, r.Degraded, r.Detail)
	}
	// Whoever judges the time it takes gets no number, not a good one.
	r = clusterRun(t, at, deepOpts("kafka", "topic", "orders", "roundtrip", "yes", "field", "roundtrip", "crit", "> 5000"))
	if r.Vote == VoteFail || r.Reason != ReasonNoData {
		t.Fatalf("%v %s %s", r.Vote, r.Reason, r.Detail)
	}
}

// With cluster= the monitor is about the cluster: another broker takes the
// message, or answers for one that is gone.
func TestKafkaCluster(t *testing.T) {
	idle, log := serve(t, brokerThat(t, false, &kafkaLog{})), &kafkaLog{}
	leader, gone := serve(t, brokerThat(t, true, log)), closedPort(t)
	round := func(cluster ...string) map[string]string {
		return deepOpts("kafka", "topic", "orders", "roundtrip", "yes", "cluster", strings.Join(cluster, ","))
	}
	r := clusterRun(t, idle, round(leader))
	if r.Vote != VoteOK || r.Degraded || !strings.Contains(r.Detail, "written and read") || r.Evidence.Peer != leader {
		t.Fatalf("%v degraded=%v %s (%s)", r.Vote, r.Degraded, r.Detail, r.Evidence.Peer)
	}
	if len(log.wrote) != 1 {
		t.Fatalf("%d messages were written, want 1", len(log.wrote))
	}
	r = clusterRun(t, gone, round(idle, leader))
	if r.Vote != VoteOK || !r.Degraded || !strings.Contains(r.Detail, "written and read") || !strings.Contains(r.Detail, gone) {
		t.Fatalf("a broker is gone, the cluster serves: %v degraded=%v %s", r.Vote, r.Degraded, r.Detail)
	}
	r = clusterRun(t, gone, round(closedPort(t)))
	if r.Vote != VoteFail || r.Reason != ReasonConnRefused || !strings.Contains(r.Detail, "none of the 2") {
		t.Fatalf("%v %s %s", r.Vote, r.Reason, r.Detail)
	}
	// The one that answers knows how many brokers the cluster has: one that
	// is missing is told whichever it is.
	r = clusterRun(t, leader, round(idle, gone, closedPort(t)))
	if r.Vote != VoteOK || !r.Degraded || !strings.Contains(r.Detail, "the cluster has 3 of the 4 brokers named") {
		t.Fatalf("a broker is missing: %v degraded=%v %s", r.Vote, r.Degraded, r.Detail)
	}
	// A refused password is an answer: it is not tried on every broker.
	var asked atomic.Int32
	count := func(h func(net.Conn)) string {
		return serve(t, func(c net.Conn) { asked.Add(1); h(c) })
	}
	bad := round(count(brokerThat(t, true, &kafkaLog{})))
	bad["password"] = "x"
	if r = clusterRun(t, count(brokerThat(t, true, &kafkaLog{})), bad); r.Reason != ReasonAuthError || asked.Load() != 1 {
		t.Fatalf("%s %s, %d brokers asked", r.Reason, r.Detail, asked.Load())
	}
}

// A broker that takes the connection and says nothing costs the check its
// share of the time, not all of it, and all together end in the timeout.
func TestKafkaClusterWithSilentBrokers(t *testing.T) {
	silent := func() string {
		return serve(t, func(c net.Conn) { _, _ = c.Read(make([]byte, 1)); time.Sleep(5 * time.Second) })
	}
	start := time.Now()
	r := clusterRun(t, silent(), deepOpts("kafka", "topic", "orders", "cluster", serve(t, brokerThat(t, true, &kafkaLog{}))))
	if r.Vote != VoteOK || time.Since(start) > 1700*time.Millisecond {
		t.Fatalf("%v after %v: %s", r.Vote, time.Since(start), r.Detail)
	}
	start = time.Now()
	r = clusterRun(t, silent(), deepOpts("kafka", "topic", "orders", "cluster", silent()+","+silent()+","+silent()))
	if r.Vote != VoteFail || r.Reason != ReasonTimeout || time.Since(start) > 2500*time.Millisecond {
		t.Fatalf("%v %s after %v: %s", r.Vote, r.Reason, time.Since(start), r.Detail)
	}
}

// ---- Oracle ----

func redirectTo(addr, connect string) func(net.Conn) {
	host, port, _ := net.SplitHostPort(addr)
	body := fmt.Sprintf("(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=%s)(PORT=%s)))", host, port)
	if connect != "" {
		body += "\x00" + connect
	}
	return func(c net.Conn) {
		f := &fakeOracle{}
		if typ, _ := f.read(c, false); typ != tnsConnect {
			return
		}
		tnsWrite(c, false, tnsRedirect, append([]byte{byte(len(body) >> 8), byte(len(body))}, body...))
	}
}

// The SCAN listener of a cluster sends each client to a node. The login
// goes there when the monitor names the node, and nowhere else.
func TestOracleFollowsTheListenerWithinTheCluster(t *testing.T) {
	db := &fakeOracle{kind: 0x4815, rounds: "4096", knows: true}
	node := serve(t, db.serve)
	const connect = "(DESCRIPTION=(CONNECT_DATA=(SERVICE_NAME=SHOP)(INSTANCE_NAME=shop1)))"
	scan := serve(t, redirectTo(node, connect))
	login := func(cluster string) map[string]string {
		o := deepOpts("oracle", "service", "SHOP")
		if cluster != "" {
			o["cluster"] = cluster
		}
		return o
	}
	r := clusterRun(t, scan, login(closedPort(t)+","+node))
	if r.Vote != VoteOK || !strings.Contains(r.Detail, "login and SELECT 1 ok") || r.Evidence.Peer != node {
		t.Fatalf("%v %s (%s)", r.Vote, r.Detail, r.Evidence.Peer)
	}
	if db.mu.Lock(); !bytes.Contains(db.seen.Bytes(), []byte("INSTANCE_NAME=shop1")) {
		t.Error("the node is not asked for the instance the listener chose")
	}
	db.mu.Unlock()

	// A node that is not named gets neither the login nor a connection.
	var reached atomic.Int32
	l, err := net.Listen("tcp", "127.0.0.2:0") // another host
	if err != nil {
		t.Skip("no second address: ", err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			reached.Add(1)
			c.Close()
		}
	}()
	other := l.Addr().String()
	for _, o := range []map[string]string{login(""), login(node)} {
		r = clusterRun(t, serve(t, redirectTo(other, "")), o)
		if r.Vote != VoteFail || !strings.Contains(r.Detail, other) || !strings.Contains(r.Detail, "cluster=") {
			t.Fatalf("%v %s", r.Vote, r.Detail)
		}
	}
	if reached.Load() != 0 {
		t.Fatal("the check connected to an address nobody named")
	}
	// Two listeners that send it back and forth end.
	var toA, toB atomic.Value
	loop := func(to *atomic.Value) func(net.Conn) {
		return func(c net.Conn) { redirectTo(to.Load().(string), "")(c) }
	}
	a, b := serve(t, loop(&toB)), serve(t, loop(&toA))
	toA.Store(a)
	toB.Store(b)
	start := time.Now()
	r = clusterRun(t, a, login(a+","+b))
	if r.Vote != VoteFail || !strings.Contains(r.Detail, "keeps sending") || time.Since(start) > time.Second {
		t.Fatalf("%v after %v: %s", r.Vote, time.Since(start), r.Detail)
	}
}

// Over TLS the process that takes a connection over from the listener
// begins the encryption anew on the same connection.
func TestOracleBeginsTLSAnew(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cert := tlsCert(t, key, x509.ECDSAWithSHA256)
	db := &fakeOracle{kind: 0x4815, rounds: "4096", knows: true}
	server := func(again func(raw net.Conn) net.Conn) string {
		return serve(t, func(raw net.Conn) {
			first := tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{cert}})
			if typ, _ := db.read(first, false); typ != tnsConnect {
				return
			}
			_, _ = first.Write([]byte{0, 8, 0, 0, tnsResend, 8, 0, 0}) // "once more, in new TLS"
			if c := again(raw); c != nil {
				db.serve(c)
			}
		})
	}
	good := server(func(raw net.Conn) net.Conn {
		return tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{cert}})
	})
	o := deepOpts("oracle", "tls", "yes", "insecure", "yes")
	if r := clusterRun(t, good, o); r.Vote != VoteOK || !strings.Contains(r.Detail, "login and SELECT 1 ok") {
		t.Fatalf("%v %s %s", r.Vote, r.Reason, r.Detail)
	}
	// The second certificate is held to the same as the first, and a server
	// that asks for it in the clear gets nothing.
	delete(o, "insecure")
	if r := clusterRun(t, good, o); r.Vote != VoteFail || r.Reason != ReasonTLS {
		t.Fatalf("%v %s %s", r.Vote, r.Reason, r.Detail)
	}
	o["insecure"] = "yes"
	clear := server(func(raw net.Conn) net.Conn { return raw })
	if r := clusterRun(t, clear, o); r.Vote != VoteFail || r.Reason != ReasonTLS {
		t.Fatalf("%v %s %s", r.Vote, r.Reason, r.Detail)
	}
	silent := server(func(raw net.Conn) net.Conn { time.Sleep(4 * time.Second); return nil })
	start := time.Now()
	if r := clusterRun(t, silent, o); r.Vote != VoteFail || time.Since(start) > 2500*time.Millisecond {
		t.Fatalf("%v after %v %s", r.Vote, time.Since(start), r.Detail)
	}
	// Without tls=yes the wish means nothing.
	plain := serve(t, func(c net.Conn) {
		f := &fakeOracle{}
		if typ, _ := f.read(c, false); typ == tnsConnect {
			_, _ = c.Write([]byte{0, 8, 0, 0, tnsResend, 8, 0, 0})
			db.serve(c)
		}
	})
	if r := clusterRun(t, plain, deepOpts("oracle")); r.Vote != VoteOK {
		t.Fatalf("%v %s", r.Vote, r.Detail)
	}
}

func TestClusterSetting(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat("10.0.0.1:9092,", 17), ",")
	for _, c := range []struct{ proto, v, want string }{
		{"kafka", "10.0.0.1", "host:port"}, {"kafka", "10.0.0.1:0", "host:port"}, {"kafka", "10.0.0.1:99999", "host:port"}, {"kafka", ":9092", "host:port"},
		{"kafka", "http://a:9092", "host:port"}, {"kafka", "a:1,,b:2", "host:port"}, {"kafka", many, "at most 16"}, {"redis", "a:1", "cluster applies to"}, {"oracle", "a b:1", "host:port"},
	} {
		err := Validate(Spec{Name: "x", Type: "TCP", Target: "127.0.0.1:1", Opts: map[string]string{"proto": c.proto, "cluster": c.v}})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s cluster=%s: %v", c.proto, c.v, err)
		}
	}
	for _, v := range []string{"b1:9092", "b1.lan:9092, b2.lan:9092", "[2001:db8::1]:9092"} {
		if err := Validate(Spec{Name: "x", Type: "TCP", Target: "127.0.0.1:1", Opts: map[string]string{"proto": "kafka", "cluster": v}}); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
}

// Every address of cluster= is dialled with the guards of the target.
func TestClusterAddressesAreGuarded(t *testing.T) {
	here := serve(t, brokerThat(t, true, &kafkaLog{}))
	o := deepOpts("kafka", "topic", "orders", "cluster", here+",169.254.169.254:80")
	o[NoLocal] = "yes"
	if r := clusterRun(t, "127.0.0.1:1", o); r.Vote == VoteOK || strings.Contains(r.Detail, "brokers;") {
		t.Fatalf("%v %s", r.Vote, r.Detail)
	}
}
