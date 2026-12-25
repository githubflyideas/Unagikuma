package probe

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
)

// The value of a query is exactly one row whose first column is a finite
// number. Anything else (no row, more rows, NULL, text, NaN, infinity) is
// no value: the check is unknown, never down and never a zero.
func TestQueryNumberStrict(t *testing.T) {
	o := opts{"query": "SELECT x FROM t"}
	for text, v := range map[string]float64{"0": 0, "-1.5": -1.5, " 42 ": 42, "t": 1, "f": 0, "true": 1} {
		if r := queryNumber(Result{Vote: VoteOK}, o, text, false, 1); r.Vote != VoteOK || r.Metrics["value"] != v {
			t.Errorf("%q: %+v", text, r)
		}
	}
	for name, c := range map[string]struct {
		text string
		null bool
		rows int
		want string
	}{
		"no rows":  {"", false, 0, "no rows"},
		"two rows": {"1", false, 2, "more than one row"},
		"null":     {"", true, 1, "NULL"},
		"text":     {"abc", false, 1, "not a number"},
		"empty":    {"", false, 1, "not a number"},
		"NaN":      {"NaN", false, 1, "not a number"},
		"Infinity": {"Infinity", false, 1, "not a number"},
		"-inf":     {"-inf", false, 1, "not a number"},
	} {
		r := queryNumber(Result{Vote: VoteOK}, o, c.text, c.null, c.rows)
		if r.Vote != VoteAbstain || r.Reason != ReasonNoData || !strings.Contains(r.Detail, c.want) {
			t.Errorf("%s: %+v", name, r)
		}
		if _, ok := r.Metrics["value"]; ok {
			t.Errorf("%s: a value was recorded", name)
		}
	}
}

// pgQueryServer logs anyone in (trust) and answers the query with rows
// (nil is NULL), or with an error of SQLSTATE code.
func pgQueryServer(t *testing.T, rows []*string, code string) string {
	return serve(t, func(c net.Conn) {
		br := bufio.NewReader(c)
		var h [4]byte
		if _, err := io.ReadFull(br, h[:]); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint32(h[:])-4)
		if _, err := io.ReadFull(br, body); err != nil {
			return
		}
		pgSend(c, 'R', pgAuth(0, nil))
		pgSend(c, 'S', []byte("server_version\x0016.4\x00"))
		pgSend(c, 'Z', []byte("I"))
		for { // the transaction around the query
			typ, q, _ := pgRead(br)
			if typ != 'Q' {
				return
			}
			if strings.HasPrefix(string(q), "SELECT") {
				break
			}
			pgSend(c, 'C', []byte("BEGIN\x00"))
			pgSend(c, 'Z', []byte("T"))
		}
		if code != "" {
			pgSend(c, 'E', []byte("SERROR\x00C"+code+"\x00Mpermission denied for table pg_stat_replication\x00\x00"))
			pgSend(c, 'Z', []byte("I"))
			pgRead(br)
			return
		}
		pgSend(c, 'T', []byte{0, 1, 'x', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
		for _, v := range rows {
			d := []byte{0, 1}
			if v == nil {
				d = binary.BigEndian.AppendUint32(d, 0xFFFFFFFF)
			} else {
				d = binary.BigEndian.AppendUint32(d, uint32(len(*v)))
				d = append(d, *v...)
			}
			pgSend(c, 'D', d)
		}
		pgSend(c, 'C', []byte("SELECT\x00"))
		pgSend(c, 'Z', []byte("I"))
		pgRead(br)
	})
}

func strp(s string) *string { return &s }

// PostgreSQL: a value the account may not read, a NULL lag, or a role
// query with no row is unknown; an error that is not about reading the
// value still fails the check.
func TestPostgresNoData(t *testing.T) {
	check := func(addr string) Result {
		return run(t, Spec{Type: "TCP", Target: addr, Opts: map[string]string{"proto": "postgres", "user": "mon", "query": "SELECT 1"}})
	}
	want(t, check(pgQueryServer(t, []*string{strp("20")}, "")), VoteOK, ReasonOK)
	for name, c := range map[string]struct {
		rows []*string
		code string
	}{
		"no permission":    {nil, "42501"},
		"no such table":    {nil, "42P01"},
		"no such column":   {nil, "42703"},
		"no such function": {nil, "42883"},
		"division by zero": {nil, "22012"},
		"replay_lag NULL":  {[]*string{nil}, ""},
		"no row":           {[]*string{}, ""},
		"two rows":         {[]*string{strp("1"), strp("2")}, ""},
	} {
		if r := check(pgQueryServer(t, c.rows, c.code)); r.Vote != VoteAbstain || r.Reason != ReasonNoData {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// The database refusing work is a failure, not missing data.
	for _, code := range []string{"53300", "57P03", "XX001", "42601"} {
		if r := check(pgQueryServer(t, nil, code)); r.Vote != VoteFail {
			t.Errorf("SQLSTATE %s: %+v", code, r)
		}
	}
}

// myQueryServer logs in with mysql_native_password (user mon, password
// pw) and answers the SELECT with rows (nil is NULL), or with error code.
func myQueryServer(t *testing.T, rows []*string, code uint16) string {
	login := fakeMySQL("mysql_native_password", "mon", "pw", false)
	return serve(t, func(c net.Conn) {
		// The login handler reads the first command, which is always the
		// SET that makes the session read-only: answer it.
		login(c)
		myPacket(c, 1, []byte{0, 0, 0, 2, 0, 0, 0})
		br := bufio.NewReader(c)
		for {
			_, p := myRead(br)
			if len(p) == 0 || p[0] != 0x03 {
				return
			}
			q := string(p[1:])
			if strings.HasPrefix(q, "SET ") {
				myPacket(c, 1, []byte{0, 0, 0, 2, 0, 0, 0})
				continue
			}
			if code != 0 {
				e := binary.LittleEndian.AppendUint16([]byte{0xff}, code)
				myPacket(c, 1, append(e, "#42000no access"...))
				continue
			}
			myPacket(c, 1, []byte{1})
			myPacket(c, 2, append([]byte{3}, "def"...)) // a column definition (content unread)
			myPacket(c, 3, []byte{0xfe, 0, 0, 2, 0})
			s := byte(4)
			for _, v := range rows {
				if v == nil {
					myPacket(c, s, []byte{0xfb})
				} else {
					myPacket(c, s, append([]byte{byte(len(*v))}, *v...))
				}
				s++
			}
			myPacket(c, s, []byte{0xfe, 0, 0, 2, 0})
		}
	})
}

// MySQL: a missing denominator (NULL), no replica row, a variable the
// account cannot read or this version does not have: all unknown.
func TestMySQLNoData(t *testing.T) {
	check := func(addr string) Result {
		return run(t, Spec{Type: "TCP", Target: addr, Opts: map[string]string{"proto": "mysql", "user": "mon", "password": "pw", "query": "SELECT 1"}})
	}
	if r := check(myQueryServer(t, []*string{strp("160")}, 0)); r.Vote != VoteOK || r.Metrics["value"] != 160 {
		t.Fatalf("one row: %+v", r)
	}
	for name, c := range map[string]struct {
		rows []*string
		code uint16
	}{
		"NULL":                 {[]*string{nil}, 0},
		"no replica row":       {[]*string{}, 0},
		"two rows":             {[]*string{strp("1"), strp("2")}, 0},
		"variable not allowed": {nil, 1227},
		"table not allowed":    {nil, 1142},
		"no such variable":     {nil, 1193},
		"no such table":        {nil, 1146},
	} {
		if r := check(myQueryServer(t, c.rows, c.code)); r.Vote != VoteAbstain || r.Reason != ReasonNoData {
			t.Errorf("%s: %+v", name, r)
		}
	}
	for _, code := range []uint16{1040, 1205, 1064} { // too many connections, lock wait, syntax
		if r := check(myQueryServer(t, nil, code)); r.Vote != VoteFail {
			t.Errorf("error %d: %+v", code, r)
		}
	}
}
