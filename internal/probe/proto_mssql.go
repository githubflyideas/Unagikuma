package probe

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"strings"
	"time"
	"unicode/utf16"
)

// SQL Server, over TDS 7.4 (MS-TDS). Without credentials the check ends at
// the pre-login, which every server answers. With user= it signs in and
// runs SELECT 1, or the monitor's query=. The login and everything after it
// is encrypted; ssl=yes also verifies the server's certificate, which most
// servers sign themselves.

const (
	tdsBatch, tdsReply, tdsLogin, tdsAttention, tdsPrelogin = 0x01, 0x04, 0x10, 0x06, 0x12

	tdsMaxReply   = 1 << 20
	tdsMaxColumns = 1024
	tdsPacket     = 4096
)

// mssqlPrelogin sends the pre-login with the encryption asked for, and
// returns the server's version text and what it says about encryption.
func mssqlPrelogin(conn net.Conn, encrypt byte, r Result) (version string, enc byte, res Result, ok bool) {
	// Options: VERSION, ENCRYPTION, INSTOPT, THREADID, MARS.
	type opt struct {
		token byte
		data  []byte
	}
	list := []opt{{0, []byte{0x10, 0, 0, 0, 0, 0}}, {1, []byte{encrypt}}, {2, []byte{0}}, {3, []byte{0, 0, 0, 0}}, {4, []byte{0}}}
	hdrLen := len(list)*5 + 1
	var head, data []byte
	for _, op := range list {
		head = append(head, op.token)
		head = binary.BigEndian.AppendUint16(head, uint16(hdrLen+len(data)))
		head = binary.BigEndian.AppendUint16(head, uint16(len(op.data)))
		data = append(data, op.data...)
	}
	head = append(head, 0xff)
	pl := append(head, data...)
	pkt := []byte{tdsPrelogin, 0x01, 0, 0, 0, 0, 1, 0}
	binary.BigEndian.PutUint16(pkt[2:], uint16(8+len(pl)))
	if _, err := conn.Write(append(pkt, pl...)); err != nil {
		return "", 0, protoFail(r, "pre-login", err), false
	}
	h := make([]byte, 8)
	if _, err := io.ReadFull(conn, h); err != nil {
		return "", 0, protoFail(r, "pre-login", err), false
	}
	n := int(binary.BigEndian.Uint16(h[2:]))
	if h[0] != tdsReply || n < 8+6 || n > 4096 {
		return "", 0, failKeep(r, ReasonProtoError, "not a SQL Server: the reply to pre-login is %x", h), false
	}
	body := make([]byte, n-8)
	if _, err := io.ReadFull(conn, body); err != nil {
		return "", 0, protoFail(r, "pre-login", err), false
	}
	enc = 0xff // not said
	for i := 0; i+5 <= len(body) && body[i] != 0xff; i += 5 {
		off, l := int(binary.BigEndian.Uint16(body[i+1:])), int(binary.BigEndian.Uint16(body[i+3:]))
		if off+l > len(body) {
			continue
		}
		v := body[off : off+l]
		switch {
		case body[i] == 0 && l >= 4 && version == "": // major.minor.build
			version = fmt.Sprintf("SQL Server %d.%d.%d", v[0], v[1], binary.BigEndian.Uint16(v[2:]))
		case body[i] == 1 && l >= 1:
			enc = v[0]
		}
	}
	return version, enc, r, true
}

func mssqlCheck(ctx context.Context, conn net.Conn, host string, o opts, r Result) Result {
	encrypt := byte(0)
	if o.has("user") {
		encrypt = 1
	}
	version, enc, res, ok := mssqlPrelogin(conn, encrypt, r)
	if !ok {
		return res
	}
	r.Detail = "SQL Server pre-login answered"
	if version != "" {
		r.Detail = version
	}
	if !o.has("user") {
		return r
	}
	c := &tdsConn{conn: conn}
	if !o.on("tls") { // tls=yes: the whole connection is encrypted already (TDS 8)
		if enc != 1 && enc != 3 {
			return failKeep(r, ReasonAssertFailed, "the SQL Server does not offer encryption: the password is not sent")
		}
		tc := tls.Client(&tdsHandshake{Conn: conn}, &tls.Config{ServerName: o.str("servername", host), InsecureSkipVerify: !o.on("ssl") || o.on("insecure"), //nolint:gosec // servers sign their own certificate; ssl=yes verifies
			MaxVersion: tls.VersionTLS12, DynamicRecordSizingDisabled: true}) // TDS 7 cannot carry the messages TLS 1.3 sends after the handshake
		if err := tc.HandshakeContext(ctx); err != nil {
			return failKeep(r, ReasonTLS, "TLS handshake failed: %v", rootErr(err))
		}
		tc.NetConn().(*tdsHandshake).done = true
		if o.on("ssl") {
			cs := tc.ConnectionState()
			r = annotateTLS(r, &cs)
		}
		c.conn = tc
	}
	if err := c.send(tdsLogin, tdsLoginPacket(o, host)); err != nil {
		return protoFail(r, "login", err)
	}
	a, err := c.answer()
	if err != nil {
		return protoFail(r, "login", err)
	}
	if a.code != 0 || !a.loggedIn {
		return mssqlRefused(a, r)
	}
	if a.routed != "" {
		return failKeep(r, ReasonAssertFailed, "the SQL Server sends clients on to %s: monitor that address", oneLine(a.routed))
	}
	if version != "" {
		version = strings.TrimPrefix(version, "SQL Server ") + ": "
	}
	query, custom := "SELECT 1", o.has("query")
	if custom {
		query = statement(o.str("query", ""))
	}
	// The server gives up on a lock when the check would, and never sends
	// more than the two rows it takes to see that there is more than one.
	batch := "SET ROWCOUNT 2; "
	if ms := remainingMS(ctx); ms > 0 {
		batch = fmt.Sprintf("SET LOCK_TIMEOUT %d; ", ms) + batch
	}
	if err := c.send(tdsBatch, append(tdsHeaders(), utf16le(batch+query)...)); err != nil {
		return protoFail(r, "query", err)
	}
	a, err = c.answer()
	if err != nil {
		c.cancel()
		return protoFail(r, "query", err)
	}
	switch {
	case a.code != 0 && custom && msNoData(a.code):
		return noData(r, "the query cannot read its value: %s", a.message)
	case a.code != 0 && custom:
		return failKeep(r, ReasonAssertFailed, "the query failed: %s (%d)", a.message, a.code)
	case a.code != 0:
		return failKeep(r, ReasonAssertFailed, "SELECT 1 failed: %s (%d)", a.message, a.code)
	case custom:
		r.Detail = "SQL Server " + strings.TrimSuffix(version, ": ")
		return queryNumber(r, o, a.first, a.null, a.rows)
	case a.rows != 1 || a.first != "1":
		return failKeep(r, ReasonProtoError, "SELECT 1 did not answer 1")
	}
	r.Detail = "SQL Server " + version + "login and SELECT 1 ok"
	return r
}

// mssqlRefused says why a login was not accepted.
func mssqlRefused(a tdsAnswer, r Result) Result {
	switch a.code {
	case 0:
		return failKeep(r, ReasonAuthError, "the SQL Server did not accept the login")
	case 18452, 18456, 18486, 18487, 18488: // untrusted domain, wrong password, locked out, expired, must change
		return failKeep(r, ReasonAuthError, "SQL Server refused the login: %s", a.message)
	}
	return failKeep(r, ReasonAssertFailed, "SQL Server: %s (%d)", a.message, a.code)
}

// msNoData is pgNoData for SQL Server error numbers.
func msNoData(code int) bool {
	switch code {
	case 229, 230, 262, 297, 300, 916, // may not select from a table, a column; server or database permission denied; no access to the database
		207, 208, 195, 4121, 2812, // no such column, table, function, procedure
		8134: // division by zero
		return true
	}
	return false
}

// tdsHandshake carries the TLS handshake inside pre-login packets, as TDS 7
// wants it; once it is done the records go over the connection as they are.
type tdsHandshake struct {
	net.Conn
	done bool
	left int // bytes of the current packet still to be read
}

func (t *tdsHandshake) Write(b []byte) (int, error) {
	if t.done {
		return t.Conn.Write(b)
	}
	sent := 0
	for len(b) > 0 {
		n := min(len(b), tdsPacket-8)
		h := []byte{tdsPrelogin, 0, 0, 0, 0, 0, 1, 0}
		if n == len(b) {
			h[1] = 1
		}
		binary.BigEndian.PutUint16(h[2:], uint16(n+8))
		if _, err := t.Conn.Write(append(h, b[:n]...)); err != nil {
			return sent, err
		}
		sent, b = sent+n, b[n:]
	}
	return sent, nil
}

func (t *tdsHandshake) Read(b []byte) (int, error) {
	if t.done {
		return t.Conn.Read(b)
	}
	for t.left == 0 {
		var h [8]byte
		if _, err := io.ReadFull(t.Conn, h[:]); err != nil {
			return 0, err
		}
		n := int(binary.BigEndian.Uint16(h[2:])) - 8
		if (h[0] != tdsPrelogin && h[0] != tdsReply) || n < 0 {
			return 0, errors.New("the server did not go on with the handshake")
		}
		t.left = n
	}
	n, err := t.Conn.Read(b[:min(len(b), t.left)])
	t.left -= n
	return n, err
}

type tdsConn struct{ conn net.Conn }

// send writes one message in packets of the size every server takes.
func (c *tdsConn) send(typ byte, b []byte) error {
	id := byte(1)
	for first := true; first || len(b) > 0; first = false {
		n := min(len(b), tdsPacket-8)
		h := []byte{typ, 0, 0, 0, 0, 0, id, 0}
		if n == len(b) {
			h[1] = 1 // the end of the message
		}
		binary.BigEndian.PutUint16(h[2:], uint16(n+8))
		if _, err := c.conn.Write(append(h, b[:n]...)); err != nil {
			return err
		}
		b = b[n:]
		id++
	}
	return nil
}

// cancel tells the server to stop the statement: a check that gave up must
// not leave a query running. The time for it is short.
func (c *tdsConn) cancel() {
	_ = c.conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	_ = c.send(tdsAttention, nil)
}

// message reads one message of the server, whole.
func (c *tdsConn) message() ([]byte, error) {
	var out []byte
	for {
		var h [8]byte
		if _, err := io.ReadFull(c.conn, h[:]); err != nil {
			return nil, err
		}
		n := int(binary.BigEndian.Uint16(h[2:])) - 8
		if h[0] != tdsReply || n < 0 {
			return nil, errors.New("the reply is not a TDS message")
		}
		if len(out)+n > tdsMaxReply {
			return nil, errors.New("the reply is too large")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(c.conn, b); err != nil {
			return nil, err
		}
		out = append(out, b...)
		if h[1]&1 != 0 {
			return out, nil
		}
	}
}

func utf16le(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 0, len(u)*2)
	for _, c := range u {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	return b
}

func fromUTF16(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	return string(utf16.Decode(u))
}

// tdsHeaders are the headers of a batch: no transaction, one request.
func tdsHeaders() []byte {
	b := binary.LittleEndian.AppendUint32(nil, 22)
	b = binary.LittleEndian.AppendUint32(b, 18)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint64(b, 0)
	return binary.LittleEndian.AppendUint32(b, 1)
}

// tdsLoginPacket is the LOGIN7 message.
func tdsLoginPacket(o opts, host string) []byte {
	const fixed = 94
	pass := utf16le(o.str("password", ""))
	for i, c := range pass { // hides it from a glance, no more: the connection is encrypted
		pass[i] = (c<<4 | c>>4) ^ 0xa5
	}
	// In the order of the packet: host name, user, password, application,
	// server, extension, library, language, database.
	fields := [][]byte{utf16le("unagikuma"), utf16le(o.str("user", "")), pass, utf16le("unagikuma"), utf16le(host), nil, utf16le("unagikuma"), nil, utf16le(o.str("database", ""))}
	b := make([]byte, fixed)
	binary.LittleEndian.PutUint32(b[4:], 0x74000004) // TDS 7.4
	binary.LittleEndian.PutUint32(b[8:], tdsPacket)
	b[24] = 0xe0 // a database that cannot be opened is an error, not a notice
	b[25] = 0x03 // the same for the language; ODBC defaults
	binary.LittleEndian.PutUint32(b[32:], 0x0409)
	var data []byte
	pos := 36
	for _, f := range fields {
		binary.LittleEndian.PutUint16(b[pos:], uint16(fixed+len(data)))
		binary.LittleEndian.PutUint16(b[pos+2:], uint16(len(f)/2))
		data = append(data, f...)
		pos += 4
	}
	pos += 6      // the client's hardware address
	for range 3 { // SSPI, a file to attach, a new password
		binary.LittleEndian.PutUint16(b[pos:], uint16(fixed+len(data)))
		pos += 4
	}
	b = append(b, data...)
	binary.LittleEndian.PutUint32(b, uint32(len(b)))
	return b
}

// tdsAnswer is what a message of the server says.
type tdsAnswer struct {
	loggedIn bool
	routed   string // the server names another to go to
	code     int    // the first error
	message  string
	first    string // the first column of the first row
	null     bool
	rows     int
}

func (c *tdsConn) answer() (tdsAnswer, error) {
	b, err := c.message()
	if err != nil {
		return tdsAnswer{}, err
	}
	return tdsParse(b)
}

// tdsReader reads a token stream; the first fault sticks.
type tdsReader struct {
	b   []byte
	err error
}

func (t *tdsReader) take(n int) []byte {
	if t.err != nil {
		return nil
	}
	if n < 0 || n > len(t.b) {
		t.err = errors.New("the reply ends in the middle of a field")
		return nil
	}
	out := t.b[:n]
	t.b = t.b[n:]
	return out
}
func (t *tdsReader) u8() int {
	if b := t.take(1); b != nil {
		return int(b[0])
	}
	return 0
}
func (t *tdsReader) u16() int {
	if b := t.take(2); b != nil {
		return int(binary.LittleEndian.Uint16(b))
	}
	return 0
}
func (t *tdsReader) u32() uint32 {
	if b := t.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func tdsParse(b []byte) (tdsAnswer, error) {
	t := &tdsReader{b: b}
	var a tdsAnswer
	var cols []tdsColumn
	for len(t.b) > 0 && t.err == nil {
		switch token := t.u8(); token {
		case 0xaa, 0xab: // an error, or a notice
			p := &tdsReader{b: t.take(t.u16())}
			code := int(p.u32())
			p.take(2) // state, class
			msg := fromUTF16(p.take(2 * p.u16()))
			if token == 0xaa && a.code == 0 && t.err == nil {
				a.code, a.message = max(code, 1), msg
			}
		case 0xad: // the login is accepted
			t.take(t.u16())
			a.loggedIn = true
		case 0xe3: // the environment changed
			p := &tdsReader{b: t.take(t.u16())}
			if p.u8() == 20 { // go to another server: length, protocol, port, name
				p.take(3)
				port := p.u16()
				a.routed = net.JoinHostPort(fromUTF16(p.take(2*p.u16())), fmt.Sprint(port))
			}
		case 0xfd, 0xfe, 0xff: // done
			t.take(12)
		case 0x79: // a return status
			t.take(4)
		case 0xa9, 0xa4, 0xa5, 0xed: // the order of columns, table names, column info, SSPI
			t.take(t.u16())
		case 0xae: // feature acknowledgements
			for t.err == nil {
				if t.u8() == 0xff {
					break
				}
				t.take(int(min(t.u32(), tdsMaxReply+1)))
			}
		case 0x81:
			cols = t.columns()
		case 0xd1, 0xd2: // a row; one that names its NULL columns first
			var nulls []byte
			if token == 0xd2 {
				nulls = t.take((len(cols) + 7) / 8)
			}
			if len(cols) == 0 && t.err == nil {
				return a, errors.New("a row without columns")
			}
			for i, c := range cols {
				null := nulls != nil && nulls[i/8]&(1<<(i%8)) != 0
				text := ""
				if !null {
					text, null = t.value(c)
				}
				if t.err != nil {
					break
				}
				if i == 0 && a.rows == 0 {
					a.first, a.null = text, null
				}
			}
			// The batch asks for two rows at most; a server that sends on is
			// not worth reading (a row of empty columns costs it one byte).
			if a.rows++; a.rows > 100 {
				return a, errors.New("the reply has more rows than were asked for")
			}
		default:
			if t.err == nil {
				return a, fmt.Errorf("the reply holds an unknown token 0x%02x", token)
			}
		}
	}
	return a, t.err
}

type tdsColumn struct {
	typ   byte
	size  int
	scale int
}

// columns reads what the columns of the rows are.
func (t *tdsReader) columns() []tdsColumn {
	n := t.u16()
	if n == 0xffff {
		return nil
	}
	if n > tdsMaxColumns {
		t.err = errors.New("the reply has too many columns")
		return nil
	}
	out := make([]tdsColumn, 0, n)
	for range n {
		t.take(6) // user type, flags
		c := tdsColumn{typ: byte(t.u8())}
		switch c.typ {
		case 0x1f, 0x30, 0x32, 0x34, 0x38, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x7a, 0x7f: // of a fixed length
		case 0x28: // date
		case 0x29, 0x2a, 0x2b: // time, datetime2, datetimeoffset
			c.scale = t.u8()
		case 0x24, 0x26, 0x68, 0x6d, 0x6e, 0x6f:
			c.size = t.u8()
		case 0x6a, 0x6c: // decimal, numeric
			c.size = t.u8()
			t.u8()
			c.scale = t.u8()
		case 0xa5, 0xad: // binary
			c.size = t.u16()
		case 0xa7, 0xaf, 0xe7, 0xef: // text, with its collation
			c.size = t.u16()
			t.take(5)
		case 0x62: // sql_variant
			c.size = int(t.u32())
		case 0x22, 0x23, 0x63: // image, text, ntext: a table name follows
			c.size = int(t.u32())
			if c.typ != 0x22 {
				t.take(5)
			}
			for range t.u8() {
				t.take(2 * t.u16())
			}
		case 0xf1: // xml
			if t.u8() != 0 {
				t.take(2 * t.u8())
				t.take(2 * t.u8())
				t.take(2 * t.u16())
			}
			c.size = 0xffff
		default:
			if t.err == nil {
				t.err = fmt.Errorf("the query returns a column type the check does not read (0x%02x)", c.typ)
			}
		}
		t.take(2 * t.u8()) // the name
		if t.err != nil {
			return nil
		}
		out = append(out, c)
	}
	return out
}

// value reads one column of a row as text.
func (t *tdsReader) value(c tdsColumn) (text string, null bool) {
	var b []byte
	switch c.typ {
	case 0x1f:
		return "", true
	case 0x30, 0x32:
		b = t.take(1)
	case 0x34:
		b = t.take(2)
	case 0x38, 0x3a, 0x3b, 0x7a:
		b = t.take(4)
	case 0x3c, 0x3d, 0x3e, 0x7f:
		b = t.take(8)
	case 0x62, 0x22, 0x23, 0x63:
		if c.typ != 0x62 { // a pointer and a timestamp come first
			n := t.u8()
			if n == 0 {
				return "", true
			}
			t.take(n + 8)
		}
		n := t.u32()
		if n == 0 && c.typ == 0x62 {
			return "", true
		}
		if n > tdsMaxReply {
			t.take(-1)
			return "", true
		}
		b = t.take(int(n))
		if c.typ == 0x63 {
			return fromUTF16(b), false
		}
		return string(b), false
	case 0xa5, 0xad, 0xa7, 0xaf, 0xe7, 0xef, 0xf1:
		if c.size == 0xffff {
			b, null = t.chunks()
		} else if n := t.u16(); n == 0xffff {
			null = true
		} else {
			b = t.take(n)
		}
		switch {
		case null || t.err != nil:
			return "", true
		case c.typ == 0xe7 || c.typ == 0xef || c.typ == 0xf1:
			return fromUTF16(b), false
		case c.typ == 0xa5 || c.typ == 0xad:
			return "0x" + hex.EncodeToString(b[:min(len(b), 32)]), false
		}
		return string(b), false
	default: // a byte says how long it is; 0 is NULL
		n := t.u8()
		if n == 0 {
			return "", true
		}
		b = t.take(n)
	}
	if t.err != nil {
		return "", true
	}
	return tdsText(c, b), false
}

// chunks reads a value sent in parts (the types of unlimited length).
func (t *tdsReader) chunks() (b []byte, null bool) {
	size := t.take(8)
	if size == nil {
		return nil, true
	}
	if binary.LittleEndian.Uint64(size) == math.MaxUint64 {
		return nil, true
	}
	for t.err == nil {
		n := t.u32()
		if n == 0 {
			return b, false
		}
		b = append(b, t.take(int(min(n, tdsMaxReply+1)))...)
	}
	return nil, true
}

// tdsText writes a number as SQL would; dates and the like, which no rule
// can judge, as their bytes.
func tdsText(c tdsColumn, b []byte) string {
	switch c.typ {
	case 0x30, 0x34, 0x38, 0x7f, 0x26: // whole numbers; the one byte of a tinyint has no sign
		switch len(b) {
		case 1:
			return fmt.Sprint(b[0])
		case 2:
			return fmt.Sprint(int16(binary.LittleEndian.Uint16(b)))
		case 4:
			return fmt.Sprint(int32(binary.LittleEndian.Uint32(b)))
		case 8:
			return fmt.Sprint(int64(binary.LittleEndian.Uint64(b)))
		}
	case 0x32, 0x68: // bit
		return fmt.Sprint(b[0])
	case 0x3b, 0x3e, 0x6d:
		switch len(b) {
		case 4:
			return number(float64(math.Float32frombits(binary.LittleEndian.Uint32(b))))
		case 8:
			return number(math.Float64frombits(binary.LittleEndian.Uint64(b)))
		}
	case 0x3c, 0x7a, 0x6e: // money, in ten-thousandths
		switch len(b) {
		case 4:
			return decimalText(big.NewInt(int64(int32(binary.LittleEndian.Uint32(b)))), 4)
		case 8:
			v := int64(binary.LittleEndian.Uint32(b))<<32 | int64(binary.LittleEndian.Uint32(b[4:]))
			return decimalText(big.NewInt(v), 4)
		}
	case 0x6a, 0x6c: // decimal: a sign, then the digits as one whole number
		le := b[1:]
		be := make([]byte, len(le))
		for i, x := range le {
			be[len(le)-1-i] = x
		}
		v := new(big.Int).SetBytes(be)
		if b[0] == 0 {
			v.Neg(v)
		}
		return decimalText(v, c.scale)
	}
	return "0x" + hex.EncodeToString(b)
}

// decimalText writes v with its last scale digits behind the point.
func decimalText(v *big.Int, scale int) string {
	s := new(big.Int).Abs(v).String()
	if scale > 0 && scale <= 64 {
		if len(s) <= scale {
			s = strings.Repeat("0", scale-len(s)+1) + s
		}
		s = s[:len(s)-scale] + "." + s[len(s)-scale:]
	}
	if v.Sign() < 0 {
		s = "-" + s
	}
	return s
}
