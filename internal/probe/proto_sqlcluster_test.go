package probe

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// What the members of a MySQL cluster say while the cluster around them is
// broken, and what a pooler in front of PostgreSQL lets through. Each
// answer is what the real server gave in that state
// (scripts/live/sql-cluster.sh, TestLiveSQLCluster): MariaDB 13.1 with
// Galera, MySQL 8.4 with group replication, PgBouncer 1.22.

// myAnswer is one row or more, or an error number.
type myAnswer struct {
	names []string
	rows  [][]string
	code  int
}

func myOne(name, value string) myAnswer {
	return myAnswer{names: []string{"Variable_name", "Value"}, rows: [][]string{{name, value}}}
}

// myGalera answers the statements a check asks a Galera node; the rest get
// the number 7.
func myGalera(on, ready, status, state string) func(string) myAnswer {
	return func(sql string) myAnswer {
		switch {
		case strings.Contains(sql, "'wsrep_on'"):
			if on == "" {
				return myAnswer{names: []string{"Variable_name", "Value"}}
			}
			return myOne("wsrep_on", on)
		case strings.Contains(sql, "'wsrep_ready'"):
			return myOne("wsrep_ready", ready)
		case strings.Contains(sql, "'wsrep_cluster_status'"):
			return myOne("wsrep_cluster_status", status)
		case strings.Contains(sql, "'wsrep_local_state_comment'"):
			return myOne("wsrep_local_state_comment", state)
		case strings.Contains(sql, "read_only"):
			return myAnswer{names: []string{"r"}, rows: [][]string{{"OFF"}}}
		}
		return myAnswer{names: []string{"n"}, rows: [][]string{{"7"}}}
	}
}

// myInGroup answers for a member of a replication group.
func myInGroup(readOnly string, group myAnswer) func(string) myAnswer {
	return func(sql string) myAnswer {
		switch {
		case strings.Contains(sql, "wsrep"):
			return myAnswer{names: []string{"Variable_name", "Value"}}
		case strings.Contains(sql, "replication_group_members"):
			return group
		case strings.Contains(sql, "REPLICA STATUS"):
			return myAnswer{names: []string{"Replica_IO_State"}}
		case strings.Contains(sql, "read_only"):
			return myAnswer{names: []string{"r"}, rows: [][]string{{readOnly}}}
		}
		return myAnswer{names: []string{"n"}, rows: [][]string{{"7"}}}
	}
}

func myMembers(total, gone, state, role, primary string) myAnswer {
	return myAnswer{names: []string{"m_total", "m_gone", "m_state", "m_role", "m_primary"}, rows: [][]string{{total, gone, state, role, primary}}}
}

func TestMySQLCluster(t *testing.T) {
	const maria, mysql = "13.1.2-MariaDB-ubu2604", "8.4.13"
	healthy := myMembers("3", "0", "ONLINE", "SECONDARY", "m1:3306")
	for _, c := range []struct {
		name     string
		version  string
		says     func(string) myAnswer
		role     string
		vote     Vote
		degraded bool
		detail   string
	}{
		// Galera: a node without the majority accepts logins, answers a ping
		// and SELECT 1, and refuses every statement on a table.
		{"galera", maria, myGalera("ON", "ON", "Primary", "Synced"), "", VoteOK, false, "MySQL 13.1.2-MariaDB"},
		{"galera, primary", maria, myGalera("ON", "ON", "Primary", "Synced"), "primary", VoteOK, false, "(primary)"},
		{"galera without majority", maria, myGalera("ON", "OFF", "non-Primary", "Initialized"), "", VoteFail, false,
			"the Galera node serves nothing: the cluster is non-Primary, the node is Initialized"},
		{"galera without majority, primary", maria, myGalera("ON", "OFF", "non-Primary", "Initialized"), "primary", VoteFail, false, "the Galera node serves nothing"},
		{"galera node joins", maria, myGalera("ON", "OFF", "Primary", "Joining: receiving State Transfer"), "", VoteFail, false, "the node is Joining"},
		{"no galera", maria, myGalera("OFF", "OFF", "Disconnected", ""), "", VoteOK, false, "MySQL"},
		{"percona cluster without majority", "8.0.36-28.1", myGalera("ON", "OFF", "non-Primary", "Initialized"), "", VoteFail, false, "the Galera node serves nothing"},
		{"a cluster that may not be asked", maria, func(sql string) myAnswer {
			if strings.HasPrefix(sql, "SHOW") {
				return myAnswer{code: 1227}
			}
			return myAnswer{names: []string{"n"}, rows: [][]string{{"7"}}}
		}, "", VoteOK, false, "MySQL"},

		// A replication group: the primary of a minority says that it takes
		// writes, and every write hangs.
		{"group, primary", mysql, myInGroup("0", myMembers("3", "0", "ONLINE", "PRIMARY", "m1:3306")), "primary", VoteOK, false, "(primary)"},
		{"group, secondary", mysql, myInGroup("1", healthy), "replica", VoteOK, false, "(replica of m1:3306, in its group)"},
		{"group, secondary is no primary", mysql, myInGroup("1", healthy), "primary", VoteFail, false, "MySQL is read-only, expected the primary"},
		{"group, primary is no secondary", mysql, myInGroup("0", myMembers("3", "0", "ONLINE", "PRIMARY", "m1:3306")), "replica", VoteFail, false, "MySQL is not a replica"},
		{"group of three, one gone", mysql, myInGroup("0", myMembers("3", "1", "ONLINE", "PRIMARY", "m1:3306")), "", VoteOK, false, "MySQL 8.4.13"},
		{"group without majority, primary", mysql, myInGroup("0", myMembers("3", "2", "ONLINE", "PRIMARY", "m1:3306")), "", VoteFail, false,
			"the MySQL group has lost its majority (1 of 3 members reachable): nothing can be written"},
		{"group without majority, role=primary", mysql, myInGroup("0", myMembers("3", "2", "ONLINE", "PRIMARY", "m1:3306")), "primary", VoteFail, false, "lost its majority"},
		{"group of two, one gone", mysql, myInGroup("0", myMembers("2", "1", "ONLINE", "PRIMARY", "m1:3306")), "", VoteFail, false, "(1 of 2 members reachable)"},
		{"group without majority, secondary", mysql, myInGroup("1", myMembers("3", "2", "ONLINE", "SECONDARY", "m1:3306")), "replica", VoteOK, true,
			"the MySQL group has lost its majority (1 of 3 members reachable), so nothing can be written"},
		{"member dropped", mysql, myInGroup("1", myMembers("1", "0", "ERROR", "", "")), "", VoteFail, false, "the MySQL server has been dropped from its group: what it serves is no longer updated"},
		{"member dropped, role=replica", mysql, myInGroup("1", myMembers("1", "0", "ERROR", "", "")), "replica", VoteFail, false, "dropped from its group"},
		{"member copies", mysql, myInGroup("1", myMembers("3", "0", "RECOVERING", "SECONDARY", "m1:3306")), "replica", VoteOK, true, "it is copying the data of its group"},
		{"group not started", mysql, myInGroup("0", myMembers("1", "0", "OFFLINE", "", "")), "", VoteOK, false, "MySQL 8.4.13"},
		{"no group", mysql, myInGroup("0", myMembers("0", "", "", "", "")), "primary", VoteOK, false, "(primary)"},
		{"the group may not be read", mysql, myInGroup("0", myAnswer{code: 1142}), "", VoteOK, false, "MySQL 8.4.13"},
		{"the group may not be read, role=replica", mysql, myInGroup("1", myAnswer{code: 1142}), "replica", VoteFail, false,
			"MySQL is not a replica; a member of a replication group is known by performance_schema.replication_group_members, which the account may not read"},
	} {
		at := serve(t, myServerAt(c.version, c.says))
		for _, query := range []string{"", "SELECT 7"} {
			o := map[string]string{"proto": "mysql", "user": "mon"}
			if c.role != "" {
				o["role"] = c.role
			}
			if query != "" {
				o["query"] = query
			}
			r := run(t, Spec{Type: "TCP", Target: at, Opts: o})
			if r.Vote != c.vote || r.Degraded != c.degraded || !strings.Contains(r.Detail, c.detail) && query == "" {
				t.Errorf("%s %q: %v degraded=%v %q, want %v %v %q", c.name, query, r.Vote, r.Degraded, r.Detail, c.vote, c.degraded, c.detail)
			}
		}
	}
}

// read_only is a word since MariaDB 12: OFF, ON, NO_LOCK, NO_LOCK_NO_ADMIN.
func TestMySQLReadOnlyIsAWord(t *testing.T) {
	for value, vote := range map[string]Vote{"0": VoteOK, "OFF": VoteOK, "1": VoteFail, "ON": VoteFail, "NO_LOCK": VoteFail, "NO_LOCK_NO_ADMIN": VoteFail, "": VoteFail} {
		at := serve(t, myServerAt("13.1.2-MariaDB", func(sql string) myAnswer {
			if strings.Contains(sql, "read_only") {
				return myAnswer{names: []string{"r"}, rows: [][]string{{value}}}
			}
			return myAnswer{names: []string{"n"}}
		}))
		r := run(t, Spec{Type: "TCP", Target: at, Opts: map[string]string{"proto": "mysql", "user": "mon", "role": "primary"}})
		if r.Vote != vote {
			t.Errorf("read_only %q: %v %q, want %v", value, r.Vote, r.Detail, vote)
		}
	}
}

// A replica of several primaries is one only while all of them feed it, and
// what was read of its state must not be taken for the next answer.
func TestMySQLReplicaOfSeveral(t *testing.T) {
	names := []string{"Channel_Name", "Source_Host", "Source_Port", "Replica_IO_Running", "Replica_SQL_Running", "Last_IO_Error", "Last_SQL_Error", "Seconds_Behind_Source"}
	a := []string{"a", "10.0.0.1", "3306", "Yes", "Yes", "", "", "1"}
	b := []string{"b", "10.0.0.2", "3306", "Yes", "Yes", "", "", "4"}
	cut := []string{"b", "10.0.0.2", "3306", "Connecting", "Yes", "Can't connect", "", ""}
	own := []string{"group_replication_recovery", "", "0", "No", "No", "", "", ""}
	many := [][]string{}
	for i := range 2000 {
		many = append(many, []string{fmt.Sprint(i), "10.0.0.1", "3306", "Yes", "Yes", "", "", "0"})
	}
	for _, c := range []struct {
		name    string
		version string
		rows    [][]string
		vote    Vote
		detail  string
	}{
		{"both", "8.4.1", [][]string{a, b}, VoteOK, "replica of 10.0.0.1:3306 and 10.0.0.2:3306, 4 s behind"},
		{"the second is cut off", "8.4.1", [][]string{a, cut}, VoteFail, "receives nothing from 10.0.0.2:3306: Can't connect"},
		{"the group's own channel", "8.4.1", [][]string{own, a}, VoteOK, "replica of 10.0.0.1:3306, 1 s behind"},
		{"MariaDB, named connections", "10.11.2-MariaDB", [][]string{a, cut}, VoteFail, "receives nothing from 10.0.0.2:3306"},
		{"a list without end", "8.4.1", many, VoteFail, "too many rows"},
	} {
		at := serve(t, myServerAt(c.version, func(sql string) myAnswer {
			switch {
			case strings.Contains(sql, "ALL SLAVES STATUS") == strings.Contains(c.version, "MariaDB") && strings.Contains(sql, "STATUS") && !strings.Contains(sql, "wsrep"):
				return myAnswer{names: names, rows: c.rows}
			case strings.Contains(sql, "STATUS"):
				return myAnswer{names: names} // the connection without a name
			}
			return myAnswer{names: []string{"n"}, rows: [][]string{{"7"}}}
		}))
		for _, query := range []string{"", "SELECT 7"} {
			o := map[string]string{"proto": "mysql", "user": "mon", "role": "replica"}
			if query != "" {
				o["query"] = query
			}
			r := run(t, Spec{Type: "TCP", Target: at, Opts: o})
			if r.Vote != c.vote || !strings.Contains(r.Detail, c.detail) {
				t.Errorf("%s %q: %v %q, want %v %q", c.name, query, r.Vote, r.Detail, c.vote, c.detail)
			}
		}
	}
}

// A server that answers the ping and then says nothing about its cluster is
// up: it answered what was asked of it, and the check does not wait long.
func TestMySQLSilentAboutItsCluster(t *testing.T) {
	quit := make(chan struct{})
	defer close(quit)
	at := serve(t, myServerAt("8.0.0-compatible", func(sql string) myAnswer {
		<-quit
		return myAnswer{}
	}))
	begun := time.Now()
	r := run(t, Spec{Type: "TCP", Target: at, Opts: map[string]string{"proto": "mysql", "user": "mon"}, Timeout: 5 * time.Second})
	if took := time.Since(begun); r.Vote != VoteOK || took > 3*time.Second {
		t.Errorf("%v %q after %v", r.Vote, r.Detail, took)
	}
}

// A column name of a megabyte, 256 times, is not kept.
func TestMySQLLongColumnNames(t *testing.T) {
	def := append(append([]byte{3}, "def\x00\x00\x00\x00"...), 0xfd, 0, 0, 1) // a name of 65536 bytes
	def = append(def, make([]byte, 65536)...)
	if n := myColumn(def); n != "" {
		t.Errorf("a name of %d bytes is kept", len(n))
	}
}

// pooler is PgBouncer in front of a server: it takes the start parameters it
// knows and refuses the others, and gives each transaction the next server
// connection. It notes the statements, and whether a setting was left on a
// connection that the next client gets.
type pooler struct {
	mu     sync.Mutex
	asked  []string
	leaked []string
	mode   string // "", or "statement": no transactions
	noKnow bool   // the server does not know statement_timeout
}

func (p *pooler) serve(c net.Conn) {
	br := bufio.NewReader(c)
	var h [4]byte
	if _, err := br.Read(h[:]); err != nil {
		return
	}
	body := make([]byte, binary.BigEndian.Uint32(h[:])-4)
	if _, err := br.Read(body); err != nil {
		return
	}
	kv := strings.Split(string(body[4:]), "\x00")
	for i := 0; i+1 < len(kv) && kv[i] != ""; i += 2 {
		if !slices.Contains([]string{"user", "database", "application_name", "client_encoding", "datestyle", "timezone", "standard_conforming_strings"}, kv[i]) {
			pgSend(c, 'E', []byte("SFATAL\x00C08P01\x00Munsupported startup parameter: "+kv[i]+"\x00\x00"))
			return
		}
	}
	pgSend(c, 'R', pgAuth(0, nil))
	pgSend(c, 'S', []byte("server_version\x0016.4\x00"))
	state := byte('I')
	pgSend(c, 'Z', []byte{state})
	fail := func(code, msg string) {
		pgSend(c, 'E', []byte("SERROR\x00C"+code+"\x00M"+msg+"\x00\x00"))
		if state == 'T' {
			state = 'E'
		}
	}
	for {
		typ, q, err := pgRead(br)
		if err != nil || typ != 'Q' {
			if state != 'I' {
				p.mu.Lock()
				p.leaked = append(p.leaked, "the client left inside a transaction")
				p.mu.Unlock()
			}
			return
		}
		sql := strings.TrimRight(string(q), "\x00")
		p.mu.Lock()
		p.asked = append(p.asked, sql)
		p.mu.Unlock()
		up := strings.ToUpper(sql)
		switch {
		case strings.HasPrefix(up, "ROLLBACK"):
			state = 'I'
			pgSend(c, 'C', []byte("ROLLBACK\x00"))
		case state == 'E':
			fail("25P02", "current transaction is aborted")
		case strings.HasPrefix(up, "BEGIN") && p.mode == "statement":
			fail("08P01", "transaction blocks not allowed in statement pooling mode")
			return
		case strings.HasPrefix(up, "BEGIN"):
			state = 'T'
			pgSend(c, 'C', []byte("BEGIN\x00"))
		case strings.HasPrefix(up, "SET LOCAL") && p.noKnow:
			fail("42704", "unrecognized configuration parameter")
		case strings.HasPrefix(up, "SET LOCAL") && state == 'T':
			pgSend(c, 'C', []byte("SET\x00"))
		case strings.HasPrefix(up, "SET"):
			p.mu.Lock()
			p.leaked = append(p.leaked, sql)
			p.mu.Unlock()
			pgSend(c, 'C', []byte("SET\x00"))
		case strings.Contains(sql, "broken"):
			fail("42P01", "relation does not exist")
		default:
			v := "7"
			if strings.Contains(sql, "pg_is_in_recovery") {
				v = "primary"
			}
			pgSend(c, 'T', []byte{0, 0})
			pgSend(c, 'D', append(binary.BigEndian.AppendUint32([]byte{0, 1}, uint32(len(v))), v...))
			pgSend(c, 'C', []byte("SELECT 1\x00"))
		}
		pgSend(c, 'Z', []byte{state})
	}
}

// A query and a role are read through a pooler too, in a transaction that
// cannot write and has a limit, and nothing is left on the connection that
// the next client gets.
func TestPostgresThroughAPooler(t *testing.T) {
	for _, c := range []struct {
		name   string
		p      *pooler
		opts   map[string]string
		vote   Vote
		detail string
	}{
		{"login", &pooler{}, nil, VoteOK, "SELECT 1 ok"},
		{"query", &pooler{}, map[string]string{"query": "SELECT 7"}, VoteOK, "= 7"},
		{"role", &pooler{}, map[string]string{"role": "primary"}, VoteOK, "(primary)"},
		{"role and query", &pooler{}, map[string]string{"role": "primary", "query": "SELECT 7"}, VoteOK, "= 7"},
		{"a query that fails", &pooler{}, map[string]string{"query": "SELECT x FROM broken"}, VoteAbstain, "relation does not exist"},
		{"a server without statement_timeout", &pooler{noKnow: true}, map[string]string{"query": "SELECT 7"}, VoteOK, "= 7"},
		{"no transactions", &pooler{mode: "statement"}, map[string]string{"query": "SELECT 7"}, VoteAbstain, "transaction blocks not allowed"},
		{"no transactions, role", &pooler{mode: "statement"}, map[string]string{"role": "primary"}, VoteOK, "(primary)"},
	} {
		o := map[string]string{"proto": "postgres", "user": "mon"}
		for k, v := range c.opts {
			o[k] = v
		}
		done := make(chan struct{})
		at := serve(t, func(conn net.Conn) { defer close(done); c.p.serve(conn) })
		r := run(t, Spec{Type: "TCP", Target: at, Opts: o})
		if r.Vote != c.vote || !strings.Contains(r.Detail, c.detail) {
			t.Errorf("%s: %v %q, want %v %q", c.name, r.Vote, r.Detail, c.vote, c.detail)
		}
		<-done
		if len(c.p.leaked) > 0 {
			t.Errorf("%s: left behind: %q", c.name, c.p.leaked)
		}
		if q := c.opts["query"]; q != "" {
			i := slices.Index(c.p.asked, q)
			if c.p.mode == "statement" {
				if i >= 0 {
					t.Errorf("%s: the query ran in a session that can write: %q", c.name, c.p.asked)
				}
				continue
			}
			before := strings.Join(c.p.asked[:max(i, 0)], "; ")
			if i < 0 || !strings.Contains(before, "READ ONLY") || !c.p.noKnow && !strings.Contains(before, "statement_timeout") {
				t.Errorf("%s: the query runs without its limits: %q", c.name, c.p.asked)
			}
		}
	}
}
