package probe

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // mysql_native_password is defined with SHA-1
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	myLongPassword   = 0x00000001
	myConnectWithDB  = 0x00000008
	myProtocol41     = 0x00000200
	mySSL            = 0x00000800
	mySecureConn     = 0x00008000
	myPluginAuth     = 0x00080000
	myMaxPacket      = 1 << 24
	myCharsetUTF8MB4 = 45
)

// mysqlConn frames MySQL packets: 3-byte length, sequence number, payload.
type mysqlConn struct {
	c   net.Conn
	br  *bufio.Reader
	seq byte
}

func (m *mysqlConn) read() ([]byte, error) {
	var h [4]byte
	if _, err := io.ReadFull(m.br, h[:]); err != nil {
		return nil, err
	}
	n := int(h[0]) | int(h[1])<<8 | int(h[2])<<16
	m.seq = h[3] + 1
	if n > 1<<20 {
		return nil, errors.New("packet too large")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(m.br, b)
	return b, err
}

func (m *mysqlConn) write(p []byte) error {
	h := []byte{byte(len(p)), byte(len(p) >> 8), byte(len(p) >> 16), m.seq}
	m.seq++
	_, err := m.c.Write(append(h, p...))
	return err
}

func myError(p []byte) (int, string) {
	if len(p) < 3 {
		return 0, "error"
	}
	code := int(binary.LittleEndian.Uint16(p[1:]))
	msg := p[3:]
	if len(msg) > 6 && msg[0] == '#' {
		msg = msg[6:]
	}
	return code, string(msg)
}

func cstr(b []byte) (string, []byte) {
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return string(b), nil
	}
	return string(b[:i]), b[i+1:]
}

// scramble computes the auth response of the two common MySQL plugins.
func scramble(plugin, pass string, salt []byte) []byte {
	if pass == "" {
		return nil
	}
	switch plugin {
	case "caching_sha2_password":
		h1 := sha256.Sum256([]byte(pass))
		h2 := sha256.Sum256(h1[:])
		h3 := sha256.Sum256(append(h2[:], salt...))
		out := make([]byte, 32)
		for i := range out {
			out[i] = h1[i] ^ h3[i]
		}
		return out
	default: // mysql_native_password
		h1 := sha1.Sum([]byte(pass)) //nolint:gosec
		h2 := sha1.Sum(h1[:])        //nolint:gosec
		h3 := sha1.Sum(append(append([]byte{}, salt...), h2[:]...))
		out := make([]byte, 20)
		for i := range out {
			out[i] = h1[i] ^ h3[i]
		}
		return out
	}
}

// mysqlCheck reads the server greeting and, with user=, logs in and sends
// COM_PING. Without credentials the greeting proves MySQL answers.
func mysqlCheck(ctx context.Context, conn net.Conn, host string, o opts, r Result) Result {
	m := &mysqlConn{c: conn, br: bufio.NewReader(conn)}
	g, err := m.read()
	if err != nil {
		return protoFail(r, "MySQL greeting", err)
	}
	if len(g) > 0 && g[0] == 0xff {
		code, msg := myError(g)
		return loginRefused(r, "MySQL refuses this host: %s (%d)", msg, code)
	}
	gr, problem := parseMyGreeting(g)
	if problem != "" {
		return failKeep(r, ReasonProtoError, "%s", problem)
	}
	user := o.str("user", "")
	if user == "" {
		r.Detail = "MySQL " + gr.version + " answers (no credentials given; login not tried)"
		return r
	}
	want := uint32(myLongPassword | myProtocol41 | mySecureConn | myPluginAuth)
	db := o.str("database", "")
	if db != "" {
		want |= myConnectWithDB
	}
	l := &myLogin{m: m, pass: o.str("password", ""), plugin: gr.plugin, salt: gr.salt, version: gr.version, o: o, ctx: ctx}
	if o.on("ssl") {
		if gr.caps&mySSL == 0 {
			return failKeep(r, ReasonAssertFailed, "the server does not offer SSL")
		}
		want |= mySSL
		if err := m.write(myHead(want)); err != nil {
			return protoFail(r, "SSL request", err)
		}
		tc := tls.Client(conn, &tls.Config{ServerName: o.str("servername", host), InsecureSkipVerify: o.on("insecure")}) //nolint:gosec // opt-in
		if err := tc.HandshakeContext(ctx); err != nil {
			return failKeep(r, ReasonTLS, "TLS handshake failed: %v", rootErr(err))
		}
		cs := tc.ConnectionState()
		r = annotateTLS(r, &cs)
		m.c, m.br, l.secure = tc, bufio.NewReader(tc), true
	}
	auth := scramble(l.plugin, l.pass, l.salt)
	resp := myHead(want)
	resp = append(append(resp, user...), 0)
	resp = append(append(resp, byte(len(auth))), auth...)
	if db != "" {
		resp = append(append(resp, db...), 0)
	}
	resp = append(append(resp, l.plugin...), 0)
	if err := m.write(resp); err != nil {
		return protoFail(r, "login", err)
	}
	for {
		p, err := m.read()
		if err != nil {
			return protoFail(r, "login", err)
		}
		if res, done := l.reply(p, r); done {
			return res
		}
	}
}

// myHead is the start of a handshake response with capabilities c.
func myHead(c uint32) []byte {
	b := binary.LittleEndian.AppendUint32(nil, c)
	b = binary.LittleEndian.AppendUint32(b, myMaxPacket)
	b = append(b, myCharsetUTF8MB4)
	return append(b, make([]byte, 23)...)
}

// myGreeting is what the server's first packet says.
type myGreeting struct {
	version, plugin string
	salt            []byte
	caps            uint32
}

// parseMyGreeting reads a protocol 10 greeting; problem says what is wrong
// with one that is not.
func parseMyGreeting(g []byte) (gr myGreeting, problem string) {
	if len(g) < 33 || g[0] != 10 {
		return gr, "not a MySQL greeting"
	}
	version, rest := cstr(g[1:])
	if len(rest) < 4+8+1+2+1+2+2+1+10 {
		return gr, "short MySQL greeting"
	}
	rest = rest[4:] // connection id
	salt := append([]byte{}, rest[:8]...)
	rest = rest[9:] // salt part 1 and filler
	caps := uint32(binary.LittleEndian.Uint16(rest))
	rest = rest[2+1+2:] // capabilities low, charset, status
	caps |= uint32(binary.LittleEndian.Uint16(rest)) << 16
	saltLen := int(rest[2])
	rest = rest[3+10:]
	n := max(13, saltLen-8)
	if len(rest) < n {
		n = len(rest)
	}
	salt = append(salt, bytes.TrimRight(rest[:n], "\x00")...)
	plugin := "mysql_native_password"
	if len(rest) > n {
		if p, _ := cstr(rest[n:]); p != "" {
			plugin = p
		}
	}
	return myGreeting{version: version, plugin: plugin, salt: salt, caps: caps}, ""
}

// myLogin follows the server's replies to a login.
type myLogin struct {
	m               *mysqlConn
	pass            string
	plugin, version string
	salt            []byte
	secure          bool // the connection is TLS
	o               opts
	ctx             context.Context
	member          *myGroup // once asked for
}

// reply handles one packet of the login; done says the check is over.
func (l *myLogin) reply(p []byte, r Result) (Result, bool) {
	m := l.m
	if len(p) == 0 {
		return failKeep(r, ReasonProtoError, "empty reply"), true
	}
	switch p[0] {
	case 0x00: // OK: logged in
		return l.ping(r), true
	case 0xff:
		code, msg := myError(p)
		if code == 1045 || code == 1044 || code == 1698 {
			return loginRefused(r, "MySQL refused the login: %s", msg), true
		}
		return failKeep(r, ReasonAssertFailed, "MySQL: %s (%d)", msg, code), true
	case 0xfe: // auth switch
		name, data := cstr(p[1:])
		l.plugin, l.salt = name, bytes.TrimRight(data, "\x00")
		if err := m.write(scramble(l.plugin, l.pass, l.salt)); err != nil {
			return protoFail(r, "login", err), true
		}
		return r, false
	case 0x01: // more auth data (caching_sha2_password)
		return l.moreAuth(p, r)
	}
	return failKeep(r, ReasonProtoError, "unexpected reply 0x%02x", p[0]), true
}

// ping sends COM_PING once logged in (or runs the monitor's query).
func (l *myLogin) ping(r Result) Result {
	part := ""
	if want := strings.ToLower(l.o.str("role", "")); want != "" {
		var ok bool
		if part, r, ok = l.role(want, r); !ok {
			l.quit()
			return r
		}
	}
	if l.o.has("query") {
		return l.query(part, r)
	}
	r = l.pong(part, r)
	l.quit()
	return r
}

func (l *myLogin) quit() {
	l.m.seq = 0
	_ = l.m.write([]byte{0x01}) // COM_QUIT
}

func (l *myLogin) pong(part string, r Result) Result {
	m := l.m
	m.seq = 0
	if err := m.write([]byte{0x0e}); err != nil { // COM_PING
		return protoFail(r, "ping", err)
	}
	q, err := m.read()
	if err != nil {
		return protoFail(r, "ping", err)
	}
	if len(q) == 0 || q[0] != 0x00 {
		code, msg := myError(q)
		return failKeep(r, ReasonAssertFailed, "COM_PING failed: %s (%d)", msg, code)
	}
	r.Detail = oneLine("MySQL " + l.version + part + ": login and ping ok")
	return l.cluster(r)
}

// myResult is what a statement answered.
type myResult struct {
	first string // the first column of the first row
	null  bool
	rows  int  // 0, 1, or 2 for more than one (the rest is not read)
	ok    bool // an OK packet: no result set
	err   string
	code  int      // the error number with err
	names []string // the columns, the first myMaxNames of them
	row   []byte   // the first row as it came
	more  [][]byte // the rows after it, as far as they were asked for
}

const (
	myMaxNames = 256
	myMaxName  = 256       // bytes of a column's name
	myMaxRows  = 256       // of a statement that is read to its end
	myMaxBytes = 256 << 10 // of all its rows
)

// value is a column of the first row by one of its names, "" when it is
// not there or null.
func (m myResult) value(names ...string) string { return m.in(m.row, names...) }

// in is a column of a row by one of its names.
func (m myResult) in(b []byte, names ...string) string {
	for _, n := range m.names {
		var v string
		if len(b) == 0 {
			return ""
		}
		if b[0] == 0xfb { // null
			b = b[1:]
		} else {
			size, rest, ok := myLenEnc(b)
			if !ok || uint64(len(rest)) < size {
				return ""
			}
			v, b = string(rest[:size]), rest[size:]
		}
		if slices.Contains(names, n) {
			return v
		}
	}
	return ""
}

// myColumn is the name in a column definition: the fifth of its texts.
func myColumn(def []byte) string {
	for i := range 5 {
		n, rest, ok := myLenEnc(def)
		if !ok || uint64(len(rest)) < n {
			return ""
		}
		if i == 4 {
			if n > myMaxName {
				return ""
			}
			return string(rest[:n])
		}
		def = rest[n:]
	}
	return ""
}

// role compares the server's part with the one it must have. A primary is
// a server that takes writes; a replica one that receives and applies the
// changes of another, or of all the others it follows.
func (l *myLogin) role(want string, r Result) (string, Result, bool) {
	if want == "primary" {
		res, err := l.exec("SELECT @@global.read_only")
		switch {
		case err != nil:
			return "", protoFail(r, "role", err), false
		case res.err != "":
			return "", failKeep(r, ReasonAssertFailed, "MySQL does not say whether it takes writes: %s", res.err), false
		case res.first != "0" && res.first != "OFF": // a word since MariaDB 12
			return "", failKeep(r, ReasonAssertFailed, "MySQL is read-only, expected the primary"), false
		}
		return " (primary)", r, true
	}
	// MariaDB lists the connections that have a name only when asked for all;
	// the word REPLICA is known since MySQL 8.0.22 and MariaDB 10.5.
	ask := []string{"SHOW REPLICA STATUS", "SHOW SLAVE STATUS"}
	if l.maria() {
		ask = []string{"SHOW ALL SLAVES STATUS", "SHOW SLAVE STATUS"}
	}
	res, err := l.execAll(ask[0])
	if err == nil && res.code == 1064 {
		res, err = l.execAll(ask[1])
	}
	switch {
	case err != nil:
		return "", protoFail(r, "role", err), false
	case res.code == 1227 || res.code == 1142 || res.code == 1045:
		return "", noData(r, "the account may not read the state of the replication: grant it REPLICATION CLIENT (MariaDB: REPLICA MONITOR): %s", res.err), false
	case res.err != "":
		return "", failKeep(r, ReasonAssertFailed, "MySQL does not say how it replicates: %s", res.err), false
	}
	why := func(text string) string {
		if text == "" {
			return "it reports no error"
		}
		return text
	}
	var from []string
	behind := int64(-1)
	for i := range res.rows {
		row := res.row
		if i > 0 {
			row = res.more[i-1]
		}
		if strings.HasPrefix(res.in(row, "Channel_Name"), "group_replication_") {
			continue // the group's own, which rest while all is well
		}
		addr := net.JoinHostPort(res.in(row, "Source_Host", "Master_Host"), res.in(row, "Source_Port", "Master_Port"))
		if res.in(row, "Replica_IO_Running", "Slave_IO_Running") != "Yes" {
			return "", failKeep(r, ReasonAssertFailed, "the MySQL replica receives nothing from %s: %s", addr, why(res.in(row, "Last_IO_Error"))), false
		}
		if res.in(row, "Replica_SQL_Running", "Slave_SQL_Running") != "Yes" {
			return "", failKeep(r, ReasonAssertFailed, "the MySQL replica no longer applies the changes of %s: %s", addr, why(res.in(row, "Last_SQL_Error"))), false
		}
		from = append(from, addr)
		if s, err := strconv.ParseInt(res.in(row, "Seconds_Behind_Source", "Seconds_Behind_Master"), 10, 64); err == nil {
			behind = max(behind, s)
		}
	}
	if len(from) == 0 {
		return l.groupReplica(r)
	}
	part := " (replica of " + strings.Join(from, " and ")
	if behind >= 0 {
		part += ", " + strconv.FormatInt(behind, 10) + " s behind"
	}
	return part + ")", r, true
}

func (l *myLogin) maria() bool { return strings.Contains(l.version, "MariaDB") }

// myGroup is what a member of a replication group knows of the group.
type myGroup struct {
	total, gone          int
	state, role, primary string
	denied               bool
}

// myGroupQuery gives one row in every case, of nulls where there is no group.
const myGroupQuery = "SELECT COUNT(*) AS m_total, SUM(MEMBER_STATE='UNREACHABLE') AS m_gone, " +
	"MAX(IF(MEMBER_ID=@@server_uuid,MEMBER_STATE,'')) AS m_state, MAX(IF(MEMBER_ID=@@server_uuid,MEMBER_ROLE,'')) AS m_role, " +
	"MAX(IF(MEMBER_ROLE='PRIMARY',CONCAT(MEMBER_HOST,':',MEMBER_PORT),'')) AS m_primary FROM performance_schema.replication_group_members"

// group asks for it once: MySQL before 8.0 and MariaDB have none.
func (l *myLogin) group() (myGroup, error) {
	if l.member != nil {
		return *l.member, nil
	}
	var g myGroup
	res, err := l.exec(myGroupQuery)
	if err != nil {
		return g, err
	}
	g.denied = res.code == 1142 || res.code == 1044
	if res.err == "" {
		g.total, _ = strconv.Atoi(res.value("m_total"))
		g.gone, _ = strconv.Atoi(res.value("m_gone"))
		g.state, g.role, g.primary = res.value("m_state"), res.value("m_role"), res.value("m_primary")
	}
	l.member = &g
	return g, nil
}

func myDropped(r Result) Result {
	return failKeep(r, ReasonAssertFailed, "the MySQL server has been dropped from its group: what it serves is no longer updated")
}

// groupReplica is the answer for a server that follows no other: a member
// of a group that is not its primary is a replica all the same.
func (l *myLogin) groupReplica(r Result) (string, Result, bool) {
	var g myGroup
	if !l.maria() {
		var err error
		if g, err = l.group(); err != nil {
			return "", protoFail(r, "role", err), false
		}
	}
	switch {
	case g.state == "ERROR":
		return "", myDropped(r), false
	case (g.state == "ONLINE" || g.state == "RECOVERING") && g.role == "SECONDARY":
		if g.primary == "" {
			return " (replica in its group)", r, true
		}
		return " (replica of " + g.primary + ", in its group)", r, true
	case g.denied:
		return "", failKeep(r, ReasonAssertFailed, "MySQL is not a replica; a member of a replication group is known by performance_schema.replication_group_members, which the account may not read"), false
	}
	return "", failKeep(r, ReasonAssertFailed, "MySQL is not a replica"), false
}

// myClusterWait is how long a server that has answered may take to say how
// its cluster is. One that says nothing has answered already.
const myClusterWait = time.Second

// cluster asks a member how the cluster around it is. A Galera node without
// the majority lets clients in, answers a ping and SELECT 1, and refuses
// every statement on a table; the primary of a replication group without it
// says that it takes writes, and every write waits without end.
func (l *myLogin) cluster(r Result) Result {
	end := time.Now().Add(myClusterWait)
	if l.ctx != nil {
		if dl, ok := l.ctx.Deadline(); ok && dl.Before(end) {
			end = dl
		}
	}
	_ = l.m.c.SetReadDeadline(end)
	show := func(what, name string) string {
		res, err := l.exec("SHOW GLOBAL " + what + " LIKE '" + name + "'")
		if err != nil {
			return ""
		}
		return res.value("Value")
	}
	if strings.EqualFold(show("VARIABLES", "wsrep_on"), "ON") {
		if strings.EqualFold(show("STATUS", "wsrep_ready"), "OFF") {
			state, _, _ := strings.Cut(show("STATUS", "wsrep_local_state_comment"), ":")
			return failKeep(r, ReasonAssertFailed, "the Galera node serves nothing: the cluster is %s, the node is %s", orUnknown(show("STATUS", "wsrep_cluster_status")), orUnknown(state))
		}
		return r
	}
	if l.maria() {
		return r
	}
	g, err := l.group()
	if err != nil || g.state == "" || g.state == "OFFLINE" {
		return r
	}
	left := g.total - g.gone
	switch {
	case g.state == "ERROR":
		return myDropped(r)
	case g.gone > 0 && left*2 <= g.total && g.role == "PRIMARY":
		return failKeep(r, ReasonAssertFailed, "the MySQL group has lost its majority (%d of %d members reachable): nothing can be written", left, g.total)
	case g.gone > 0 && left*2 <= g.total:
		r.Degraded = true
		r.Detail = oneLine(fmt.Sprintf("%s; the MySQL group has lost its majority (%d of %d members reachable), so nothing can be written", r.Detail, left, g.total))
	case g.state == "RECOVERING":
		r.Degraded = true
		r.Detail = oneLine(r.Detail + "; it is copying the data of its group")
	}
	return r
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// exec sends COM_QUERY and reads the answer: an error, an OK, or a result
// set of which only the first row is read.
func (l *myLogin) exec(sql string) (myResult, error) { return l.run(sql, false) }

// execAll reads the rows of the answer to their end, up to a limit.
func (l *myLogin) execAll(sql string) (myResult, error) { return l.run(sql, true) }

func (l *myLogin) run(sql string, all bool) (myResult, error) {
	var res myResult
	m := l.m
	m.seq = 0
	if err := m.write(append([]byte{0x03}, sql...)); err != nil {
		return res, err
	}
	p, err := m.read()
	if err != nil {
		return res, err
	}
	if len(p) == 0 {
		return res, errors.New("empty reply")
	}
	switch p[0] {
	case 0x00:
		res.ok = true
		return res, nil
	case 0xff:
		code, msg := myError(p)
		res.err, res.code = fmt.Sprintf("%s (%d)", msg, code), code
		return res, nil
	}
	cols, _, ok := myLenEnc(p)
	if !ok || cols == 0 || cols > 4096 {
		return res, errors.New("malformed result set")
	}
	for i := uint64(0); i < cols; i++ { // column definitions
		def, err := m.read()
		if err != nil {
			return res, err
		}
		if i < myMaxNames {
			res.names = append(res.names, myColumn(def))
		}
	}
	p, err = m.read() // EOF after the definitions
	if err != nil {
		return res, err
	}
	if len(p) == 0 || p[0] != 0xfe {
		return res, errors.New("malformed result set")
	}
	p, err = m.read() // the first row, or the closing EOF
	if err != nil {
		return res, err
	}
	switch {
	case len(p) > 0 && p[0] == 0xff:
		code, msg := myError(p)
		res.err, res.code = fmt.Sprintf("%s (%d)", msg, code), code
	case len(p) > 0 && p[0] == 0xfe && len(p) < 9: // no rows
	default:
		res.rows, res.row = 1, p
		if len(p) > 0 && p[0] == 0xfb {
			res.null = true
		} else if n, rest, ok := myLenEnc(p); ok && uint64(len(rest)) >= n {
			res.first = string(rest[:n])
		} else {
			return res, errors.New("malformed row")
		}
		// One more packet tells one row from several; the rest is not read
		// (the connection closes after the check), unless all are asked for.
		for size := len(p); ; {
			p, err = m.read()
			if err != nil {
				return res, err
			}
			if len(p) > 0 && p[0] == 0xfe && len(p) < 9 {
				break
			}
			res.rows++
			if !all {
				break
			}
			if size += len(p); res.rows > myMaxRows || size > myMaxBytes {
				return res, errors.New("too many rows")
			}
			res.more = append(res.more, p)
		}
	}
	return res, nil
}

// myLenEnc reads a length-encoded integer.
func myLenEnc(b []byte) (uint64, []byte, bool) {
	if len(b) == 0 {
		return 0, nil, false
	}
	switch c := b[0]; {
	case c < 0xfb:
		return uint64(c), b[1:], true
	case c == 0xfc && len(b) >= 3:
		return uint64(binary.LittleEndian.Uint16(b[1:])), b[3:], true
	case c == 0xfd && len(b) >= 4:
		return uint64(b[1]) | uint64(b[2])<<8 | uint64(b[3])<<16, b[4:], true
	case c == 0xfe && len(b) >= 9:
		return binary.LittleEndian.Uint64(b[1:]), b[9:], true
	}
	return 0, nil, false
}

// query runs the monitor's SELECT in a read-only session and judges the
// number it returns.
func (l *myLogin) query(part string, r Result) Result {
	defer l.quit()
	res, err := l.exec("SET SESSION TRANSACTION READ ONLY")
	if err != nil {
		return protoFail(r, "query", err)
	}
	if !res.ok {
		return failKeep(r, ReasonAssertFailed, "the session cannot be made read-only, so the query is not run: %s", res.err)
	}
	// The server stops the statement when the check gives up (MySQL:
	// max_execution_time in ms, MariaDB: max_statement_time in s). A server
	// with neither still runs it to the end: the check's own timeout holds.
	if ms := remainingMS(l.ctx); ms > 0 {
		if res, err := l.exec("SET SESSION max_execution_time=" + strconv.FormatInt(ms, 10)); err == nil && !res.ok {
			_, _ = l.exec("SET SESSION max_statement_time=" + strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64))
		}
	}
	res, err = l.exec(statement(l.o.str("query", "")))
	if err != nil {
		return protoFail(r, "query", err)
	}
	if res.err != "" && myNoData(res.code) {
		return noData(r, "the query cannot read its value: %s", res.err)
	}
	if res.err != "" {
		return failKeep(r, ReasonAssertFailed, "the query failed: %s", res.err)
	}
	r.Detail = oneLine("MySQL " + l.version + part)
	if r = queryNumber(r, l.o, res.first, res.null, res.rows); r.Vote == VoteOK {
		r = l.cluster(r)
	}
	return r
}

// moreAuth answers caching_sha2_password's extra round.
func (l *myLogin) moreAuth(p []byte, r Result) (Result, bool) {
	if len(p) < 2 {
		return failKeep(r, ReasonProtoError, "short auth data"), true
	}
	var err error
	switch {
	case p[1] == 0x03: // fast auth ok; the OK packet follows
	case p[1] == 0x04: // full auth: the password in clear over TLS, else RSA
		if l.secure {
			err = l.m.write(append([]byte(l.pass), 0))
		} else {
			err = l.m.write([]byte{0x02}) // ask for the public key
		}
	case p[1] == '-': // PEM public key
		return l.rsaPassword(p[1:], r)
	default:
		return failKeep(r, ReasonProtoError, "unexpected auth data"), true
	}
	if err != nil {
		return protoFail(r, "login", err), true
	}
	return r, false
}

// rsaPassword sends the password encrypted with the server's public key.
func (l *myLogin) rsaPassword(key []byte, r Result) (Result, bool) {
	block, _ := pem.Decode(key)
	if block == nil {
		return failKeep(r, ReasonProtoError, "bad server public key"), true
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	rk, ok := pub.(*rsa.PublicKey)
	if err != nil || !ok {
		return failKeep(r, ReasonProtoError, "bad server public key"), true
	}
	plain := append([]byte(l.pass), 0)
	for i := range plain {
		plain[i] ^= l.salt[i%len(l.salt)]
	}
	enc, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, rk, plain, nil) //nolint:gosec // MySQL's choice
	if err != nil {
		return failKeep(r, ReasonProtoError, "%v", err), true
	}
	if err := l.m.write(enc); err != nil {
		return protoFail(r, "login", err), true
	}
	return r, false
}
