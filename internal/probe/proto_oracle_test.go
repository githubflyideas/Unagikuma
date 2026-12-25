package probe

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeOracle is the server's side of the login and of one query, written
// from the protocol and not from the check's own code.
type fakeOracle struct {
	kind   int    // the verifier: 0x4815, 0x1b25, or one that is not supported
	rounds string // PBKDF2 rounds asked for
	field  byte   // the version of the messages
	knows  bool   // false: an impostor, which cannot have the password
	warn   string
	flags  byte // of the ACCEPT
	resend int
	reply  func(sql string) []byte // "" for the messages of an empty success

	mu   sync.Mutex
	seen bytes.Buffer // every byte of the client
	said []string
}

func (f *fakeOracle) log(s string) { f.mu.Lock(); f.said = append(f.said, s); f.mu.Unlock() }
func (f *fakeOracle) heard() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.said, "|")
}

func tnsWrite(w io.Writer, long bool, typ byte, body []byte) {
	h := make([]byte, 8)
	if long {
		binary.BigEndian.PutUint32(h, uint32(8+len(body)))
	} else {
		binary.BigEndian.PutUint16(h, uint16(8+len(body)))
	}
	h[4] = typ
	_, _ = w.Write(append(h, body...))
}

func (f *fakeOracle) read(c net.Conn, long bool) (byte, []byte) {
	h := make([]byte, 8)
	if _, err := io.ReadFull(c, h); err != nil {
		return 0, nil
	}
	n := int(binary.BigEndian.Uint16(h))
	if long {
		n = int(binary.BigEndian.Uint32(h))
	}
	if n < 8 || n > 1<<16 {
		return 0, nil
	}
	b := make([]byte, n-8)
	if _, err := io.ReadFull(c, b); err != nil {
		return 0, nil
	}
	f.mu.Lock()
	f.seen.Write(b)
	f.mu.Unlock()
	return h[4], b
}

func tnsAcceptBody(flags byte) []byte {
	b := make([]byte, 37)
	binary.BigEndian.PutUint16(b, 319)
	b[14] = flags
	return b
}

// data sends the messages of a reply, in small packets so that values are
// cut in the middle.
func tnsReply(c io.Writer, msg []byte) {
	for len(msg) > 0 {
		n := min(len(msg), 41)
		tnsWrite(c, true, tnsData, append([]byte{0, 0}, msg[:n]...))
		msg = msg[n:]
	}
}

// oraEnd is the message at the end of a call.
func oraEnd(code int, text string, field byte) []byte {
	m := &oraMsg{big: true}
	m.raw(ttcError)
	m.num(1, 1, 0, uint32(code&0xffff), 0, 0, 0, 0)
	m.raw(3, 0, 0, 0, 0, 0)
	m.num(0, 0)
	m.raw(0)
	m.num(0, 0, 0)
	m.raw(0, 0)
	m.num(0, 0, 0) // padding, iterations, no row address
	m.num(0, 0, 0) // no batch
	if field >= 7 {
		m.num(uint32(code), 0)
	}
	if field >= 14 {
		m.num(3, 0)
	}
	if code != 0 {
		m.bytes([]byte(text))
	}
	return m.b
}

func oraParams(kind int, pairs ...string) []byte {
	m := &oraMsg{big: true}
	m.raw(ttcParams)
	m.num(uint32(len(pairs) / 2))
	for i := 0; i < len(pairs); i += 2 {
		flag := uint32(0)
		if pairs[i] == "AUTH_VFR_DATA" {
			flag = uint32(kind)
		}
		m.pair(pairs[i], pairs[i+1], flag)
	}
	return m.b
}

func testCBC(key, b []byte, enc bool) []byte {
	block, _ := aes.NewCipher(key)
	out := make([]byte, len(b))
	if enc {
		cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(out, b)
	} else {
		cipher.NewCBCDecrypter(block, make([]byte, 16)).CryptBlocks(out, b)
	}
	return out
}

func upHex(b []byte) string { return strings.ToUpper(hex.EncodeToString(b)) }

// field reads a value of the second login message by its name.
func oraSaid(msg []byte, name string) string {
	i := bytes.Index(msg, []byte(name))
	if i < 0 {
		return ""
	}
	c := &oraConn{buf: msg[i+len(name):], left: 1 << 20, big: true}
	return string(c.sized())
}

func (f *fakeOracle) serve(c net.Conn) {
	for i := 0; ; i++ {
		if typ, _ := f.read(c, false); typ != tnsConnect {
			return
		}
		if i == f.resend {
			break
		}
		tnsWrite(c, false, tnsResend, nil)
	}
	tnsWrite(c, false, tnsAccept, tnsAcceptBody(f.flags))
	field := f.field
	if field == 0 {
		field = 24
	}
	if _, b := f.read(c, true); len(b) < 3 || b[2] != ttcProtocol {
		return
	}
	caps := make([]byte, 45)
	caps[7], caps[37] = field, 0x20
	hello := append([]byte{ttcProtocol, 6, 0}, "fake\x00"...)
	hello = append(hello, 0x69, 3, 1, 1, 0, 1, 2, 3, 4, 5, 0, 3, 9, 9, 9, byte(len(caps)))
	tnsReply(c, append(append(hello, caps...), 2, 1, 1))
	if _, b := f.read(c, true); len(b) < 3 || b[2] != ttcTypes {
		return
	}
	tnsReply(c, []byte{ttcTypes, 0, 1, 0, 1, 0, 1, 0, 0, 0, 2, 0, 0, 0, 0})

	salt, csk := bytes.Repeat([]byte{7}, 16), bytes.Repeat([]byte{9}, 16)
	hash, size, half := []byte(nil), 32, 32
	var spk []byte
	if f.kind == 0x4815 {
		spk, _ = pbkdf2.Key(sha512.New, deepPass, append(append([]byte{}, salt...), "AUTH_PBKDF2_SPEEDY_KEY"...), 4096, 64)
		h := sha512.Sum512(append(append([]byte{}, spk...), salt...))
		hash = h[:32]
	} else {
		salt, size, half = salt[:10], 24, 48
		h := sha1.Sum(append([]byte(deepPass), salt...))
		hash = append(h[:], 0, 0, 0, 0)
	}
	mine := bytes.Repeat([]byte{0x5a, 0x11, 3}, 16)[:half]
	rounds := f.rounds
	if rounds == "" {
		rounds = "4096"
	}
	if _, b := f.read(c, true); len(b) < 4 || b[3] != oraLogin1 {
		return
	}
	tnsReply(c, append(oraParams(f.kind, "AUTH_SESSKEY", upHex(testCBC(hash, mine, true)), "AUTH_VFR_DATA", upHex(salt),
		"AUTH_PBKDF2_CSK_SALT", upHex(csk), "AUTH_PBKDF2_VGEN_COUNT", rounds, "AUTH_PBKDF2_SDER_COUNT", "3"), oraEnd(0, "", field)...))
	_, b := f.read(c, true)
	if len(b) < 4 || b[3] != oraLogin2 {
		return
	}
	theirs, _ := hex.DecodeString(oraSaid(b, "AUTH_SESSKEY"))
	if len(theirs) != half {
		f.log("bad session key")
		return
	}
	theirs = testCBC(hash, theirs, false)
	var key []byte
	if f.kind == 0x4815 {
		key, _ = pbkdf2.Key(sha512.New, upHex(append(append([]byte{}, theirs...), mine...)), csk, 3, 32)
	} else {
		x := make([]byte, 24)
		for i := range x {
			x[i] = mine[16+i] ^ theirs[16+i]
		}
		p, q := md5.Sum(x[:16]), md5.Sum(x[16:])
		key = append(p[:], q[:]...)[:size]
	}
	enc, _ := hex.DecodeString(oraSaid(b, "AUTH_PASSWORD"))
	if len(enc) < 32 || len(enc)%16 != 0 {
		f.log("bad password field")
		return
	}
	got := testCBC(key, enc, false)
	got = got[16 : len(got)-int(min(got[len(got)-1], 16))]
	right := string(got) == deepPass
	if spk != nil && right {
		s, _ := hex.DecodeString(oraSaid(b, "AUTH_PBKDF2_SPEEDY_KEY"))
		if len(s) != 80 || !bytes.Equal(testCBC(key, s, false)[16:], spk) {
			f.log("bad speedy key")
			return
		}
	}
	if !right && f.knows {
		// A real server resets the call and then sends its error.
		tnsWrite(c, true, tnsMarker, []byte{1, 0, 1})
		tnsWrite(c, true, tnsMarker, []byte{1, 0, 2})
		if typ, b := f.read(c, true); typ != tnsMarker || b[2] != 2 {
			return
		}
		tnsReply(c, oraEnd(1017, "ORA-01017: invalid username/password; logon denied\n", field))
		return
	}
	proof := testCBC(key, append(append(make([]byte, 16), "SERVER_TO_CLIENT"...), bytes.Repeat([]byte{16}, 16)...), true)
	if !f.knows {
		proof = bytes.Repeat([]byte{1}, 48)
	}
	msg := []byte{}
	if f.warn != "" {
		m := &oraMsg{big: true}
		m.raw(ttcWarning)
		m.num(28002, uint32(len(f.warn)), 0)
		m.bytes([]byte(f.warn))
		msg = m.b
	}
	msg = append(msg, oraParams(0, "AUTH_VERSION_NO", "318767104", "AUTH_SVR_RESPONSE", upHex(proof))...)
	tnsReply(c, append(msg, oraEnd(0, "", field)...))
	for {
		typ, b := f.read(c, true)
		switch {
		case typ == 0:
			return
		case typ == tnsMarker:
			f.log("break")
			return
		case len(b) == 2 && b[1] == 0x40:
			f.log("bye")
			return
		case len(b) > 4 && b[3] == oraLogoff:
			f.log("logoff")
			continue
		}
		sql := ""
		if i := bytes.LastIndex(b, []byte("SELECT ")); i >= 0 {
			sql = string(b[i : bytes.IndexByte(b, 1)+bytes.IndexByte(b[i:], 1)-bytes.IndexByte(b, 1)+i])
		} else if bytes.Contains(b, []byte("SET TRANSACTION READ ONLY")) {
			f.log("read only")
			tnsReply(c, oraEnd(0, "", field))
			continue
		}
		f.log(sql)
		if f.reply == nil {
			rows := oraRows(2, []byte{0xc1, 2})
			if field < 8 { // without the number of the collation
				i := bytes.Index(rows, []byte{1, 1, 1, 1, 1, 'N'})
				rows = append(rows[:i-1:i-1], rows[i:]...)
			}
			tnsReply(c, append(rows, oraEnd(1403, "ORA-01403: no data found\n", field)...))
			continue
		}
		if m := f.reply(sql); m != nil {
			tnsReply(c, m)
		}
	}
}

// oraRows describes one column of a type and gives its rows; the message
// at the end is not part of it.
func oraRows(typ byte, vals ...[]byte) []byte {
	m := &oraMsg{big: true}
	m.raw(ttcDescribe, 1, 'x')
	m.num(22, 1)
	m.raw(1)
	m.raw(typ, 0, 38, 0)
	m.num(22, 0, 0, 0, 0, 0) // size, elements, flags, no type of its own, version, character set
	m.raw(1)
	m.num(0, 0)
	m.raw(1, 1)
	m.num(1)
	m.raw(1, 'N')
	m.num(0, 0, 1, 0)
	m.num(0, 0, 0, 0, 0, 0) // date, four numbers, key
	for _, v := range vals {
		m.raw(ttcRowHeader, 0)
		m.num(0, 1, 2, 0, 0, 0)
		m.raw(ttcRow)
		m.bytes(v)
	}
	m.raw(ttcParams)
	m.num(2, 1, 2, 0, 0, 0)
	return m.b
}

func TestOracleDeep(t *testing.T) {
	server := func(set ...func(*fakeOracle)) func(net.Conn) {
		f := &fakeOracle{kind: 0x4815, knows: true}
		for _, s := range set {
			s(f)
		}
		return f.serve
	}
	end := oraEnd(1403, "ORA-01403: no data found\n", 24)
	answer := func(b ...byte) func(net.Conn) {
		return server(func(f *fakeOracle) { f.reply = func(string) []byte { return b } })
	}
	rows := func(typ byte, vals ...[]byte) func(net.Conn) { return answer(append(oraRows(typ, vals...), end...)...) }
	listener := func(long bool, typ byte, body string) func(net.Conn) {
		return func(c net.Conn) {
			_, _ = c.Read(make([]byte, 4096))
			tnsWrite(c, long, typ, []byte(body))
			_, _ = io.Copy(io.Discard, c)
		}
	}
	q := deepOpts("oracle", "service", "SHOP", "query", "SELECT n FROM t")
	bare := map[string]string{"proto": "oracle", "service": "SHOP"}
	login := deepOpts("oracle", "service", "SHOP")
	refuse := func(code string) string {
		return "\x01\x01\x00\x30(DESCRIPTION=(TMP=)(VSNNUM=0)(ERR=" + code + ")(ERROR_STACK=x))"
	}
	moved := "\x00\x40(ADDRESS=(PROTOCOL=tcp)(HOST=node2.lan)(PORT=1522))"
	badCols := []byte{ttcDescribe, 0, 0, 4, 0x7f, 0xff, 0xff, 0xff, 1}
	manyParams := append([]byte{ttcParams, 4, 0x7f, 0xff, 0xff, 0xff}, end...)
	runDeep(t, []deepCase{
		{"listener", server(), bare, ReasonOK, "accepted (TNS version 319)", -1},
		{"listener asks again", server(func(f *fakeOracle) { f.resend = 1 }), bare, ReasonOK, "accepted", -1},
		{"listener asks for ever", server(func(f *fakeOracle) { f.resend = 1000 }), bare, ReasonProtoError, "keeps asking", 0},
		{"listener without the service", listener(false, tnsRefuse, refuse("12514")), bare, ReasonProtoError, "no service SHOP (ORA-12514)", 0},
		{"listener full", listener(false, tnsRefuse, refuse("12519")), bare, ReasonAssertFailed, "takes no more connections", 0},
		{"no handler", listener(false, tnsRefuse, refuse("12520")), bare, ReasonAssertFailed, "or the listener cannot reach the instance", 0},
		{"instance starting", listener(false, tnsRefuse, refuse("12528")), bare, ReasonAssertFailed, "starting or restricted", 0},
		{"listener sends on", listener(false, tnsRedirect, moved), bare, ReasonOK, "node2.lan:1522", -1},
		{"a login is not sent on", listener(false, tnsRedirect, moved), login, ReasonAssertFailed, "add that address to cluster=", 0},
		{"another service", listener(false, 'P', "/1.1 400 Bad Request\r\n\r\n"), bare, ReasonProtoError, "TNS packet type 80", 0},
		{"encryption demanded", server(func(f *fakeOracle) { f.flags = 0x10 }), login, ReasonAssertFailed, "native network encryption", 0},

		{"login", server(), login, ReasonOK, "Oracle 19.0.0.0.0: login and SELECT 1 ok", -1},
		{"login 11g", server(func(f *fakeOracle) { f.kind, f.field = 0x1b25, 6 }), login, ReasonOK, "Oracle 19.0.0.0.0: login and SELECT 1 ok", -1},
		{"login 19c", server(func(f *fakeOracle) { f.field = 12 }), login, ReasonOK, "login and SELECT 1 ok", -1},
		{"password expires", server(func(f *fakeOracle) { f.warn = "ORA-28002: the password will expire within 5 days\n" }), login, ReasonOK, "expire within 5 days", -1},
		{"wrong password", server(), map[string]string{"proto": "oracle", "user": "mon", "password": "x"}, ReasonAuthError, "ORA-01017", 0},
		{"server without the password", server(func(f *fakeOracle) { f.knows = false }), login, ReasonAuthError, "did not prove", 0},
		{"10g verifier", server(func(f *fakeOracle) { f.kind = 0x939 }), login, ReasonAssertFailed, "10g password verifier", 0},
		{"10g server", server(func(f *fakeOracle) { f.field = 5 }), login, ReasonAssertFailed, "older than 11.2", 0},
		{"endless password rounds", server(func(f *fakeOracle) { f.rounds = "2000000000" }), login, ReasonProtoError, "AUTH_PBKDF2_VGEN_COUNT is not usable", 0},

		{"query", rows(2, []byte{0xc2, 13, 35, 51}), q, ReasonOK, "= 1234.5", 1234.5},
		{"negative", rows(2, []byte{0x3d, 89, 67, 51, 102}), q, ReasonOK, "= -1234.5", -1234.5},
		{"zero", rows(2, []byte{0x80}), q, ReasonOK, "= 0", 0},
		{"small", rows(2, []byte{0xc0, 6}), q, ReasonOK, "= 0.05", 0.05},
		{"text", rows(1, []byte(" 42 ")), q, ReasonOK, "= 42", 42},
		{"binary double", rows(101, []byte{0xbf, 0xd0, 0, 0, 0, 0, 0, 0}), q, ReasonOK, "= 0.25", 0.25},
		{"binary double below zero", rows(101, []byte{0x40, 0x2f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}), q, ReasonOK, "= -0.25", -0.25},
		{"boolean", rows(252, []byte{1, 1}), q, ReasonOK, "= 1", 1},
		{"date", rows(12, []byte{120, 126, 12, 24, 1, 1, 1}), q, ReasonNoData, "not a number", 0},
		{"null", rows(2, nil), q, ReasonNoData, "NULL", 0},
		{"no rows", rows(2), q, ReasonNoData, "no rows", 0},
		{"two rows", rows(2, []byte{0xc1, 2}, []byte{0xc1, 3}), q, ReasonNoData, "more than one row", 0},
		{"clob", rows(112), q, ReasonNoData, "CLOB column", 0},
		{"no table", answer(oraEnd(942, "ORA-00942: table or view does not exist\n", 24)...), q, ReasonNoData, "ORA-00942", 0},
		{"broken disk", answer(oraEnd(1578, "ORA-01578: ORACLE data block corrupted\n", 24)...), q, ReasonAssertFailed, "ORA-01578", 0},

		{"a billion columns", answer(badCols...), q, ReasonProtoError, "not one of an Oracle server", 0},
		{"a billion settings", answer(manyParams...), q, ReasonProtoError, "", 0},
		{"unknown message", answer(99), q, ReasonProtoError, "not one of an Oracle server", 0},
		{"number of 200 bytes", rows(2, bytes.Repeat([]byte{0xc1}, 200)), q, ReasonNoData, "not a number", 0},
		{"damaged number", rows(2, []byte{0xc1, 0}), q, ReasonNoData, "not a number", 0},
		{"value without end", answer(append(oraRows(1)[:len(oraRows(1))-10], append([]byte{ttcRow, 254}, bytes.Repeat([]byte{1, 200}, 700_000)...)...)...), q, ReasonProtoError, "too large", 0},
	})

	t.Run("what is sent", func(t *testing.T) {
		f := &fakeOracle{kind: 0x4815, knows: true}
		if r, _ := serveDeep(t, f.serve, q, 2*time.Second); r.Vote != VoteOK {
			t.Fatal(r.Detail)
		}
		for range 100 {
			if strings.HasSuffix(f.heard(), "bye") {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if got := f.heard(); got != "read only|SELECT n FROM t|logoff|bye" {
			t.Errorf("the session was %q", got)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if bytes.Contains(f.seen.Bytes(), []byte(deepPass)) || strings.Contains(strings.ToLower(f.seen.String()), hex.EncodeToString([]byte(deepPass))) {
			t.Error("the password is in what was sent")
		}
	})
	t.Run("a slow query is broken off", func(t *testing.T) {
		f := &fakeOracle{kind: 0x4815, knows: true, reply: func(string) []byte { return nil }}
		r, took := serveDeep(t, f.serve, q, 500*time.Millisecond)
		if r.Reason != ReasonTimeout || took > 1100*time.Millisecond {
			t.Errorf("%s after %s: %s", r.Reason, took, r.Detail)
		}
		for range 100 {
			if strings.HasSuffix(f.heard(), "break") {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Errorf("the server was not told to stop: %q", f.heard())
	})
	// After the listener's yes: peers that never come to an end.
	for name, peer := range map[string]func(net.Conn){
		"empty packets": func(c net.Conn) {
			for range 1 << 16 {
				tnsWrite(c, true, tnsData, []byte{0, 0})
			}
		},
		"control packets": func(c net.Conn) {
			for range 1 << 16 {
				tnsWrite(c, true, tnsControl, []byte{0, 9, 0, 0})
			}
		},
		"markers": func(c net.Conn) {
			for range 1 << 16 {
				tnsWrite(c, true, tnsMarker, []byte{1, 0, 1})
			}
		},
		"packet of 4 GB": func(c net.Conn) { _, _ = c.Write([]byte{0xff, 0xff, 0xff, 0xff, 6, 0, 0, 0}) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, took := serveDeep(t, func(c net.Conn) {
				_, _ = c.Read(make([]byte, 4096))
				tnsWrite(c, false, tnsAccept, tnsAcceptBody(0))
				go func() { _, _ = io.Copy(io.Discard, c) }()
				peer(c)
				time.Sleep(time.Second)
			}, login, 700*time.Millisecond)
			if r.Vote != VoteFail || r.Reason != ReasonProtoError || took > 700*time.Millisecond {
				t.Errorf("%s after %s: %s", r.Reason, took, r.Detail)
			}
		})
	}
}

// oracleTakes says what Oracle Database 23ai Free (23.26) makes of a CONNECT
// packet. The listener looks only at the frame and the service; the process
// it hands the connection to reads the rest as the version in it lays it
// out: from 315 on, the sizes of four bytes stand where version 314 already
// has its connect data. The checks up to v3.9.47 said 318 and used the old
// layout, so the database ended every one of them with TNS-12592 (bad
// packet) and an ORA-609 in its alert log. TestLiveOracle asks the real one.
func oracleTakes(p []byte) error {
	u16 := func(i int) int { return int(binary.BigEndian.Uint16(p[i:])) }
	switch {
	case len(p) < 58 || u16(0) != len(p) || p[4] != tnsConnect:
		return errors.New("not a CONNECT packet")
	case u16(24)+u16(26) != len(p):
		return errors.New("the connect data is not where the packet says")
	case !bytes.HasPrefix(p[u16(26):], []byte("(DESCRIPTION=")):
		return errors.New("no connect data")
	case u16(8) >= 315 && u16(26) < 74:
		return errors.New("TNS-12592: bad packet: the data starts inside the header of this version")
	case u16(8) >= 315 && (binary.BigEndian.Uint32(p[58:]) < 512 || binary.BigEndian.Uint32(p[58:]) > 2<<20):
		return errors.New("TNS-12592: bad packet: no packet size")
	}
	return nil
}

func TestOracleConnectPacket(t *testing.T) {
	for _, service := range []string{"FREEPDB1", "FREE", "X", strings.Repeat("s", 64)} {
		p := tnsConnectPacket(service)
		if err := oracleTakes(p); err != nil {
			t.Errorf("%s: %v", service, err)
		}
		if !bytes.Contains(p, []byte("(SERVICE_NAME="+service+")")) {
			t.Errorf("%s: the service is not asked for", service)
		}
		if n := binary.BigEndian.Uint16(p[24:]); n > 230 {
			t.Errorf("%s: %d bytes of connect data, more than fit into this packet", service, n)
		}
	}
	// The packet of v3.9.47.
	cd := "(DESCRIPTION=(CONNECT_DATA=(SERVICE_NAME=FREEPDB1)(CID=(PROGRAM=unagikuma)(HOST=unagikuma)(USER=unagikuma)))(ADDRESS=(PROTOCOL=TCP)(HOST=probe)(PORT=1521)))"
	old := make([]byte, 58, 58+len(cd))
	for i, v := range map[int]uint16{8: 318, 10: 300, 12: 0x0c41, 14: 8192, 16: 32767, 18: 0x7f08, 22: 1, 24: uint16(len(cd)), 26: 58} {
		binary.BigEndian.PutUint16(old[i:], v)
	}
	old = append(old, cd...)
	binary.BigEndian.PutUint16(old, uint16(len(old)))
	old[4] = tnsConnect
	if oracleTakes(old) == nil {
		t.Error("the packet that 23ai refuses is accepted here")
	}
}

func TestOracleQueries(t *testing.T) {
	for _, q := range []string{"SELECT 1 FROM DUAL", "SELECT count(*) FROM orders WHERE state = 'begin; no'", `SELECT "BEGIN" FROM t`,
		"SELECT (SYSDATE - max(completion_time)) * 24 FROM v$rman_backup_job_details", "SELECT round(used_percent) FROM dba_tablespace_usage_metrics WHERE tablespace_name = 'USERS';"} {
		if err := validateOraSQL(q); (err != nil) != strings.Contains(q, "begin;") {
			t.Errorf("%s: %v", q, err)
		}
	}
	for _, q := range []string{"DELETE FROM t", "BEGIN x; END", "SELECT 1 FROM DUAL; DROP TABLE t", "SELECT a.nextval FROM DUAL", "SELECT n FROM t FOR UPDATE",
		"SELECT utl_http.request('http://10.0.0.1') FROM DUAL", "SELECT sys.dbms_random.value FROM DUAL", "SELECT n FROM t@other", "SELECT n FROM t@\"other\"", "SELECT 1 /* x */ FROM DUAL",
		"SELECT * FROM (WITH FUNCTION f RETURN NUMBER IS BEGIN RETURN 1; END; SELECT f FROM DUAL)", "SELECT q'[ ' ]' || dbms_x.y || ' ' FROM DUAL", "SELECT 'a FROM DUAL", "SELECT httpuritype('x').getclob() FROM DUAL"} {
		if validateOraSQL(q) == nil {
			t.Errorf("accepted %s", q)
		}
	}
}

// oneSided is a connection that has only what a peer sent.
type oneSided struct {
	net.Conn
	r io.Reader
}

func (c oneSided) Read(b []byte) (int, error)       { return c.r.Read(b) }
func (c oneSided) Write(b []byte) (int, error)      { return len(b), nil }
func (c oneSided) SetWriteDeadline(time.Time) error { return nil }

func FuzzOracleReplies(f *testing.F) {
	f.Add(append(oraRows(2, []byte{0xc1, 2}), oraEnd(0, "", 24)...), true, byte(24))
	f.Add(oraEnd(942, "ORA-00942: x", 6), false, byte(6))
	f.Add(oraParams(0x4815, "AUTH_SESSKEY", strings.Repeat("0A", 32), "AUTH_VFR_DATA", "0102"), true, byte(12))
	f.Add([]byte{ttcPiggyback, 5, 0, 0, 1, 1, 0, 1, 3, 3, 'a', 'b', 'c', 0, 0, 0}, true, byte(12))
	f.Fuzz(func(t *testing.T, b []byte, big bool, version byte) {
		var wire bytes.Buffer
		tnsReply(&wire, b)
		for _, query := range []bool{false, true} {
			c := &oraConn{conn: oneSided{r: bytes.NewReader(wire.Bytes())}, long: true, big: big, field: min(version, oraField), newer: version >= 14}
			_ = c.send(nil)
			a, err := c.answer(query)
			if err == nil && len(a.message) > 400 {
				t.Errorf("a message of %d bytes", len(a.message))
			}
			if len(a.columns) > oraMaxColumns || a.rows > 2 {
				t.Errorf("%d columns, %d rows", len(a.columns), a.rows)
			}
			if a.params["AUTH_PBKDF2_VGEN_COUNT"] == "" { // the rounds have a test of their own
				_, _ = oraKeys(a, "p")
			}
		}
		_ = oraText(version, b)
		_ = oraNumber(b)
		_, _, _ = (&oraConn{conn: oneSided{r: bytes.NewReader(b)}, long: big}).packet()
		if q := string(b); validateOraSQL(q) == nil && strings.Contains(strings.ToLower(q), " dbms_") && !strings.ContainsAny(q, `'"`) {
			t.Errorf("accepted %q", q)
		}
	})
}
