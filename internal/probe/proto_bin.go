package probe

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"strings"
)

// Binary protocols: MQTT, AMQP, MongoDB, Kafka, SQL Server and Oracle.
// Each speaks only as far as the service's own first exchange: enough to
// show a real server of that kind answers, never a login or a query
// (except MQTT, whose CONNECT is the login).

const maxFrame = 1 << 20

// ---- MQTT 3.1.1 ----

func mqttString(s string) []byte {
	return append([]byte{byte(len(s) >> 8), byte(len(s))}, s...)
}

func mqttCheck(conn net.Conn, o opts, r Result) Result {
	// Protocol name, level 4, flags (set below), keep-alive 30 s.
	vh := append(mqttString("MQTT"), 4, 0x02, 0, 30)
	pl := mqttString("unagikuma-" + fmt.Sprintf("%x", randBytes(4)))
	flags := byte(0x02)
	if o.has("user") {
		flags |= 0x80
		pl = append(pl, mqttString(o.str("user", ""))...)
	}
	if o.has("password") {
		flags |= 0x40
		if !o.has("user") {
			return failKeep(r, ReasonConfig, "MQTT password needs user=")
		}
		pl = append(pl, mqttString(o.str("password", ""))...)
	}
	vh[7] = flags
	body := append(vh, pl...)
	pkt := append([]byte{0x10}, mqttRemaining(len(body))...)
	pkt = append(pkt, body...)
	if _, err := conn.Write(pkt); err != nil {
		return protoFail(r, "CONNECT", err)
	}
	ack := make([]byte, 4)
	if _, err := io.ReadFull(conn, ack); err != nil {
		return protoFail(r, "CONNACK", err)
	}
	if ack[0] != 0x20 || ack[1] != 2 {
		return failKeep(r, ReasonProtoError, "not an MQTT server: the reply to CONNECT is %x", ack)
	}
	switch rc := ack[3]; rc {
	case 0:
	case 4, 5:
		return failKeep(r, ReasonAuthError, "MQTT broker refused the login (return code %d)", rc)
	default:
		return failKeep(r, ReasonProtoError, "MQTT broker refused the connection (return code %d)", rc)
	}
	_, _ = conn.Write([]byte{0xe0, 0})
	r.Detail = "MQTT CONNACK accepted"
	return r
}

func mqttRemaining(n int) []byte {
	var b []byte
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		b = append(b, d)
		if n == 0 {
			return b
		}
	}
}

// ---- AMQP 0-9-1 ----

func amqpCheck(conn net.Conn, r Result) Result {
	if _, err := conn.Write([]byte("AMQP\x00\x00\x09\x01")); err != nil {
		return protoFail(r, "protocol header", err)
	}
	h := make([]byte, 7)
	if _, err := io.ReadFull(conn, h); err != nil {
		return protoFail(r, "connection.start", err)
	}
	if bytes.HasPrefix(h, []byte("AMQP")) {
		return failKeep(r, ReasonProtoError, "AMQP broker does not accept 0-9-1 (it proposes %d-%d-%d)", h[5], h[6], 0)
	}
	size := binary.BigEndian.Uint32(h[3:])
	if h[0] != 1 || binary.BigEndian.Uint16(h[1:]) != 0 || size < 4 || size > 1<<16 {
		return failKeep(r, ReasonProtoError, "not an AMQP broker: the reply to the protocol header is %x", h)
	}
	body := make([]byte, size+1)
	if _, err := io.ReadFull(conn, body); err != nil {
		return protoFail(r, "connection.start", err)
	}
	if binary.BigEndian.Uint16(body) != 10 || binary.BigEndian.Uint16(body[2:]) != 10 || body[size] != 0xce {
		return failKeep(r, ReasonProtoError, "AMQP broker did not answer connection.start")
	}
	r.Detail = fmt.Sprintf("AMQP connection.start (version %d-%d)", body[4], body[5])
	return r
}

// ---- MongoDB ----

// bsonField returns the type and raw value of a top-level field.
func bsonField(doc []byte, name string) (byte, []byte, bool) {
	if len(doc) < 5 || int(binary.LittleEndian.Uint32(doc)) > len(doc) {
		return 0, nil, false
	}
	b := doc[4:]
	for len(b) > 1 {
		t := b[0]
		end := bytes.IndexByte(b[1:], 0)
		if end < 0 {
			return 0, nil, false
		}
		key := string(b[1 : 1+end])
		b = b[2+end:]
		var n int
		switch t {
		case 0x01, 0x09, 0x11, 0x12:
			n = 8
		case 0x10:
			n = 4
		case 0x08:
			n = 1
		case 0x02:
			if len(b) < 4 {
				return 0, nil, false
			}
			n = 4 + int(binary.LittleEndian.Uint32(b))
		case 0x03, 0x04:
			if len(b) < 4 {
				return 0, nil, false
			}
			n = int(binary.LittleEndian.Uint32(b))
		default:
			return 0, nil, false
		}
		if n < 0 || n > len(b) {
			return 0, nil, false
		}
		if key == name {
			return t, b[:n], true
		}
		b = b[n:]
	}
	return 0, nil, false
}

func bsonNumber(t byte, v []byte) (float64, bool) {
	switch {
	case t == 0x01 && len(v) == 8:
		return math.Float64frombits(binary.LittleEndian.Uint64(v)), true
	case t == 0x10 && len(v) == 4:
		return float64(int32(binary.LittleEndian.Uint32(v))), true
	case t == 0x12 && len(v) == 8:
		return float64(int64(binary.LittleEndian.Uint64(v))), true
	case t == 0x08 && len(v) == 1:
		return float64(v[0]), true
	}
	return 0, false
}

func mongoCheck(conn net.Conn, r Result) Result {
	// {isMaster: 1, $db: "admin"} as an OP_MSG: every server since 3.6 answers it.
	cstr := func(s string) []byte { return append([]byte(s), 0) }
	doc := []byte{0, 0, 0, 0}
	doc = append(doc, 0x10)
	doc = append(doc, cstr("isMaster")...)
	doc = append(doc, 1, 0, 0, 0)
	doc = append(doc, 0x02)
	doc = append(doc, cstr("$db")...)
	doc = append(doc, 6, 0, 0, 0)
	doc = append(doc, cstr("admin")...)
	doc = append(doc, 0)
	binary.LittleEndian.PutUint32(doc, uint32(len(doc)))
	msg := make([]byte, 16, 16+5+len(doc))
	msg = append(msg, 0, 0, 0, 0, 0) // flags, section kind 0
	msg = append(msg, doc...)
	binary.LittleEndian.PutUint32(msg[0:], uint32(len(msg)))
	binary.LittleEndian.PutUint32(msg[4:], 1)
	binary.LittleEndian.PutUint32(msg[12:], 2013)
	if _, err := conn.Write(msg); err != nil {
		return protoFail(r, "isMaster", err)
	}
	h := make([]byte, 16)
	if _, err := io.ReadFull(conn, h); err != nil {
		return protoFail(r, "isMaster", err)
	}
	n := int(binary.LittleEndian.Uint32(h))
	if n < 16+5 || n > maxFrame || binary.LittleEndian.Uint32(h[12:]) != 2013 {
		return failKeep(r, ReasonProtoError, "not a MongoDB server: the reply is not an OP_MSG")
	}
	body := make([]byte, n-16)
	if _, err := io.ReadFull(conn, body); err != nil {
		return protoFail(r, "isMaster", err)
	}
	if body[4] != 0 {
		return failKeep(r, ReasonProtoError, "MongoDB reply has an unexpected section")
	}
	reply := body[5:]
	t, v, found := bsonField(reply, "ok")
	okv, isNum := bsonNumber(t, v)
	if !found || !isNum {
		return failKeep(r, ReasonProtoError, "not a MongoDB server: the reply has no ok field")
	}
	if okv != 1 {
		reason := ReasonProtoError
		if ct, cv, ok := bsonField(reply, "code"); ok {
			if c, _ := bsonNumber(ct, cv); c == 13 || c == 18 {
				reason = ReasonAuthError
			}
		}
		msg := "MongoDB answered ok: 0"
		if st, sv, ok := bsonField(reply, "errmsg"); ok && st == 0x02 && len(sv) > 5 {
			msg += ": " + oneLine(string(sv[4:len(sv)-1]))
		}
		return failKeep(r, reason, "%s", msg)
	}
	r.Detail = "MongoDB hello ok"
	if wt, wv, ok := bsonField(reply, "maxWireVersion"); ok {
		if w, ok := bsonNumber(wt, wv); ok {
			r.Detail = fmt.Sprintf("MongoDB hello ok (wire version %d)", int(w))
		}
	}
	return r
}

// ---- Kafka ----

func kafkaCheck(conn net.Conn, r Result) Result {
	corr := binary.BigEndian.Uint32(randBytes(4)) &^ (1 << 31)
	client := "unagikuma"
	req := make([]byte, 4, 64)
	req = binary.BigEndian.AppendUint16(req, 18) // ApiVersions
	req = binary.BigEndian.AppendUint16(req, 0)
	req = binary.BigEndian.AppendUint32(req, corr)
	req = binary.BigEndian.AppendUint16(req, uint16(len(client)))
	req = append(req, client...)
	binary.BigEndian.PutUint32(req, uint32(len(req)-4))
	if _, err := conn.Write(req); err != nil {
		return protoFail(r, "ApiVersions", err)
	}
	h := make([]byte, 4)
	if _, err := io.ReadFull(conn, h); err != nil {
		return protoFail(r, "ApiVersions", err)
	}
	n := int(binary.BigEndian.Uint32(h))
	if n < 10 || n > maxFrame {
		return failKeep(r, ReasonProtoError, "not a Kafka broker: the reply has length %d", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(conn, b); err != nil {
		return protoFail(r, "ApiVersions", err)
	}
	if binary.BigEndian.Uint32(b) != corr {
		return failKeep(r, ReasonProtoError, "not a Kafka broker: the correlation id does not match")
	}
	if code := int16(binary.BigEndian.Uint16(b[4:])); code != 0 {
		return failKeep(r, ReasonProtoError, "Kafka broker answered ApiVersions with error code %d", code)
	}
	count := int(int32(binary.BigEndian.Uint32(b[6:])))
	if count < 0 || 10+count*6 > len(b) {
		return failKeep(r, ReasonProtoError, "Kafka ApiVersions reply is malformed")
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	r.Metrics["kafka.apis"] = float64(count)
	r.Detail = fmt.Sprintf("Kafka ApiVersions: %d APIs", count)
	return r
}

// ---- SQL Server (TDS pre-login) ----

func mssqlCheck(conn net.Conn, r Result) Result {
	// Options: VERSION, ENCRYPTION (not requested), INSTOPT, THREADID, MARS.
	type opt struct {
		token byte
		data  []byte
	}
	list := []opt{{0, []byte{0x10, 0, 0, 0, 0, 0}}, {1, []byte{0}}, {2, []byte{0}}, {3, []byte{0, 0, 0, 0}}, {4, []byte{0}}}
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
	pkt := []byte{0x12, 0x01, 0, 0, 0, 0, 1, 0}
	binary.BigEndian.PutUint16(pkt[2:], uint16(8+len(pl)))
	pkt = append(pkt, pl...)
	if _, err := conn.Write(pkt); err != nil {
		return protoFail(r, "pre-login", err)
	}
	h := make([]byte, 8)
	if _, err := io.ReadFull(conn, h); err != nil {
		return protoFail(r, "pre-login", err)
	}
	n := int(binary.BigEndian.Uint16(h[2:]))
	if h[0] != 0x04 || n < 8+6 || n > 4096 {
		return failKeep(r, ReasonProtoError, "not a SQL Server: the reply to pre-login is %x", h)
	}
	body := make([]byte, n-8)
	if _, err := io.ReadFull(conn, body); err != nil {
		return protoFail(r, "pre-login", err)
	}
	r.Detail = "SQL Server pre-login answered"
	// The VERSION option, when present, carries major.minor.build.
	for i := 0; i+5 <= len(body) && body[i] != 0xff; i += 5 {
		off, l := int(binary.BigEndian.Uint16(body[i+1:])), int(binary.BigEndian.Uint16(body[i+3:]))
		if body[i] == 0 && l >= 4 && off+l <= len(body) {
			v := body[off : off+l]
			r.Detail = fmt.Sprintf("SQL Server %d.%d.%d", v[0], v[1], binary.BigEndian.Uint16(v[2:]))
			break
		}
	}
	return r
}

// ---- Oracle (TNS) ----

func oracleCheck(conn net.Conn, o opts, r Result) Result {
	service := o.str("service", "ORCL")
	cd := "(DESCRIPTION=(CONNECT_DATA=(SERVICE_NAME=" + service + ")(CID=(PROGRAM=unagikuma)(HOST=unagikuma)(USER=unagikuma)))" +
		"(ADDRESS=(PROTOCOL=TCP)(HOST=" + "probe" + ")(PORT=1521)))"
	const offset = 58
	pkt := make([]byte, offset, offset+len(cd))
	binary.BigEndian.PutUint16(pkt[8:], 318)     // version
	binary.BigEndian.PutUint16(pkt[10:], 300)    // lowest compatible version
	binary.BigEndian.PutUint16(pkt[12:], 0x0c41) // service options
	binary.BigEndian.PutUint16(pkt[14:], 8192)   // SDU
	binary.BigEndian.PutUint16(pkt[16:], 32767)  // TDU
	binary.BigEndian.PutUint16(pkt[18:], 0x7f08) // protocol characteristics
	binary.BigEndian.PutUint16(pkt[22:], 1)      // hardware one
	binary.BigEndian.PutUint16(pkt[24:], uint16(len(cd)))
	binary.BigEndian.PutUint16(pkt[26:], offset)
	binary.BigEndian.PutUint32(pkt[28:], 0xffff) // max receivable data
	pkt[32], pkt[33] = 0x41, 0x41                // connect flags
	pkt = append(pkt, cd...)
	binary.BigEndian.PutUint16(pkt, uint16(len(pkt)))
	pkt[4] = 1 // CONNECT
	if _, err := conn.Write(pkt); err != nil {
		return protoFail(r, "CONNECT", err)
	}
	h := make([]byte, 8)
	if _, err := io.ReadFull(conn, h); err != nil {
		return protoFail(r, "TNS reply", err)
	}
	n := int(binary.BigEndian.Uint16(h))
	if n < 8 || n > 4096 {
		return failKeep(r, ReasonProtoError, "not an Oracle listener: the reply has length %d", n)
	}
	body := make([]byte, n-8)
	if _, err := io.ReadFull(conn, body); err != nil {
		return protoFail(r, "TNS reply", err)
	}
	switch h[4] {
	case 2: // ACCEPT
		r.Detail = "Oracle listener accepted the connection"
		if len(body) >= 2 {
			r.Detail = fmt.Sprintf("Oracle listener accepted (TNS version %d)", binary.BigEndian.Uint16(body))
		}
		return r
	case 5: // REDIRECT
		r.Detail = "Oracle listener redirected the connection"
		return r
	case 4: // REFUSE
		why := ""
		if len(body) > 4 {
			why = ": " + oneLine(strings.Trim(string(body[4:]), "\x00 "))
		}
		return failKeep(r, ReasonProtoError, "Oracle listener refused the connection%s (set service= to a service it offers)", why)
	}
	return failKeep(r, ReasonProtoError, "not an Oracle listener: TNS packet type %d", h[4])
}
