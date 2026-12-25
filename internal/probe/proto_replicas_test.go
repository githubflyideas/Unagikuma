package probe

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// What a member of a replicated service says when the service around it is
// broken. Each case is what the real server answered in that state
// (scripts/live/replicas.sh, TestLiveReplicas).

func bulk(s string) string { return fmt.Sprintf("$%d\r\n%s\r\n", len(s), s) }

// redisSays answers each command with the text given for it, or with an
// unknown command.
func redisSays(says map[string]string) func(net.Conn) {
	return func(c net.Conn) {
		br := bufio.NewReader(c)
		for {
			head, err := br.ReadString('\n')
			if err != nil {
				return
			}
			n := 0
			_, _ = fmt.Sscanf(head, "*%d", &n)
			var args []string
			for range n {
				_, _ = br.ReadString('\n')
				a, _ := br.ReadString('\n')
				args = append(args, strings.TrimRight(a, "\r\n"))
			}
			if len(args) == 0 {
				return
			}
			a, ok := says[strings.Join(args, " ")]
			if !ok {
				a, ok = says[args[0]]
			}
			if !ok {
				a = "-ERR unknown command\r\n"
				if args[0] == "PING" {
					a = "+PONG\r\n"
				}
			}
			if _, err := c.Write([]byte(a)); err != nil {
				return
			}
		}
	}
}

func TestRedisReplicas(t *testing.T) {
	role := func(state string) map[string]string {
		return map[string]string{"ROLE": "*5\r\n" + bulk("slave") + bulk("10.0.0.1") + ":6379\r\n" + bulk(state) + ":42\r\n", "EXISTS": ":0\r\n"}
	}
	sentinel := func(status, quorum string) map[string]string {
		return map[string]string{"ROLE": "*2\r\n" + bulk("sentinel") + "*1\r\n" + bulk("shop"),
			"INFO sentinel":          bulk("# Sentinel\r\nsentinel_masters:1\r\nsentinel_tilt:0\r\nmaster0:name=shop,status=" + status + ",address=10.0.0.1:6379,slaves=2,sentinels=3\r\n"),
			"SENTINEL CKQUORUM shop": quorum}
	}
	const usable = "+OK 3 usable Sentinels. Quorum and failover authorization can be reached\r\n"
	master := "*3\r\n" + bulk("master") + ":9\r\n*1\r\n*3\r\n" + bulk("10.0.0.2") + bulk("6379") + bulk("9")
	for _, c := range []struct {
		name     string
		says     map[string]string
		role     string
		vote     Vote
		degraded bool
		detail   string
	}{
		{"alone", map[string]string{"EXISTS": ":0\r\n"}, "", VoteOK, false, "PONG"},
		{"cluster, the key is elsewhere", map[string]string{"EXISTS": "-MOVED 866 10.0.0.2:6379\r\n"}, "", VoteOK, false, "PONG"},
		{"cluster down", map[string]string{"EXISTS": "-CLUSTERDOWN The cluster is down\r\n"}, "", VoteFail, false, "the Redis Cluster serves nothing: The cluster is down"},
		{"cluster down, a master", map[string]string{"ROLE": master, "EXISTS": "-CLUSTERDOWN The cluster is down\r\n"}, "master", VoteFail, false, "serves nothing"},
		{"master with replicas", map[string]string{"ROLE": master, "EXISTS": ":0\r\n"}, "master", VoteOK, false, "role master"},
		{"replica that must not serve old data", map[string]string{"EXISTS": "-MASTERDOWN Link with MASTER is down and replica-serve-stale-data is set to 'no'.\r\n"}, "", VoteFail, false, "Link with MASTER is down"},
		{"may not ask", map[string]string{"EXISTS": "-NOPERM this user has no permissions to run the 'exists' command\r\n"}, "", VoteOK, false, "PONG"},
		{"replica", role("connected"), "replica", VoteOK, false, "role replica"},
		{"replica copies", role("sync"), "replica", VoteOK, true, "is copying the data of its master 10.0.0.1:6379"},
		{"replica lost its master", role("connect"), "replica", VoteFail, false, "the Redis replica is not connected to its master 10.0.0.1:6379"},
		{"replica tries", role("connecting"), "replica", VoteFail, false, "not connected"},
		{"sentinel", sentinel("ok", usable), "sentinel", VoteOK, false, "role sentinel, master shop is 10.0.0.1:6379"},
		{"sentinel alone sees it down", sentinel("sdown", usable), "sentinel", VoteOK, true, "the master shop (10.0.0.1:6379) does not answer this Sentinel"},
		{"sentinels agree", sentinel("sdown,odown", usable), "sentinel", VoteFail, false, "the master shop (10.0.0.1:6379) is down"},
		{"sentinels too few", sentinel("ok", "-NOQUORUM 1 usable Sentinels. Not enough available Sentinels to reach the specified quorum for this master\r\n"), "sentinel", VoteOK, true, "1 usable Sentinels"},
		{"sentinel without rights", map[string]string{"ROLE": "*2\r\n" + bulk("sentinel") + "*0\r\n", "INFO": "-NOPERM no\r\n"}, "sentinel", VoteOK, false, "role sentinel"},
		{"array without end", map[string]string{"ROLE": "*1000000000\r\n" + bulk("slave")}, "replica", VoteFail, false, "ROLE"},
		{"arrays in arrays", map[string]string{"ROLE": strings.Repeat("*1\r\n", 5000)}, "replica", VoteFail, false, "ROLE"},
		{"a huge string", map[string]string{"ROLE": "*5\r\n$2000000000\r\nx"}, "replica", VoteFail, false, "ROLE"},
	} {
		o := map[string]string{"proto": "redis"}
		if c.role != "" {
			o["role"] = c.role
		}
		r := run(t, Spec{Type: "TCP", Target: serve(t, redisSays(c.says)), Opts: o})
		if r.Vote != c.vote || r.Degraded != c.degraded || !strings.Contains(r.Detail, c.detail) {
			t.Errorf("%s: %v degraded=%v %q, want %v %v %q", c.name, r.Vote, r.Degraded, r.Detail, c.vote, c.degraded, c.detail)
		}
	}
	// A server that answers PING and is silent about the rest has answered.
	start := time.Now()
	r := run(t, Spec{Type: "TCP", Target: serve(t, redisSays(map[string]string{"EXISTS": ""})), Opts: map[string]string{"proto": "redis"}})
	if r.Vote != VoteOK || time.Since(start) > time.Second {
		t.Errorf("silent about EXISTS: %v after %v: %s", r.Vote, time.Since(start), r.Detail)
	}
}

func TestMongoReplicaSet(t *testing.T) {
	member := func(f func(*bsonDoc) *bsonDoc) func(net.Conn) {
		return (&fakeMongo{hello: f((&bsonDoc{}).i32("maxWireVersion", 25))}).serve
	}
	secondary := func(d *bsonDoc) *bsonDoc {
		return d.flag("ismaster", false).flag("secondary", true).str("setName", "shop")
	}
	for _, c := range []struct {
		name     string
		hello    func(*bsonDoc) *bsonDoc
		role     string
		vote     Vote
		degraded bool
		detail   string
	}{
		{"secondary", func(d *bsonDoc) *bsonDoc { return secondary(d).str("primary", "m1:27017") }, "", VoteOK, false, "hello ok"},
		{"no primary", secondary, "", VoteOK, true, "the replica set shop has no primary"},
		{"no primary, as a secondary", secondary, "secondary", VoteOK, true, "the replica set shop has no primary"},
		{"recovering", func(d *bsonDoc) *bsonDoc {
			return d.flag("ismaster", false).flag("secondary", false).str("setName", "shop").str("primary", "m1:27017")
		}, "", VoteFail, false, "serves nothing"},
		{"not set up", func(d *bsonDoc) *bsonDoc {
			return d.flag("ismaster", false).flag("secondary", false).flag("isreplicaset", true)
		}, "", VoteFail, false, "serves nothing"},
		{"arbiter", func(d *bsonDoc) *bsonDoc {
			return d.flag("ismaster", false).flag("arbiterOnly", true).str("setName", "shop").str("primary", "m1:27017")
		}, "arbiter", VoteOK, false, "hello ok"},
		{"alone", func(d *bsonDoc) *bsonDoc { return d.flag("ismaster", true) }, "standalone", VoteOK, false, "hello ok"},
	} {
		o := map[string]string{"proto": "mongodb"}
		if c.role != "" {
			o["role"] = c.role
		}
		r := run(t, Spec{Type: "TCP", Target: serve(t, member(c.hello)), Opts: o})
		if r.Vote != c.vote || r.Degraded != c.degraded || !strings.Contains(r.Detail, c.detail) {
			t.Errorf("%s: %v degraded=%v %q, want %v %v %q", c.name, r.Vote, r.Degraded, r.Detail, c.vote, c.degraded, c.detail)
		}
	}
}

// pgServer lets anybody in and answers each statement from says: a value,
// "!code" for an error.
func pgServer(says func(sql string) string) func(net.Conn) {
	return func(c net.Conn) {
		br := bufio.NewReader(c)
		var h [4]byte
		if _, err := br.Read(h[:]); err != nil {
			return
		}
		_, _ = br.Discard(int(binary.BigEndian.Uint32(h[:])) - 4)
		pgSend(c, 'R', pgAuth(0, nil))
		pgSend(c, 'S', []byte("server_version\x0016.4\x00"))
		pgSend(c, 'Z', []byte("I"))
		for {
			typ, q, err := pgRead(br)
			if err != nil || typ != 'Q' {
				return
			}
			a := says(strings.TrimRight(string(q), "\x00"))
			if code, bad := strings.CutPrefix(a, "!"); bad {
				pgSend(c, 'E', []byte("SERROR\x00C"+code+"\x00Mno\x00\x00"))
			} else {
				pgSend(c, 'T', []byte{0, 0})
				pgSend(c, 'D', append(binary.BigEndian.AppendUint32([]byte{0, 1}, uint32(len(a))), a...))
				pgSend(c, 'C', []byte("SELECT 1\x00"))
			}
			pgSend(c, 'Z', []byte("I"))
		}
	}
}

func TestPostgresRole(t *testing.T) {
	is := func(state string) func(string) string {
		return func(sql string) string {
			switch {
			case strings.Contains(sql, "pg_stat_wal_receiver"):
				return state
			case strings.Contains(sql, "pg_is_in_recovery"):
				return "archive"
			}
			return "7"
		}
	}
	for _, c := range []struct {
		name   string
		says   func(string) string
		role   string
		vote   Vote
		reason string
		detail string
	}{
		{"primary", is("primary"), "primary", VoteOK, ReasonOK, "primary"},
		{"a replica now", is("replica"), "primary", VoteFail, ReasonAssertFailed, "PostgreSQL role is replica, expected primary"},
		{"replica", is("replica"), "replica", VoteOK, ReasonOK, "replica"},
		{"took over", is("primary"), "replica", VoteFail, ReasonAssertFailed, "PostgreSQL role is primary, expected replica"},
		{"cut off", is("cut off"), "replica", VoteFail, ReasonAssertFailed, "receives nothing from its primary"},
		{"from an archive", is("archive"), "replica", VoteOK, ReasonOK, "replica"},
		{"cannot say how it follows", is("!0A000"), "replica", VoteOK, ReasonOK, "replica"},
	} {
		at := serve(t, pgServer(c.says))
		for _, query := range []string{"", "SELECT 7"} {
			o := map[string]string{"proto": "postgres", "user": "mon", "role": c.role}
			if query != "" {
				o["query"] = query
			}
			r := run(t, Spec{Type: "TCP", Target: at, Opts: o})
			if r.Vote != c.vote || r.Reason != c.reason || !strings.Contains(r.Detail, c.detail) {
				t.Errorf("%s %q: %v %s %q, want %v %s %q", c.name, query, r.Vote, r.Reason, r.Detail, c.vote, c.reason, c.detail)
			}
			if query != "" && c.vote == VoteOK && r.Metrics["value"] != 7 {
				t.Errorf("%s: the query's number is %v", c.name, r.Metrics["value"])
			}
		}
	}
	if err := Validate(Spec{Type: "TCP", Target: "a:1", Opts: map[string]string{"proto": "postgres", "role": "primary"}}); err == nil {
		t.Error("role= without user= was accepted")
	}
	if err := Validate(Spec{Type: "TCP", Target: "a:1", Opts: map[string]string{"proto": "mysql", "user": "u", "role": "master"}}); err == nil {
		t.Error("an unknown role was accepted")
	}
}

func myStr(s string) []byte { return append([]byte{byte(len(s))}, s...) }

// myServer is an old server (it does not know the word REPLICA) that
// answers each statement with a row, an empty result, or an error.
func myServer(says func(sql string) (names, row []string, code int)) func(net.Conn) {
	return myServerAt("5.7.44", func(sql string) myAnswer {
		names, row, code := says(sql)
		a := myAnswer{names: names, code: code}
		if row != nil {
			a.rows = [][]string{row}
		}
		return a
	})
}

// myServerAt lets anybody in and answers each statement from says.
func myServerAt(version string, says func(sql string) myAnswer) func(net.Conn) {
	return func(c net.Conn) {
		g := append([]byte{10}, version+"\x00\x01\x00\x00\x00abcdefgh\x00"...)
		caps := uint32(myProtocol41 | mySecureConn | myPluginAuth | myLongPassword | myConnectWithDB)
		g = binary.LittleEndian.AppendUint16(g, uint16(caps))
		g = append(g, 45, 2, 0)
		g = binary.LittleEndian.AppendUint16(g, uint16(caps>>16))
		g = append(append(append(g, 21), make([]byte, 10)...), "ijklmnopqrst\x00mysql_native_password\x00"...)
		myPacket(c, 0, g)
		br := bufio.NewReader(c)
		_, _ = myRead(br)
		myPacket(c, 2, []byte{0, 0, 0, 2, 0, 0, 0})
		for {
			_, p := myRead(br)
			if len(p) == 0 || p[0] == 0x01 {
				return
			}
			if p[0] != 0x03 || strings.HasPrefix(string(p[1:]), "SET ") {
				myPacket(c, 1, []byte{0, 0, 0, 2, 0, 0, 0})
				continue
			}
			a := says(string(p[1:]))
			if a.code != 0 {
				myPacket(c, 1, append(binary.LittleEndian.AppendUint16([]byte{0xff}, uint16(a.code)), "#42000no"...))
				continue
			}
			seq := byte(1)
			send := func(b []byte) { myPacket(c, seq, b); seq++ }
			send([]byte{byte(len(a.names))})
			for _, n := range a.names {
				send(append(append(append(myStr("def"), 0, 0, 0), myStr(n)...), append(myStr(n), 12, 45, 0, 0, 0, 0, 0, 253, 0, 0, 0, 0, 0)...))
			}
			eof := []byte{0xfe, 0, 0, 2, 0}
			send(eof)
			for _, row := range a.rows {
				var b []byte
				for _, v := range row {
					b = append(b, myStr(v)...)
				}
				send(b)
			}
			send(eof)
		}
	}
}

func TestMySQLRole(t *testing.T) {
	names := []string{"Slave_IO_State", "Master_Host", "Master_Port", "Slave_IO_Running", "Slave_SQL_Running", "Last_IO_Error", "Last_SQL_Error", "Seconds_Behind_Master"}
	status := func(row ...string) func(string) ([]string, []string, int) {
		return func(sql string) ([]string, []string, int) {
			switch {
			case strings.Contains(sql, "REPLICA STATUS"):
				return nil, nil, 1064 // an older server does not know the word
			case strings.Contains(sql, "SLAVE STATUS"):
				return names, row, 0
			case strings.Contains(sql, "read_only"):
				return []string{"r"}, []string{"1"}, 0
			}
			return []string{"n"}, []string{"7"}, 0
		}
	}
	denied := func(sql string) ([]string, []string, int) {
		if strings.Contains(sql, "STATUS") {
			return nil, nil, 1227
		}
		return []string{"r"}, []string{"0"}, 0
	}
	for _, c := range []struct {
		name   string
		says   func(string) ([]string, []string, int)
		role   string
		vote   Vote
		reason string
		detail string
	}{
		{"replica", status("Waiting", "10.0.0.1", "3306", "Yes", "Yes", "", "", "2"), "replica", VoteOK, ReasonOK, "replica of 10.0.0.1:3306, 2 s behind"},
		{"cut off", status("", "10.0.0.1", "3306", "Connecting", "Yes", "Can't connect to server", "", ""), "replica", VoteFail, ReasonAssertFailed, "receives nothing from 10.0.0.1:3306: Can't connect to server"},
		{"stopped by an error", status("", "10.0.0.1", "3306", "Yes", "No", "", "Duplicate entry '1'", ""), "replica", VoteFail, ReasonAssertFailed, "no longer applies the changes of 10.0.0.1:3306: Duplicate entry '1'"},
		{"not a replica", status(), "replica", VoteFail, ReasonAssertFailed, "MySQL is not a replica"},
		{"may not ask", denied, "replica", VoteAbstain, ReasonNoData, "REPLICATION CLIENT"},
		{"primary", denied, "primary", VoteOK, ReasonOK, "primary"},
		{"read-only now", status("Waiting", "10.0.0.1", "3306", "Yes", "Yes", "", "", "0"), "primary", VoteFail, ReasonAssertFailed, "MySQL is read-only, expected the primary"},
	} {
		at := serve(t, myServer(c.says))
		for _, query := range []string{"", "SELECT 7"} {
			o := map[string]string{"proto": "mysql", "user": "mon", "role": c.role}
			if query != "" {
				o["query"] = query
			}
			r := run(t, Spec{Type: "TCP", Target: at, Opts: o})
			if r.Vote != c.vote || r.Reason != c.reason || !strings.Contains(r.Detail, c.detail) {
				t.Errorf("%s %q: %v %s %q, want %v %s %q", c.name, query, r.Vote, r.Reason, r.Detail, c.vote, c.reason, c.detail)
			}
		}
	}
}

// FuzzMemberReplies feeds what a server may say about its part to the code
// that reads it: it ends, within its bounds, whatever the bytes are.
func FuzzMemberReplies(f *testing.F) {
	f.Add([]byte("*5\r\n$5\r\nslave\r\n$8\r\n10.0.0.1\r\n:6379\r\n$9\r\nconnected\r\n:42\r\n"))
	f.Add([]byte("*2\r\n*-1\r\n$-1\r\n"))
	f.Add([]byte("master0:name=shop,status=sdown,odown,address=10.0.0.1:6379,slaves=2,sentinels=3\r\n"))
	f.Add(append(append(append(myStr("def"), 0, 0, 0), myStr("Slave_IO_Running")...), myStr("Slave_IO_Running")...))
	f.Add([]byte{0xfe, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		if v, err := respScalars(bufio.NewReader(strings.NewReader(string(b)))); err == nil {
			size := 0
			for _, x := range v {
				size += len(x)
			}
			if len(v) > respMaxItems || size > len(b) {
				t.Errorf("%d values of %d bytes out of %d", len(v), size, len(b))
			}
		}
		_ = redisWatched.FindAllStringSubmatch(string(b), redisMaxWatched)
		if n := myColumn(b); len(n) > len(b) {
			t.Errorf("a name of %d bytes out of %d", len(n), len(b))
		}
		res := myResult{row: b, names: []string{"a", "b", "Slave_IO_Running", myColumn(b)}}
		if v := res.value("Slave_IO_Running"); len(v) > len(b) {
			t.Errorf("a value of %d bytes out of %d", len(v), len(b))
		}
	})
}
