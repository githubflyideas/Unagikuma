//go:build live

package probe

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The replicated servers of scripts/live/replicas.sh. The test stops
// members, lets others take over, and compares what the checks say with
// what is left of the service. It leaves them broken: start the script
// again before the next run.

const liveRepl = "/tmp/live/repl/"

func liveSh(t *testing.T, cmd string) {
	t.Helper()
	if out, err := exec.Command("sh", "-c", cmd).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", cmd, err, out)
	}
}

// liveUntil waits for a state the servers take some seconds to reach.
func liveUntil(t *testing.T, what, cmd string) {
	t.Helper()
	for range 40 {
		if exec.Command("sh", "-c", cmd).Run() == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("it never happened: %s", what)
}

func liveAt(proto, port string, kv ...string) Spec {
	return Spec{Name: "x", Type: "TCP", Target: "127.0.0.1:" + port, Opts: with(map[string]string{"proto": proto, "password": livePW}, kv...), Timeout: 4 * time.Second}
}

func TestLiveReplicasRedis(t *testing.T) {
	cli := func(port, cmd string) string {
		return "redis-cli -p " + port + " -a " + livePW + " --no-auth-warning " + cmd
	}
	sentinel := func(port string) Spec { return liveAt("redis", port, "password", "", "role", "sentinel") }
	liveWant(t, "master", liveAt("redis", "17001", "role", "master"), VoteOK, false, "role master")
	liveWant(t, "replica", liveAt("redis", "17002", "role", "replica"), VoteOK, false, "role replica")
	liveWant(t, "sentinel", sentinel("17011"), VoteOK, false, "master shop is 127.0.0.1:17001")

	// Two Sentinels hang and the master dies: nobody may take over.
	liveSh(t, "kill -STOP $(cat "+liveRepl+"s17012.pid "+liveRepl+"s17013.pid)")
	liveSh(t, "kill -9 $(cat "+liveRepl+"r17001.pid)")
	liveUntil(t, "the Sentinel misses the master", "redis-cli -p 17011 info sentinel | grep -q sdown")
	liveWant(t, "replica, master gone", liveAt("redis", "17002", "role", "replica"), VoteFail, false, "is not connected to its master 127.0.0.1:17001")
	liveWant(t, "replica, master gone, no role=", liveAt("redis", "17002"), VoteOK, false, "PONG")
	liveWant(t, "sentinel, alone", sentinel("17011"), VoteOK, true, "does not answer this Sentinel")
	liveSh(t, "kill -9 $(cat "+liveRepl+"s17012.pid "+liveRepl+"s17013.pid) && for p in 17012 17013; do redis-server "+liveRepl+"s$p.conf --sentinel; done")
	liveUntil(t, "a replica takes over", cli("17002", "role")+" | grep -q master || "+cli("17003", "role")+" | grep -q master")
	time.Sleep(3 * time.Second)
	r := liveWant(t, "sentinel, after", sentinel("17011"), VoteOK, false, "master shop is 127.0.0.1:1700")
	if strings.Contains(r.Detail, "17001") {
		t.Errorf("the Sentinel still names the old master: %s", r.Detail)
	}

	// The Redis Cluster.
	liveWant(t, "cluster, a master", liveAt("redis", "17103"), VoteOK, false, "PONG")
	liveWant(t, "cluster, a replica", liveAt("redis", "17106"), VoteOK, false, "PONG")
	liveSh(t, "kill -9 $(cat "+liveRepl+"r17101.pid)")
	liveUntil(t, "its replica takes over", cli("17103", "cluster info")+" | grep -q cluster_state:fail")
	liveUntil(t, "the cluster is whole again", cli("17103", "cluster info")+" | grep -q cluster_state:ok")
	liveWant(t, "cluster, one master replaced", liveAt("redis", "17103"), VoteOK, false, "PONG")
	liveSh(t, "kill -9 $(cat "+liveRepl+"r17102.pid "+liveRepl+"r17104.pid "+liveRepl+"r17105.pid "+liveRepl+"r17106.pid)")
	liveUntil(t, "the cluster is down", cli("17103", "cluster info")+" | grep -q cluster_state:fail")
	liveWant(t, "cluster, majority lost", liveAt("redis", "17103"), VoteFail, false, "the Redis Cluster serves nothing")
}

func TestLiveReplicasMongo(t *testing.T) {
	at := func(port string, kv ...string) Spec {
		return liveAt("mongodb", port, append([]string{"user", "mon"}, kv...)...)
	}
	hello := func(node, js string) string {
		return "docker exec live-mr" + node + " mongosh --quiet --eval 'if(!(" + js + ")) quit(1)'"
	}
	liveWant(t, "primary", at("28101", "role", "primary"), VoteOK, false, "login ok, primary")
	liveWant(t, "secondary", at("28102", "role", "secondary"), VoteOK, false, "login ok, secondary")
	liveSh(t, "docker kill live-mr1")
	liveUntil(t, "another primary", hello("2", "db.hello().primary && db.hello().primary!=\"live-mr1:27017\""))
	liveWant(t, "one is gone, primary replaced", at("28102"), VoteOK, false, "login ok")
	liveSh(t, "docker kill live-mr3")
	liveUntil(t, "no primary", hello("2", "!db.hello().primary"))
	liveWant(t, "majority lost", at("28102"), VoteOK, true, "the replica set shop has no primary")
	liveWant(t, "majority lost, as a secondary", at("28102", "role", "secondary"), VoteOK, true, "nothing can be written")
	liveWant(t, "majority lost, as the primary", at("28102", "role", "primary"), VoteFail, false, "expected primary")
}

func TestLiveReplicasRabbit(t *testing.T) {
	at := func(kv ...string) Spec { return liveAt("amqp", "15681", append([]string{"user", "mon"}, kv...)...) }
	liveWant(t, "node", at("queue", "orders"), VoteOK, false, "AMQP queue orders")
	liveWant(t, "round trip", at("roundtrip", "yes"), VoteOK, false, "sent and received")
	liveSh(t, "docker kill live-rq2")
	time.Sleep(3 * time.Second)
	liveWant(t, "one is gone", at("roundtrip", "yes"), VoteOK, false, "sent and received")
	liveSh(t, "docker kill live-rq3")
	time.Sleep(3 * time.Second)
	liveWant(t, "majority lost", at("roundtrip", "yes"), VoteFail, false, "a RabbitMQ cluster that has lost its majority answers like this")
}

func TestLiveReplicasSQL(t *testing.T) {
	pg := func(port string, kv ...string) Spec {
		return liveAt("postgres", port, append([]string{"user", "mon", "database", "postgres"}, kv...)...)
	}
	my := func(port string, kv ...string) Spec {
		return liveAt("mysql", port, append([]string{"user", "mon"}, kv...)...)
	}
	liveWant(t, "pg primary", pg("15501", "role", "primary"), VoteOK, false, "(primary)")
	liveWant(t, "pg replica", pg("15502", "role", "replica"), VoteOK, false, "(replica)")
	liveWant(t, "pg replica, and a number", pg("15502", "role", "replica", "query", "SELECT 7"), VoteOK, false, "= 7")
	liveWant(t, "pg wrong way round", pg("15502", "role", "primary"), VoteFail, false, "PostgreSQL role is replica, expected primary")
	liveWant(t, "mysql primary", my("13501", "role", "primary"), VoteOK, false, "(primary)")
	liveWant(t, "mysql replica", my("13502", "role", "replica"), VoteOK, false, "replica of 127.0.0.1:13501, 0 s behind")
	liveWant(t, "mysql replica is no primary", my("13502", "role", "primary"), VoteFail, false, "read-only")
	liveWant(t, "mysql primary is no replica", my("13501", "role", "replica"), VoteFail, false, "is not a replica")

	liveSh(t, "kill -9 $(head -1 "+liveRepl+"pg1/postmaster.pid) $(cat "+liveRepl+"my1.pid)")
	time.Sleep(3 * time.Second)
	liveWant(t, "pg primary gone", pg("15502", "role", "replica"), VoteFail, false, "receives nothing from its primary")
	liveWant(t, "mysql primary gone", my("13502", "role", "replica"), VoteFail, false, "receives nothing from 127.0.0.1:13501")
	liveSh(t, "runuser -u postgres -- $(ls -d /usr/lib/postgresql/*/bin | head -1)/pg_ctl -D "+liveRepl+"pg2 promote -w >/dev/null && mariadb -S "+liveRepl+"my2.sock -e 'STOP SLAVE; SET GLOBAL read_only=0'")
	liveWant(t, "pg took over", pg("15502", "role", "primary"), VoteOK, false, "(primary)")
	liveWant(t, "mysql took over", my("13502", "role", "primary"), VoteOK, false, "(primary)")
	liveWant(t, "pg took over, was a replica", pg("15502", "role", "replica"), VoteFail, false, "role is primary, expected replica")
}
