package probe

import (
	"fmt"
	"io"
	"net"
)

// Binary protocols with a file too short for one of their own: MQTT, whose
// CONNECT is the login.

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
