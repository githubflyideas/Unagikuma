package probe

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
)

// postgresCheck sends a startup message and, with user= and password=,
// logs in (cleartext, md5 or SCRAM-SHA-256) and runs SELECT 1. Without
// credentials an authentication request or a login error already proves
// a PostgreSQL server is answering.
func postgresCheck(ctx context.Context, conn net.Conn, host string, o opts, r Result) Result {
	if o.on("ssl") {
		tc, res, ok := pgStartTLS(ctx, conn, host, o, r)
		if !ok {
			return res
		}
		conn, r = tc, res
	}
	l := &pgLogin{ctx: ctx, conn: conn, pass: o.str("password", ""), o: o}
	user := o.str("user", "")
	l.login = user != ""
	if !l.login {
		user = "unagikuma"
	}
	l.user = user
	db := o.str("database", user)
	var p []byte
	p = binary.BigEndian.AppendUint32(p, 196608) // protocol 3.0
	params := [][2]string{{"user", user}, {"database", db}, {"application_name", "unagikuma"}}
	for _, kv := range params {
		p = append(p, kv[0]...)
		p = append(p, 0)
		p = append(p, kv[1]...)
		p = append(p, 0)
	}
	p = append(p, 0)
	if _, err := conn.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(p)+4)), p...)); err != nil {
		return protoFail(r, "startup", err)
	}
	l.br = bufio.NewReader(conn)
	for {
		typ, body, err := pgRead(l.br)
		if err != nil {
			return protoFail(r, "PostgreSQL", err)
		}
		switch typ {
		case 'E':
			return l.refused(body, r)
		case 'R':
			if res, done := l.auth(body, r); done {
				return res
			}
		case 'S':
			if k, v, ok := strings.Cut(strings.TrimRight(string(body), "\x00"), "\x00"); ok && k == "server_version" {
				l.version = v
			}
		case 'Z':
			return l.selectOne(r)
		}
	}
}

// pgStartTLS asks the server for TLS and does the handshake.
func pgStartTLS(ctx context.Context, conn net.Conn, host string, o opts, r Result) (net.Conn, Result, bool) {
	req := make([]byte, 8)
	binary.BigEndian.PutUint32(req, 8)
	binary.BigEndian.PutUint32(req[4:], 80877103)
	if _, err := conn.Write(req); err != nil {
		return nil, protoFail(r, "SSL request", err), false
	}
	var b [1]byte
	if _, err := io.ReadFull(conn, b[:]); err != nil {
		return nil, protoFail(r, "SSL request", err), false
	}
	if b[0] != 'S' {
		return nil, failKeep(r, ReasonAssertFailed, "the server does not accept SSL"), false
	}
	tc := tls.Client(conn, &tls.Config{ServerName: o.str("servername", host), InsecureSkipVerify: o.on("insecure")}) //nolint:gosec // opt-in
	if err := tc.HandshakeContext(ctx); err != nil {
		return nil, failKeep(r, ReasonTLS, "TLS handshake failed: %v", rootErr(err)), false
	}
	cs := tc.ConnectionState()
	return tc, annotateTLS(r, &cs), true
}

// pgLogin follows the server's messages after the startup message.
type pgLogin struct {
	ctx        context.Context
	conn       net.Conn
	br         *bufio.Reader
	user, pass string
	login      bool // credentials were given
	scram      *scramClient
	version    string
	o          opts
}

func (l *pgLogin) send(typ byte, body []byte) error {
	m := append([]byte{typ}, binary.BigEndian.AppendUint32(nil, uint32(len(body)+4))...)
	_, err := l.conn.Write(append(m, body...))
	return err
}

// pgAnswers is the result without credentials: the server asked for them or
// refused, so it is PostgreSQL and it answers.
func pgAnswers(r Result) Result {
	r.Reason, r.Detail = ReasonProtoReject, "PostgreSQL answers (no credentials given; login not tried)"
	return r
}

func (l *pgLogin) refused(body []byte, r Result) Result {
	code, msg := pgError(body)
	if !l.login {
		return pgAnswers(r)
	}
	if strings.HasPrefix(code, "28") {
		return loginRefused(r, "PostgreSQL refused the login: %s", msg)
	}
	return failKeep(r, ReasonAssertFailed, "PostgreSQL: %s (%s)", msg, code)
}

// auth answers an authentication request; done says the check is over.
func (l *pgLogin) auth(body []byte, r Result) (Result, bool) {
	if len(body) < 4 {
		return failKeep(r, ReasonProtoError, "short authentication message"), true
	}
	code := binary.BigEndian.Uint32(body)
	if code != 0 && !l.login {
		return pgAnswers(r), true
	}
	var err error
	switch code {
	case 0: // AuthenticationOk
	case 3:
		err = l.send('p', append([]byte(l.pass), 0))
	case 5:
		if len(body) < 8 {
			return failKeep(r, ReasonProtoError, "short md5 salt"), true
		}
		inner := md5.Sum([]byte(l.pass + l.user))
		outer := md5.Sum(append([]byte(hex.EncodeToString(inner[:])), body[4:8]...))
		err = l.send('p', append([]byte("md5"+hex.EncodeToString(outer[:])), 0))
	case 10, 11, 12:
		return l.sasl(code, body[4:], r)
	default:
		return failKeep(r, ReasonAuthError, "unsupported authentication method %d", code), true
	}
	if err != nil {
		return protoFail(r, "login", err), true
	}
	return r, false
}

// sasl runs the SCRAM-SHA-256 exchange.
func (l *pgLogin) sasl(code uint32, data []byte, r Result) (Result, bool) {
	var err error
	switch code {
	case 10:
		if !strings.Contains(string(data), "SCRAM-SHA-256\x00") {
			return failKeep(r, ReasonAuthError, "the server offers no supported SASL mechanism"), true
		}
		l.scram = newSCRAM(sha256.New, "", l.pass)
		first := l.scram.clientFirst()
		m := append([]byte("SCRAM-SHA-256"), 0)
		m = binary.BigEndian.AppendUint32(m, uint32(len(first)))
		err = l.send('p', append(m, first...))
	case 11:
		if l.scram == nil {
			return failKeep(r, ReasonProtoError, "unexpected SASL continue"), true
		}
		final, e := l.scram.clientFinal(string(data))
		if e != nil {
			return failKeep(r, ReasonProtoError, "SCRAM: %v", e), true
		}
		err = l.send('p', []byte(final))
	case 12:
		if l.scram == nil || !l.scram.verify(string(data)) {
			return failKeep(r, ReasonAuthError, "the server's SCRAM signature does not match"), true
		}
	}
	if err != nil {
		return protoFail(r, "login", err), true
	}
	return r, false
}

// selectOne proves the database answers a query once it is ready for one.
func (l *pgLogin) selectOne(r Result) Result {
	defer func() { _ = l.send('X', nil) }()
	name := "PostgreSQL"
	if l.version != "" {
		name += " " + l.version
	}
	if want := strings.ToLower(l.o.str("role", "")); want != "" {
		role, res, ok := l.role(want, r)
		if !ok {
			return res
		}
		name += " (" + role + ")"
	}
	var a pgAnswer
	var err error
	custom := l.o.has("query")
	if custom {
		var refused string
		if a, refused, err = l.read(statement(l.o.str("query", ""))); refused != "" {
			return noData(r, "the session cannot be made read-only, so the query is not run: %s", refused)
		}
	} else {
		a, err = l.ask("SELECT 1")
	}
	switch {
	case err != nil:
		return protoFail(r, "query", err)
	case a.code != "" && custom && pgNoData(a.code):
		return noData(r, "the query cannot read its value: %s", a.msg)
	case a.code != "" && custom:
		return failKeep(r, ReasonAssertFailed, "the query failed: %s", a.msg)
	case a.code != "":
		return failKeep(r, ReasonAssertFailed, "SELECT 1 failed: %s", a.msg)
	case custom:
		r.Detail = name
		return queryNumber(r, l.o, a.first, a.null, a.rows)
	}
	r.Detail = name + ": login and SELECT 1 ok"
	if name == "PostgreSQL" {
		r.Detail = "PostgreSQL login and SELECT 1 ok"
	}
	return r
}

// pgAnswer is what a statement answered: the first column of its first
// row, or an error.
type pgAnswer struct {
	first     string
	null      bool
	rows      int
	code, msg string
}

// read runs the monitor's statement in a transaction that cannot write,
// whatever the statement does, and that the server ends when the check gives
// up: a slow query must not pile up one more run each interval. Both hold
// for the transaction alone. A pooler such as PgBouncer refuses them among
// the start parameters, and would hand a session's settings on to the next
// client. refused is why there is no such transaction; the statement did
// not run then.
func (l *pgLogin) read(query string) (a pgAnswer, refused string, err error) {
	begin := func() (pgAnswer, error) { return l.ask("BEGIN TRANSACTION READ ONLY") }
	if a, err = begin(); err != nil || a.code != "" {
		return a, a.msg, err
	}
	if ms := remainingMS(l.ctx); ms > 0 {
		if a, err = l.ask("SET LOCAL statement_timeout=" + strconv.FormatInt(ms, 10)); err != nil {
			return a, "", err
		}
		if a.code != "" { // not known here: once more without it, the check's own timeout holds
			if _, err = l.ask("ROLLBACK"); err != nil {
				return a, "", err
			}
			if a, err = begin(); err != nil || a.code != "" {
				return a, a.msg, err
			}
		}
	}
	if a, err = l.ask(query); err == nil {
		_, _ = l.ask("ROLLBACK") // a pooler ends the server's connection otherwise
	}
	return a, "", err
}

// ask runs one statement and reads its answer to the end.
func (l *pgLogin) ask(query string) (pgAnswer, error) {
	var a pgAnswer
	if err := l.send('Q', append([]byte(query), 0)); err != nil {
		return a, err
	}
	for {
		typ, body, err := pgRead(l.br)
		if err != nil {
			if a.code != "" {
				// The server ended the connection after an error; what it said
				// is the answer all the same.
				return a, nil
			}
			return a, err
		}
		switch typ {
		case 'E':
			if a.code, a.msg = pgError(body); a.code == "" {
				a.code = "XX000"
			}
		case 'D':
			if a.rows == 0 {
				a.first, a.null = pgFirstColumn(body)
			}
			a.rows++
		case 'Z':
			return a, nil
		}
	}
}

// sqlRoles are the parts of a replicated database server, as role= names
// them.
var sqlRoles = []string{"primary", "replica"}

// pgRole says which part the server has and, for a replica, whether the
// changes of its primary arrive: by streaming, or "archive" where they
// never came that way since it started (it restores WAL files, or keeps no
// count of them).
const pgRole = "SELECT CASE WHEN NOT pg_is_in_recovery() THEN 'primary' WHEN EXISTS (SELECT 1 FROM pg_stat_wal_receiver) THEN 'replica' " +
	"WHEN pg_last_wal_receive_lsn() IS NULL THEN 'archive' ELSE 'cut off' END"

// role compares the server's part with the one it must have.
func (l *pgLogin) role(want string, r Result) (string, Result, bool) {
	a, err := l.ask(pgRole)
	if err == nil && a.code != "" {
		// A service built on PostgreSQL that replicates in its own way does
		// not know how it is fed, but knows its part.
		a, err = l.ask("SELECT CASE WHEN pg_is_in_recovery() THEN 'archive' ELSE 'primary' END")
	}
	if err != nil {
		return "", protoFail(r, "role", err), false
	}
	if a.code != "" {
		return "", failKeep(r, ReasonAssertFailed, "the server does not say whether it is a primary: %s", a.msg), false
	}
	got := a.first
	if got != "primary" {
		got = "replica"
	}
	if got != want {
		return "", failKeep(r, ReasonAssertFailed, "PostgreSQL role is %s, expected %s", got, want), false
	}
	if a.first == "cut off" {
		return "", failKeep(r, ReasonAssertFailed, "the PostgreSQL replica receives nothing from its primary: what it serves is no longer updated"), false
	}
	return got, r, true
}

// pgFirstColumn reads the first column of a DataRow (text format).
func pgFirstColumn(b []byte) (text string, null bool) {
	if len(b) < 6 || binary.BigEndian.Uint16(b) == 0 {
		return "", true
	}
	n := int32(binary.BigEndian.Uint32(b[2:]))
	if n < 0 {
		return "", true
	}
	if int(n) > len(b)-6 {
		return "", true
	}
	return string(b[6 : 6+int(n)]), false
}

func pgRead(br *bufio.Reader) (byte, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(br, h[:]); err != nil {
		return 0, nil, err
	}
	n := int(binary.BigEndian.Uint32(h[1:])) - 4
	if n < 0 || n > 1<<20 {
		return 0, nil, errors.New("malformed message")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(br, b)
	return h[0], b, err
}

// pgError reads the SQLSTATE and message of an ErrorResponse.
func pgError(b []byte) (code, msg string) {
	for _, f := range strings.Split(string(b), "\x00") {
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case 'C':
			code = f[1:]
		case 'M':
			msg = f[1:]
		}
	}
	return code, msg
}
