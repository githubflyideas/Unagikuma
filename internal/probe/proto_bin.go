package probe

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
)

// Binary protocols with a file too short for one of their own: MQTT, whose
// CONNECT is the login, and Oracle's listener.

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
