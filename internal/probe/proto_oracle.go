package probe

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5" //nolint:gosec // the key exchange of the 11g password verifier
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // the 11g password verifier
	"crypto/sha512"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/clip"
)

// Oracle, over TNS and, once the listener has let the connection through,
// the TTC calls every client makes. Without credentials the check ends when
// the listener accepts the service. With user= it signs in (the 11g and 12c
// password verifiers; the password itself is never sent in the clear), opens
// a read-only transaction and runs SELECT 1 FROM DUAL, or the monitor's
// query=. It speaks for itself: no Oracle client is needed.

const (
	tnsConnect, tnsAccept, tnsRefuse, tnsRedirect, tnsData, tnsResend, tnsMarker, tnsControl = 1, 2, 4, 5, 6, 11, 12, 14

	ttcProtocol, ttcTypes, ttcCall, ttcError, ttcRowHeader, ttcRow, ttcParams, ttcStatus = 1, 2, 3, 4, 6, 7, 8, 9
	ttcWarning, ttcDescribe, ttcBits, ttcPiggyback                                       = 15, 16, 21, 23

	oraLogin1, oraLogin2, oraExecute, oraLogoff = 118, 115, 94, 9

	oraSDU            = 8192    // what the check asks for; the server never sends a larger packet
	oraMaxPacket      = 32767   // what it takes all the same
	oraMaxReply       = 1 << 20 // one reply of the server, of all its packets
	oraMaxDescription = 4096    // what a listener may have the check send to a node
	oraMaxPackets     = 512     // packets of one reply: a stream of empty ones ends too
	oraMaxColumns     = 1000
	oraMaxRounds      = 100000 // rounds of the password hash a server may ask for (4096 is usual)

	oraField  = 12 // the version of the messages the check speaks: 19c, which every later server takes
	oraOldest = 6  // 11.2
)

// tnsConnectPacket asks the listener for a service.
func tnsConnectPacket(service string) []byte {
	return tnsConnectWith("(DESCRIPTION=(CONNECT_DATA=(SERVICE_NAME=" + service + ")(SERVER=DEDICATED)(CID=(PROGRAM=unagikuma)(HOST=unagikuma)(USER=unagikuma))))")
}

// tnsConnectWith asks with the description a listener gave.
func tnsConnectWith(cd string) []byte {
	const offset = 74
	b := make([]byte, offset, offset+len(cd))
	binary.BigEndian.PutUint16(b[8:], 319)     // version
	binary.BigEndian.PutUint16(b[10:], 300)    // the oldest that will do
	binary.BigEndian.PutUint16(b[12:], 1)      // no special service options
	binary.BigEndian.PutUint16(b[14:], oraSDU) // the size of a packet
	binary.BigEndian.PutUint16(b[16:], oraSDU) // and of what carries it
	binary.BigEndian.PutUint16(b[18:], 0x4f98) // protocol characteristics
	binary.BigEndian.PutUint16(b[22:], 1)      // byte order
	binary.BigEndian.PutUint16(b[24:], uint16(len(cd)))
	binary.BigEndian.PutUint16(b[26:], offset)
	b[32], b[33] = 4, 4 // no native network encryption
	binary.BigEndian.PutUint32(b[58:], oraSDU)
	binary.BigEndian.PutUint32(b[62:], oraSDU)
	b = append(b, cd...)
	binary.BigEndian.PutUint16(b, uint16(len(b)))
	b[4] = tnsConnect
	return b
}

// oraMaxHops is how often a listener may send the check on: the address of
// a cluster to a node, and that node to one of its processes.
const oraMaxHops = 2

func oracleCheck(ctx context.Context, conn net.Conn, host string, o opts, r Result) Result {
	c := &oraConn{conn: conn}
	var body []byte
	var typ byte
	pkt := tnsConnectPacket(o.str("service", "ORCL"))
	for hop := 0; ; hop++ {
		var res Result
		var ok bool
		if typ, body, res, ok = c.ask(ctx, pkt, host, o, r); !ok {
			return res
		}
		if typ != tnsRedirect {
			break
		}
		if len(body) <= 2 { // the address comes in a packet of its own
			var err error
			if _, body, err = c.packet(); err != nil {
				return protoFail(r, "TNS reply", err)
			}
		}
		// Before the address stands its length, after it, behind a zero, what
		// to ask the node for.
		where, connect, _ := strings.Cut(string(body[max(0, bytes.IndexByte(body, '(')):]), "\x00")
		to := tnsValue(where, "HOST")
		if port := tnsValue(where, "PORT"); to != "" && port != "" {
			to = net.JoinHostPort(to, port)
		}
		if to == "" {
			to = "another address"
		}
		if !inCluster(o, host, to) {
			r.Detail = oneLine("Oracle listener answered: it sends clients on to " + to)
			if o.has("user") {
				// The credentials belong to the addresses they were set for.
				return failKeep(r, ReasonAssertFailed, "the Oracle listener sends clients on to %s: add that address to cluster= to sign in there", to)
			}
			return r
		}
		if hop == oraMaxHops {
			return failKeep(r, ReasonProtoError, "the Oracle listener keeps sending the check on, last to %s", to)
		}
		node, port, _ := net.SplitHostPort(to)
		next, peer, err := dialTCP(ctx, node, port, o)
		if err != nil {
			res := classify(err, false, o)
			res.Detail, res.Evidence, res.Latency = oneLine("the Oracle listener sent the check on to "+to+": "+res.Detail), &Evidence{Peer: peer}, r.Latency
			return res
		}
		defer next.Close()
		if o.on("tls") {
			tc := tls.Client(next, tcpTLS(o, node))
			if err := tc.HandshakeContext(ctx); err != nil {
				return failKeep(r, ReasonTLS, "TLS handshake with %s failed: %v", to, rootErr(err))
			}
			next = tc
		}
		c.conn, host = next, node
		r.Evidence = &Evidence{Peer: peer}
		if len(connect) > 0 && len(connect) <= oraMaxDescription {
			pkt = tnsConnectWith(connect) // names the instance the listener chose
		}
		pkt[5] = 4 // sent on
	}
	switch typ {
	case tnsAccept:
	case tnsRefuse:
		return oracleRefused(string(body[min(len(body), 4):]), o, r)
	default:
		return failKeep(r, ReasonProtoError, "not an Oracle listener: TNS packet type %d", typ)
	}
	version := uint16(0)
	r.Detail = "Oracle listener accepted the connection"
	if len(body) >= 2 {
		version = binary.BigEndian.Uint16(body)
		r.Detail = fmt.Sprintf("Oracle listener accepted (TNS version %d)", version)
	}
	if !o.has("user") {
		return r
	}
	if len(body) < 16 {
		return failKeep(r, ReasonProtoError, "not an Oracle listener: the reply ends too early")
	}
	if body[14]&0x10 != 0 {
		return failKeep(r, ReasonAssertFailed, "the Oracle server demands native network encryption, which the check does not speak: use its TLS port with tls=yes")
	}
	c.long = version >= 315
	if err := c.hello(); err != nil {
		return protoFail(r, "protocol", err)
	}
	if c.field < oraOldest {
		return failKeep(r, ReasonAssertFailed, "the Oracle server is older than 11.2: the check can only ask its listener (no user=)")
	}
	release, note, a, err := c.login(o.str("user", ""), o.str("password", ""))
	switch {
	case a.code != 0:
		return oracleLoginFailed(a, r)
	case errors.Is(err, errOraVerifier):
		return failKeep(r, ReasonAssertFailed, "%v", err)
	case errors.Is(err, errOraImpostor):
		return failKeep(r, ReasonAuthError, "%v", err)
	case err != nil:
		return protoFail(r, "login", err)
	}
	r.Detail = "Oracle " + release
	// The server itself refuses a change inside a read-only transaction.
	if a, err = c.execute("SET TRANSACTION READ ONLY", false); err != nil {
		return protoFail(r, "read-only transaction", err)
	} else if a.code != 0 {
		return failKeep(r, ReasonAssertFailed, "Oracle refused a read-only transaction: %s", a.message)
	}
	query, custom := "SELECT 1 FROM DUAL", o.has("query")
	if custom {
		query = statement(o.str("query", ""))
	}
	a, err = c.execute(query, true)
	if err != nil {
		c.cancel()
		return protoFail(r, "query", err)
	}
	switch {
	case a.unread != "":
		return noData(r, "the query returns a %s column, which the check does not read: select a number, or use TO_CHAR", a.unread)
	case a.code != 0 && custom && oraNoData(a.code):
		c.logoff()
		return noData(r, "the query cannot read its value: %s", a.message)
	case a.code != 0:
		c.logoff()
		return failKeep(r, ReasonAssertFailed, "%s failed: %s", map[bool]string{true: "the query", false: query}[custom], a.message)
	}
	if a.rows < 2 { // else the rest of the reply is still on its way
		c.logoff()
	}
	if custom {
		if r = queryNumber(r, o, a.first, a.null, a.rows); r.Vote == VoteOK {
			r.Detail += note
		}
		return r
	}
	if v, err := strconv.ParseFloat(a.first, 64); a.rows != 1 || err != nil || v != 1 {
		return failKeep(r, ReasonProtoError, "%s did not answer 1", query)
	}
	r.Detail = oneLine(r.Detail + ": login and SELECT 1 ok" + note)
	return r
}

// ask sends the request and returns the listener's answer. The process the
// listener hands the connection to asks for the request again; one that
// keeps asking is not a listener. Over TLS that process shares no keys with
// the listener: it asks for a handshake of its own on the same connection.
func (c *oraConn) ask(ctx context.Context, pkt []byte, host string, o opts, r Result) (byte, []byte, Result, bool) {
	for range 3 {
		if _, err := c.conn.Write(pkt); err != nil {
			return 0, nil, protoFail(r, "CONNECT", err), false
		}
		typ, body, err := c.packet()
		if err != nil {
			return 0, nil, protoFail(r, "TNS reply", err), false
		}
		if typ != tnsResend {
			return typ, body, r, true
		}
		if old, ok := c.conn.(*tls.Conn); ok && c.flags&8 != 0 {
			fresh := tls.Client(old.NetConn(), tcpTLS(o, host))
			if err := fresh.HandshakeContext(ctx); err != nil {
				return 0, nil, failKeep(r, ReasonTLS, "TLS handshake with the Oracle server behind the listener failed: %v", rootErr(err)), false
			}
			c.conn = fresh
		}
	}
	return 0, nil, failKeep(r, ReasonProtoError, "the Oracle listener keeps asking for the request again"), false
}

// tnsValue is the value of a key in a TNS description, "" if it has none.
func tnsValue(s, key string) string {
	_, rest, ok := strings.Cut(s, "("+key+"=")
	if !ok {
		return ""
	}
	v, _, _ := strings.Cut(rest, ")")
	if len(v) > 255 {
		v = clip.Bytes(v, 255)
	}
	return strings.TrimSpace(v)
}

// oracleRefused says why the listener turned the connection away.
func oracleRefused(text string, o opts, r Result) Result {
	service := o.str("service", "ORCL")
	switch code := tnsValue(text, "ERR"); code {
	case "12514", "12505", "12504":
		return failKeep(r, ReasonProtoError, "the Oracle listener has no service %s (ORA-%s): set service= to one it offers", service, code)
	case "12516", "12520": // also when the listener knows the instance but cannot reach it
		return failKeep(r, ReasonAssertFailed, "Oracle has no free process for service %s (ORA-%s): its processes are used up, or the listener cannot reach the instance", service, code)
	case "12518", "12519":
		return failKeep(r, ReasonAssertFailed, "Oracle takes no more connections for service %s (ORA-%s): its processes or sessions are used up", service, code)
	case "12526", "12527", "12528":
		return failKeep(r, ReasonAssertFailed, "the Oracle instance behind service %s is starting or restricted (ORA-%s)", service, code)
	default:
		return failKeep(r, ReasonProtoError, "Oracle listener refused the connection: %s (set service= to a service it offers)", oneLine(strings.Trim(text, "\x00 ")))
	}
}

// oracleLoginFailed says why a login was not accepted.
func oracleLoginFailed(a oraAnswer, r Result) Result {
	switch a.code {
	case 1005, 1017, 1045, 28000, 28001, 28009, 28040, 28041: // no password, wrong one, no CREATE SESSION, locked, expired, SYSDBA only, no common verifier
		return loginRefused(r, "Oracle refused the login: %s", a.message)
	}
	return failKeep(r, ReasonAssertFailed, "Oracle: %s", a.message)
}

// oraNoData is pgNoData for Oracle error numbers.
func oraNoData(code int) bool {
	switch code {
	case 942, 1031, 41900, // no such table or not allowed to see it; no privilege
		904, 980, 2289, // no such column or function, a broken synonym, no such sequence
		1476: // division by zero
		return true
	}
	return false
}

// ---- packets and values ----

var (
	errOraShort    = errors.New("the reply is not one of an Oracle server")
	errOraLarge    = errors.New("the reply is too large")
	errOraImpostor = errors.New("the server did not prove that it knows the password: it may not be the one it claims to be")
	errOraVerifier = errors.New("the account has only a 10g password verifier, which the check does not use: set its password again on the server")
)

// oraConn reads a reply across packets. An error sticks: every later read
// returns nothing, and the caller looks at err once.
type oraConn struct {
	conn  net.Conn
	flags byte // of the last packet
	long  bool // packets carry a length of four bytes
	field byte // the version of the messages, the lower of the two sides
	newer bool // a server of 21c or later adds to its errors whatever the version agreed on
	big   bool // the parts of a long value have a length of up to four bytes
	seq   byte

	buf     []byte // what is left of the current packet
	left    int    // bytes and packets the reply may still have
	packets int
	reset   bool
	err     error
}

// packet reads one packet, whatever its type.
func (c *oraConn) packet() (byte, []byte, error) {
	var h [8]byte
	if _, err := io.ReadFull(c.conn, h[:]); err != nil {
		return 0, nil, err
	}
	n := int(binary.BigEndian.Uint16(h[:]))
	if c.long {
		n = int(min(binary.BigEndian.Uint32(h[:]), math.MaxInt32))
	}
	if n < 8 || n > oraMaxPacket {
		return 0, nil, fmt.Errorf("not an Oracle listener: the reply has length %d", n)
	}
	c.flags = h[5]
	b := make([]byte, n-8)
	_, err := io.ReadFull(c.conn, b)
	return h[4], b, err
}

func (c *oraConn) write(typ byte, body []byte) error {
	b := make([]byte, 8, 8+len(body))
	if c.long {
		binary.BigEndian.PutUint32(b, uint32(8+len(body)))
	} else {
		binary.BigEndian.PutUint16(b, uint16(8+len(body)))
	}
	b[4] = typ
	_, err := c.conn.Write(append(b, body...))
	return err
}

// send starts a new exchange: a message, in as many packets as it takes.
func (c *oraConn) send(msg []byte) error {
	c.buf, c.left, c.packets, c.reset, c.err = nil, oraMaxReply, oraMaxPackets, false, nil
	for len(msg) > 0 {
		n := min(len(msg), oraSDU-10)
		if err := c.write(tnsData, append([]byte{0, 0}, msg[:n]...)); err != nil {
			return err
		}
		msg = msg[n:]
	}
	return nil
}

// more gets the next packet with data. A marker says that the server gave
// up on the call: both sides start afresh, and what follows is its error.
func (c *oraConn) more() {
	for c.err == nil && len(c.buf) == 0 {
		if c.packets--; c.packets < 0 {
			c.err = errOraLarge
			return
		}
		typ, b, err := c.packet()
		switch {
		case err != nil:
			c.err = err
		case typ == tnsData && len(b) >= 2:
			if binary.BigEndian.Uint16(b)&0x40 != 0 {
				c.err = io.EOF // the server ends the session
				return
			}
			if c.left -= len(b); c.left < 0 {
				c.err = errOraLarge
				return
			}
			c.buf = b[2:]
		case typ == tnsMarker:
			if !c.reset {
				c.reset = true
				c.err = c.write(tnsMarker, []byte{1, 0, 2})
			}
		case typ == tnsControl:
		default:
			c.err = errOraShort
		}
	}
}

// take returns the next n bytes.
func (c *oraConn) take(n int) []byte {
	if c.err == nil && (n < 0 || n > oraMaxReply) {
		c.err = errOraLarge
	}
	var out []byte
	for c.err == nil && n > 0 {
		if len(c.buf) == 0 {
			if c.more(); c.err != nil {
				break
			}
			continue
		}
		k := min(n, len(c.buf))
		out, c.buf, n = append(out, c.buf[:k]...), c.buf[k:], n-k
	}
	if c.err != nil {
		return nil
	}
	return out
}

func (c *oraConn) u8() byte {
	if b := c.take(1); len(b) == 1 {
		return b[0]
	}
	return 0
}

// num is an integer: its length, then so many bytes. The highest bit of the
// length is the sign.
func (c *oraConn) num() int {
	h := c.u8()
	if h&0x7f > 8 && c.err == nil {
		c.err = errOraShort
	}
	v := uint64(0)
	for _, x := range c.take(int(h & 0x7f)) {
		v = v<<8 | uint64(x)
	}
	v = min(v, math.MaxInt32) // nothing the check looks at is larger
	if h&0x80 != 0 {
		return -int(v)
	}
	return int(v)
}

// skip passes over so many integers; it stops at once when the reply ends.
func (c *oraConn) skip(nums int) {
	for i := 0; i < nums && c.err == nil; i++ {
		c.num()
	}
}

// bytes is a value with its length in front, nil for NULL. A long one comes
// in parts.
func (c *oraConn) bytes() []byte {
	n := c.u8()
	switch n {
	case 0, 255:
		return nil
	case 254:
		var out []byte
		for c.err == nil {
			k := 0
			if c.big {
				k = c.num()
			} else {
				k = int(c.u8())
			}
			if k == 0 {
				break
			}
			if len(out)+max(k, 0) > oraMaxReply {
				c.err = errOraLarge
				break
			}
			out = append(out, c.take(k)...)
		}
		return out
	}
	return c.take(int(n))
}

// sized is a value whose length is said twice, or 0 for none.
func (c *oraConn) sized() []byte {
	if c.num() == 0 {
		return nil
	}
	return c.bytes()
}

// oraMsg builds a message.
type oraMsg struct {
	b   []byte
	big bool
}

func (m *oraMsg) raw(b ...byte) { m.b = append(m.b, b...) }

func (m *oraMsg) num(vs ...uint32) {
	for _, v := range vs {
		switch {
		case v == 0:
			m.raw(0)
		case v <= 0xff:
			m.raw(1, byte(v))
		case v <= 0xffff:
			m.raw(2, byte(v>>8), byte(v))
		default:
			m.b = binary.BigEndian.AppendUint32(append(m.b, 4), v)
		}
	}
}

func (m *oraMsg) bytes(b []byte) {
	if len(b) <= 252 {
		m.raw(byte(len(b)))
		m.raw(b...)
		return
	}
	m.raw(254)
	for len(b) > 0 {
		if m.big {
			n := min(len(b), 32767)
			m.num(uint32(n))
			m.raw(b[:n]...)
			b = b[n:]
			continue
		}
		n := min(len(b), 64)
		m.raw(byte(n))
		m.raw(b[:n]...)
		b = b[n:]
	}
	m.raw(0)
}

func (m *oraMsg) pair(key, value string, flag uint32) {
	for _, s := range []string{key, value} {
		m.num(uint32(len(s)))
		if s != "" {
			m.bytes([]byte(s))
		}
	}
	m.num(flag)
}

// ---- the calls ----

// oraCaps says what the check can do, byte by byte: the numbers are the
// protocol's. It asks for little, so that a server has little to send.
func oraCaps() []byte {
	b := make([]byte, 53)
	for i, v := range map[int]byte{
		0:  6,                                // SQL
		4:  0x02 | 0x08 | 0x20 | 0x40 | 0x80, // the ways to sign in, up to 12c
		7:  oraField,                         //
		8:  1,                                // the server converts what it is asked for
		15: 0x01 | 0x08 | 0x20,               // the state at the end of a call, short rows
		16: 0x10 | 0x80,                      // the settings of the session with the login
		17: 3, 18: 7, 19: 3, 21: 1,           // versions of inner formats
		26: 0x04,        // empty values
		27: 1,           // types of two bytes
		34: 12,          // the calls it knows
		37: 0x20 | 0x80, // long values in large parts
		39: 8,
	} {
		b[i] = v
	}
	return b
}

// oraTypes are the types of columns and variables: which one the check wants
// a type as, in the general form (1) or in Oracle's own (10).
func oraTypes() []byte {
	var b []byte
	add := func(typ, as, form uint16) {
		for _, v := range []uint16{typ, as, form, 0} {
			b = binary.BigEndian.AppendUint16(b, v)
		}
	}
	for _, t := range []uint16{1, 8, 10, 11, 23, 24, 25, 26, 28, 29, 30, 31, 32, 33, 39, 40, 41, 96, 100, 101, 102, 106, 109, 111, 112, 113, 114, 115,
		117, 119, 120, 127, 146, 178, 179, 180, 181, 182, 183, 185, 186, 187, 188, 189, 190, 198, 208, 231, 233, 252} {
		add(t, t, 1)
	}
	for _, t := range [][2]uint16{{5, 1}, {9, 1}, {15, 1}, {94, 1}, {95, 23}, {97, 96}, {104, 11}, {108, 109}, {110, 111}, {116, 102},
		{155, 1}, {195, 112}, {196, 113}, {197, 114}, {232, 231}, {241, 109}} {
		add(t[0], t[1], 1)
	}
	for _, t := range [][2]uint16{{2, 2}, {3, 2}, {4, 2}, {6, 2}, {7, 2}, {12, 12}, {27, 27}, {68, 2}, {91, 2}, {152, 2}, {153, 2}, {154, 2},
		{156, 12}, {172, 2}, {184, 12}} {
		add(t[0], t[1], 10)
	}
	for t := uint16(290); t <= 670; t++ { // the parts of the calls themselves; a server passes over those it does not have
		add(t, t, 1)
	}
	return append(b, 0, 0)
}

// hello agrees on the versions and the formats.
func (c *oraConn) hello() error {
	if err := c.send(append([]byte{ttcProtocol, 6, 0}, "unagikuma\x00"...)); err != nil {
		return err
	}
	if c.u8() != ttcProtocol && c.err == nil {
		return errOraShort
	}
	c.take(2)
	for n := 0; c.err == nil && c.u8() != 0; n++ { // the name of the server's system
		if n > 256 {
			return errOraShort
		}
	}
	c.take(3)
	if b := c.take(2); c.err == nil {
		c.take(5 * int(binary.LittleEndian.Uint16(b)))
	}
	if b := c.take(2); c.err == nil {
		c.take(int(binary.BigEndian.Uint16(b)))
	}
	caps := c.bytes()
	c.bytes() // how the server runs
	if c.err != nil {
		return c.err
	}
	if len(caps) < 8 {
		return errOraShort
	}
	c.field, c.newer = min(caps[7], oraField), caps[7] >= 14
	c.big = len(caps) > 37 && caps[37]&0x20 != 0
	if c.field < oraOldest {
		return nil
	}
	m := &oraMsg{}
	m.raw(ttcTypes, 0x69, 0x03, 0x69, 0x03, 3) // AL32UTF8 (873) for both character sets
	mine := oraCaps()
	mine[7] = c.field
	m.bytes(mine)
	m.bytes([]byte{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}) // how the check runs
	m.raw(oraTypes()...)
	if err := c.send(m.b); err != nil {
		return err
	}
	if c.u8() != ttcTypes && c.err == nil {
		return errOraShort
	}
	for c.err == nil {
		b := c.take(2)
		if c.err != nil || b[0]|b[1] == 0 {
			break
		}
		if b = c.take(2); c.err == nil && b[0]|b[1] != 0 {
			c.take(4)
		}
	}
	return c.err
}

// call starts a message with the number of a call.
func (c *oraConn) call(fn byte) *oraMsg {
	c.seq++
	return &oraMsg{b: []byte{ttcCall, fn, c.seq}, big: c.big}
}

type oraAnswer struct {
	code    int
	message string
	params  map[string]string
	kind    int    // of the password verifier
	warning string // the account's password is about to expire
	rows    int
	first   string // the first column of the first row
	null    bool
	unread  string // a type the check does not read
	columns []oraColumn
}

type oraColumn struct {
	typ  byte
	size int
}

// answer reads the messages of a reply up to its end.
func (c *oraConn) answer(query bool) (a oraAnswer, err error) {
	a.params = map[string]string{}
	for c.err == nil {
		switch typ := c.u8(); typ {
		case ttcError:
			c.failure(&a)
			return a, c.err
		case ttcStatus:
			c.skip(2)
			return a, c.err
		case ttcWarning:
			code, n := c.num(), c.num()
			c.num()
			if code != 0 && n > 0 {
				a.warning = oneLine(string(c.bytes()))
			}
		case ttcParams:
			if query {
				c.queryParams()
			} else {
				c.loginParams(&a)
			}
		case ttcPiggyback:
			c.piggyback()
		case ttcDescribe:
			c.bytes()
			if c.describe(&a); a.unread != "" {
				return a, c.err
			}
		case ttcRowHeader:
			c.u8()
			c.skip(4)
			if n := c.num(); n > 0 {
				c.u8()
				c.take(n)
			}
			c.sized()
		case ttcRow, ttcBits: // the bits name the columns that repeat the row before
			if a.rows++; a.rows > 1 {
				return a, c.err
			}
			if typ == ttcBits {
				c.err = errOraShort
			}
			c.row(&a)
		default:
			if c.err == nil {
				c.err = errOraShort
			}
		}
	}
	return a, c.err
}

// failure is the message at the end of a call: an error, or none.
func (c *oraConn) failure(a *oraAnswer) {
	c.skip(3) // state, sequence, row
	code := c.num()
	c.skip(4) // array elements, cursor, position
	c.take(6)
	c.skip(2) // the row's address
	c.u8()
	c.skip(3)
	c.take(2)
	c.skip(2)
	c.sized()
	for _, wide := range []bool{false, true} { // errors and their places in a batch: the check sends none
		n := c.num()
		if n < 0 || n > 0 && !wide && n > 65535 {
			c.err = errOraShort
		}
		if n > 0 && c.err == nil {
			parts := c.u8() == 254
			for i := 0; i < n && c.err == nil; i++ {
				if parts {
					c.num()
				}
				c.num()
			}
			if parts {
				c.u8()
			}
		}
	}
	if n := c.num(); n > 0 {
		c.err = errOraShort
	}
	if c.field >= 7 { // 12.1
		code = c.num()
		c.num()
	}
	if c.newer {
		c.skip(2)
	}
	if c.err != nil || code == 0 {
		return
	}
	// The text is read whatever the code is: a connection closed with a part
	// of the reply still unread is reset, and the goodbye before it is lost.
	text := oneLine(string(c.bytes()))
	if code != 1403 { // no more rows: the end of every query
		a.code, a.message = code, text
	}
}

// loginParams are the names and values a login is made of.
func (c *oraConn) loginParams(a *oraAnswer) {
	n := c.num()
	if n < 0 || n > 256 {
		c.err = errOraShort
	}
	for i := 0; i < n && c.err == nil; i++ {
		key, value, flag := string(c.sized()), string(c.sized()), c.num()
		if key == "AUTH_VFR_DATA" {
			a.kind = flag
		}
		a.params[key] = value
	}
}

// queryParams are of no use to the check, but stand in the way.
func (c *oraConn) queryParams() {
	c.skip(c.num())
	c.take(c.num())
	c.pairs(c.num())
	c.take(c.num())
}

func (c *oraConn) pairs(n int) {
	for i := 0; i < n && c.err == nil; i++ {
		c.sized()
		c.sized()
		c.num()
	}
}

// piggyback is what a server adds to a reply without being asked.
func (c *oraConn) piggyback() {
	kind := c.u8()
	switch kind {
	case 1, 3: // cached results, tracing: no more to it
		return
	case 2: // the server process
		c.num()
		c.bytes()
		return
	case 7: // the transaction
		c.sized()
		return
	}
	c.num()
	c.u8()
	switch kind {
	case 4: // the session
		if n := c.num(); n > 0 {
			c.u8()
			c.pairs(n)
		}
		c.skip(3)
	case 5: // settings
		n := c.num()
		c.u8()
		c.pairs(n)
		c.num()
	case 8:
		c.skip(2)
		c.u8()
		c.sized()
	case 9:
	case 10:
		c.skip(3)
	default:
		if c.err == nil {
			c.err = errOraShort
		}
	}
}

// oraUnread names the types whose values come in a form of their own.
var oraUnread = map[byte]string{8: "LONG", 11: "ROWID", 24: "LONG RAW", 102: "cursor", 109: "object", 112: "CLOB", 113: "BLOB", 114: "BFILE", 119: "JSON", 127: "VECTOR", 208: "UROWID"}

// describe reads the columns of a query.
func (c *oraConn) describe(a *oraAnswer) {
	c.num()
	n := c.num()
	if n < 0 || n > oraMaxColumns {
		c.err = errOraShort
	}
	if n > 0 {
		c.u8()
	}
	a.columns = nil
	for i := 0; i < n && c.err == nil; i++ {
		col := oraColumn{typ: c.u8()}
		c.take(3)
		col.size = c.num()
		c.skip(2)
		c.sized()
		c.skip(2)
		c.u8()
		c.num()
		if c.field >= 8 { // 12.2
			c.num()
		}
		c.take(2)
		c.sized()
		c.sized()
		c.sized()
		c.skip(2)
		a.columns = append(a.columns, col)
		if name := oraUnread[col.typ]; name != "" && c.err == nil {
			a.unread = name
			return
		}
	}
	c.sized()
	c.skip(4)
	c.sized()
}

func (c *oraConn) row(a *oraAnswer) {
	for i, col := range a.columns {
		var v []byte
		if col.size != 0 { // else the column can only be NULL, and is not sent
			v = c.bytes()
		}
		if c.err != nil {
			return
		}
		if i == 0 {
			a.first, a.null = oraText(col.typ, v), v == nil
		}
	}
}

// oraText is a value as text: numbers so that ParseFloat reads them.
func oraText(typ byte, v []byte) string {
	switch typ {
	case 1, 96:
		return string(v)
	case 2:
		return oraNumber(v)
	case 12, 180, 181, 231:
		return "a date"
	case 100, 101:
		b := append([]byte(nil), v...)
		if len(b) > 0 && b[0]&0x80 != 0 {
			b[0] &= 0x7f
		} else {
			for i := range b {
				b[i] = ^b[i]
			}
		}
		switch len(b) {
		case 4:
			return strconv.FormatFloat(float64(math.Float32frombits(binary.BigEndian.Uint32(b))), 'g', -1, 32)
		case 8:
			return strconv.FormatFloat(math.Float64frombits(binary.BigEndian.Uint64(b)), 'g', -1, 64)
		}
	case 252:
		if len(v) > 0 {
			return strconv.FormatBool(v[len(v)-1] == 1)
		}
	}
	return "a value of type " + strconv.Itoa(int(typ))
}

// oraNumber reads a NUMBER: an exponent of 100, then digits of 100. A
// negative one is stored turned round, with 102 at its end.
func oraNumber(v []byte) string {
	if len(v) == 0 || len(v) > 22 {
		return "a number too long"
	}
	exp, digits := int(v[0]), v[1:]
	out := []byte{}
	negative := exp&0x80 == 0
	if negative {
		exp = ^exp & 0xff
		if n := len(digits); n > 0 && digits[n-1] == 102 {
			digits = digits[:n-1]
		}
		out = append(out, '-')
	}
	if len(digits) == 0 {
		if negative {
			return "-Inf"
		}
		return "0"
	}
	for _, d := range digits {
		x := int(d) - 1
		if negative {
			x = 101 - int(d)
		}
		if x < 0 || x > 99 {
			return "a damaged number"
		}
		out = append(out, byte('0'+x/10), byte('0'+x%10))
	}
	return string(out) + "e" + strconv.Itoa((exp-193-len(digits)+1)*2)
}

// login signs in and returns the release of the server and a remark on the
// account, "" for none.
func (c *oraConn) login(user, password string) (release, note string, a oraAnswer, err error) {
	start := func(fn byte, mode, pairs uint32) *oraMsg {
		m := c.call(fn)
		m.raw(1)
		m.num(uint32(len(user)), mode)
		m.raw(1)
		m.num(pairs)
		m.raw(1, 1)
		m.bytes([]byte(user))
		return m
	}
	m := start(oraLogin1, 1, 5)
	for _, p := range [][2]string{{"AUTH_TERMINAL", "unknown"}, {"AUTH_PROGRAM_NM", "unagikuma"}, {"AUTH_MACHINE", "unagikuma"}, {"AUTH_PID", "1"}, {"AUTH_SID", "unagikuma"}} {
		m.pair(p[0], p[1], 0)
	}
	if err = c.send(m.b); err != nil {
		return "", "", a, err
	}
	if a, err = c.answer(false); err != nil || a.code != 0 {
		return "", "", a, err
	}
	k, err := oraKeys(a, password)
	if err != nil {
		return "", "", oraAnswer{}, err
	}
	pairs := uint32(6)
	if k.speedy != "" {
		pairs++
	}
	m = start(oraLogin2, 0x101, pairs)
	m.pair("AUTH_SESSKEY", k.mine, 1)
	if k.speedy != "" {
		m.pair("AUTH_PBKDF2_SPEEDY_KEY", k.speedy, 0)
	}
	m.pair("AUTH_PASSWORD", k.password, 0)
	m.pair("SESSION_CLIENT_CHARSET", "873", 0)
	m.pair("SESSION_CLIENT_DRIVER_NAME", "unagikuma", 0)
	m.pair("SESSION_CLIENT_VERSION", "318767104", 0)                                                        // 19.0
	m.pair("AUTH_ALTER_SESSION", "ALTER SESSION SET TIME_ZONE='+00:00' NLS_NUMERIC_CHARACTERS='.,'\x00", 1) // a number as text has a point
	if err = c.send(m.b); err != nil {
		return "", "", a, err
	}
	if a, err = c.answer(false); err != nil || a.code != 0 {
		return "", "", a, err
	}
	proof, _ := hex.DecodeString(a.params["AUTH_SVR_RESPONSE"])
	if proof = oraCBC(k.key, proof, false); len(proof) < 32 || string(proof[16:32]) != "SERVER_TO_CLIENT" {
		return "", "", a, errOraImpostor
	}
	if a.warning != "" {
		note = " (" + a.warning + ")"
	}
	return oraRelease(a.params["AUTH_VERSION_NO"], c.field), note, a, nil
}

// oraRelease writes a version number as Oracle does. The parts moved with 18c.
func oraRelease(s string, field byte) string {
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return "of an unknown release"
	}
	if field >= 11 {
		return fmt.Sprintf("%d.%d.%d.%d.%d", v>>24, v>>16&0xff, v>>12&0xf, v>>4&0xff, v&0xf)
	}
	return fmt.Sprintf("%d.%d.%d.%d.%d", v>>24, v>>20&0xf, v>>12&0xf, v>>8&0xf, v&0xff)
}

type oraKey struct {
	key                    []byte // of the session
	mine, speedy, password string
}

// oraKeys is the client's half of the login: from the password and what the
// server sent, a key both sides know without either having said it.
func oraKeys(a oraAnswer, password string) (k oraKey, err error) {
	value := func(name string, sizes ...int) []byte {
		b, e := hex.DecodeString(a.params[name])
		ok := e == nil && len(b) > 0 && len(b) <= 128
		for _, n := range sizes {
			if ok = len(b) == n; ok {
				break
			}
		}
		if !ok && err == nil {
			err = fmt.Errorf("the server's %s is not usable", name)
		}
		return b
	}
	rounds := func(name string) int {
		n, e := strconv.Atoi(a.params[name])
		if (e != nil || n < 1 || n > oraMaxRounds) && err == nil {
			err = fmt.Errorf("the server's %s is not usable", name)
		}
		return n
	}
	salt := value("AUTH_VFR_DATA")
	theirs := value("AUTH_SESSKEY", 32, 48)
	size, speedy := 24, []byte(nil)
	var hash []byte
	switch a.kind {
	case 0x4815: // 12c
		size = 32
		n := rounds("AUTH_PBKDF2_VGEN_COUNT")
		if err != nil {
			return k, err
		}
		if speedy, err = pbkdf2.Key(sha512.New, password, append(append([]byte(nil), salt...), "AUTH_PBKDF2_SPEEDY_KEY"...), n, 64); err != nil {
			return k, err
		}
		h := sha512.Sum512(append(append([]byte(nil), speedy...), salt...))
		hash = h[:32]
	case 0xb152, 0x1b25: // 11g
		h := sha1.Sum(append([]byte(password), salt...)) //nolint:gosec // the server's verifier is made so
		hash = append(h[:], 0, 0, 0, 0)
	default:
		return k, errOraVerifier
	}
	if err != nil {
		return k, err
	}
	theirs = oraCBC(hash, theirs, false)
	mine := make([]byte, len(theirs))
	if _, err = rand.Read(mine); err != nil {
		return k, err
	}
	k.mine = strings.ToUpper(hex.EncodeToString(oraCBC(hash, mine, true)[:len(mine)]))
	if len(mine) == 48 {
		x := make([]byte, 24)
		for i := range x {
			x[i] = theirs[i+16] ^ mine[i+16]
		}
		p, q := md5.Sum(x[:16]), md5.Sum(x[16:]) //nolint:gosec // as above
		k.key = append(p[:], q[:]...)[:size]
	} else {
		csk, n := value("AUTH_PBKDF2_CSK_SALT"), rounds("AUTH_PBKDF2_SDER_COUNT")
		if err != nil {
			return k, err
		}
		both := strings.ToUpper(hex.EncodeToString(append(append([]byte(nil), mine[:size]...), theirs[:size]...)))
		if k.key, err = pbkdf2.Key(sha512.New, both, csk, n, size); err != nil {
			return k, err
		}
	}
	noise := make([]byte, 16)
	if _, err = rand.Read(noise); err != nil {
		return k, err
	}
	if speedy != nil {
		k.speedy = strings.ToUpper(hex.EncodeToString(oraCBC(k.key, append(append([]byte(nil), noise...), speedy...), true)[:80]))
	}
	k.password = strings.ToUpper(hex.EncodeToString(oraCBC(k.key, append(noise, password...), true)))
	return k, nil
}

// oraCBC is AES-CBC with a zero start, as the login uses it. Encrypting
// fills the last block up.
func oraCBC(key, b []byte, encrypt bool) []byte {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	iv := make([]byte, aes.BlockSize)
	if !encrypt {
		b = b[:len(b)/aes.BlockSize*aes.BlockSize]
		out := make([]byte, len(b))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, b)
		return out
	}
	n := aes.BlockSize - len(b)%aes.BlockSize
	b = append([]byte(nil), b...)
	for range n {
		b = append(b, byte(n))
	}
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(b, b)
	return b
}

// execute runs one statement and, for a query, reads up to two rows: the
// second says that there is more than one.
func (c *oraConn) execute(sql string, query bool) (oraAnswer, error) {
	options, fetch, isQuery := uint32(0x8021), uint32(1), uint32(0) // parse, execute, plain SQL
	if query {
		options, fetch, isQuery = options|0x40, 2, 1
	}
	m := c.call(oraExecute)
	m.num(options, 0)
	m.raw(1)
	m.num(uint32(len(sql)))
	m.raw(1)
	m.num(13)
	m.raw(0, 0)
	m.num(0, fetch, math.MaxInt32)
	m.raw(0, 0, 0, 0, 0, 0, 0) // no variables, nothing else
	m.raw(0, 0)
	m.raw(0, 0, 1)
	m.raw(0, 0, 0, 0, 0)
	if c.field >= 7 { // 12.1
		m.raw(0, 0, 0)
	}
	if c.field >= 8 { // 12.2
		m.raw(0, 0, 0, 0, 0)
	}
	if c.field >= 9 {
		m.raw(0, 0)
	}
	m.bytes([]byte(sql))
	m.num(1, 1-isQuery, 0, 0, 0, 0, 0, isQuery, 0, 0, 0, 0, 0)
	if err := c.send(m.b); err != nil {
		return oraAnswer{}, err
	}
	return c.answer(true)
}

// cancel tells the server to stop the statement: a check that gave up must
// not leave a query running. The time for it is short.
func (c *oraConn) cancel() {
	_ = c.conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	_ = c.write(tnsMarker, []byte{1, 0, 1})
}

// logoff ends the session as a client should, so that the server has
// nothing to report about a connection that went away.
func (c *oraConn) logoff() {
	_ = c.conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	_ = c.send(c.call(oraLogoff).b)
	_ = c.write(tnsData, []byte{0, 0x40})
}
