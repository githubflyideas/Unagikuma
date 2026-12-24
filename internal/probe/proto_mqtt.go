package probe

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// MQTT 3.1.1. Without topic= the check ends when the broker accepts the
// connection, and the login if there is one. With topic= it subscribes and
// waits for a message, one the broker kept or one that arrives, and judges
// it: a text in it, a value in its JSON, a number. With roundtrip=yes it
// sends a message of its own to the topic and waits for that one, which
// proves that the broker takes messages and hands them on.

const (
	mqttMaxPacket  = 1 << 20 // one message
	mqttMaxBytes   = 8 << 20 // all that arrives in one check
	mqttMaxPackets = 2000
	mqttMaxTopic   = 1024
)

func mqttString(s string) []byte {
	return append([]byte{byte(len(s) >> 8), byte(len(s))}, s...)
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

func mqttPacket(head byte, body []byte) []byte {
	return append(append([]byte{head}, mqttRemaining(len(body))...), body...)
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
	if _, err := conn.Write(mqttPacket(0x10, append(vh, pl...))); err != nil {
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
	defer func() { _, _ = conn.Write([]byte{0xe0, 0}) }()
	r.Detail = "MQTT CONNACK accepted"
	topic := o.str("topic", "")
	if topic == "" {
		return r
	}
	c := &mqttConn{conn: conn, br: bufio.NewReader(conn), left: mqttMaxBytes}
	if o.on("roundtrip") {
		return c.roundtrip(topic, o, r)
	}
	m, res, ok := c.subscribe(topic, r)
	if !ok {
		return res
	}
	for m == nil {
		var err error
		if m, err = c.next(); err != nil {
			return mqttWaited(r, topic, err)
		}
	}
	return mqttJudge(*m, topic, o, r)
}

type mqttConn struct {
	conn    net.Conn
	br      *bufio.Reader
	packets int
	left    int
}

type mqttMessage struct {
	payload  []byte
	retained bool
}

var (
	errMQTT      = errors.New("the reply is not MQTT")
	errMQTTFlood = errors.New("more messages arrive than the check reads")
)

// read returns the next packet.
func (c *mqttConn) read() (byte, []byte, error) {
	if c.packets++; c.packets > mqttMaxPackets {
		return 0, nil, errMQTTFlood
	}
	head, err := c.br.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n := 0
	for shift := 0; ; shift += 7 {
		if shift > 21 { // four bytes at most
			return 0, nil, errMQTT
		}
		d, err := c.br.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n |= int(d&0x7f) << shift
		if d&0x80 == 0 {
			break
		}
	}
	if n > mqttMaxPacket {
		return 0, nil, fmt.Errorf("a message of %d bytes is more than the check reads (%d)", n, mqttMaxPacket)
	}
	if c.left -= n; c.left < 0 {
		return 0, nil, errMQTTFlood
	}
	b := make([]byte, n)
	_, err = io.ReadFull(c.br, b)
	return head, b, err
}

// next reads one packet and returns the message in it, nil for any other.
func (c *mqttConn) next() (*mqttMessage, error) {
	head, b, err := c.read()
	if err != nil {
		return nil, err
	}
	return mqttPublish(head, b)
}

// mqttPublish takes a PUBLISH apart; another packet is no message.
func mqttPublish(head byte, b []byte) (*mqttMessage, error) {
	if head>>4 != 3 {
		return nil, nil
	}
	if len(b) < 2 || len(b) < 2+int(binary.BigEndian.Uint16(b)) {
		return nil, errMQTT
	}
	b = b[2+int(binary.BigEndian.Uint16(b)):]
	if head&0x06 != 0 { // more than was subscribed for: a packet id follows
		if len(b) < 2 {
			return nil, errMQTT
		}
		b = b[2:]
	}
	return &mqttMessage{payload: b, retained: head&1 != 0}, nil
}

// subscribe asks for a topic. A broker may send a message it kept before it
// confirms the subscription; that message is returned.
func (c *mqttConn) subscribe(topic string, r Result) (*mqttMessage, Result, bool) {
	if _, err := c.conn.Write(mqttPacket(0x82, append(append([]byte{0, 1}, mqttString(topic)...), 0))); err != nil {
		return nil, protoFail(r, "SUBSCRIBE", err), false
	}
	var kept *mqttMessage
	for {
		head, b, err := c.read()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, failKeep(r, ReasonAuthError, "the MQTT broker closed the connection at the subscription to %s: the user may not read it", topic), false
			}
			return nil, protoFail(r, "SUBSCRIBE", err), false
		}
		if head>>4 == 9 {
			if len(b) != 3 {
				return nil, failKeep(r, ReasonProtoError, "SUBSCRIBE: %v", errMQTT), false
			}
			if b[2] > 2 {
				return nil, failKeep(r, ReasonAuthError, "the MQTT broker refused the subscription to %s: the user may not read it", topic), false
			}
			return kept, r, true
		}
		m, err := mqttPublish(head, b)
		if err != nil {
			return nil, protoFail(r, "SUBSCRIBE", err), false
		}
		if kept == nil {
			kept = m
		}
	}
}

// mqttWaited says why no message came.
func mqttWaited(r Result, topic string, err error) Result {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return failKeep(r, ReasonTimeout, "no message on the MQTT topic %s within the timeout", topic)
	}
	return protoFail(r, "waiting for a message", err)
}

// roundtrip sends a message and waits for it to come back.
func (c *mqttConn) roundtrip(topic string, o opts, r Result) Result {
	if _, res, ok := c.subscribe(topic, r); !ok {
		return res
	}
	text := roundtripText(o)
	begin := time.Now()
	// Quality of service 1: the broker confirms that it took the message.
	if _, err := c.conn.Write(mqttPacket(0x32, append(append(mqttString(topic), 0, 2), text...))); err != nil {
		return protoFail(r, "PUBLISH", err)
	}
	taken := false
	for {
		head, b, err := c.read()
		if err != nil {
			var ne net.Error
			switch {
			case errors.As(err, &ne) && ne.Timeout() && taken:
				return failKeep(r, ReasonAssertFailed, "the MQTT broker took the message for %s and did not deliver it: the user may not write to it, or not read it", topic)
			case errors.As(err, &ne) && ne.Timeout():
				return failKeep(r, ReasonTimeout, "the MQTT broker did not take the message for %s within the timeout", topic)
			}
			return protoFail(r, "PUBLISH", err)
		}
		if head>>4 == 4 {
			taken = true
			continue
		}
		m, err := mqttPublish(head, b)
		if err != nil {
			return protoFail(r, "PUBLISH", err)
		}
		if m != nil && !m.retained && string(m.payload) == text {
			took := ms(time.Since(begin))
			r.Detail = fmt.Sprintf("MQTT topic %s: a message was sent and received in %.1f ms", topic, took)
			return namedValues(r, map[string]float64{roundtripField: took}, roundtripField)
		}
	}
}

// mqttJudge holds a message to keyword= and json-path=, and records the
// number in it.
func mqttJudge(m mqttMessage, topic string, o opts, r Result) Result {
	r.Detail = fmt.Sprintf("MQTT topic %s: message of %d bytes", topic, len(m.payload))
	if m.retained {
		r.Detail += ", kept by the broker"
	}
	if kw := o.str("keyword", ""); kw != "" && !strings.Contains(string(m.payload), kw) {
		return failKeep(r, ReasonAssertFailed, "the message on %s does not contain %q", topic, kw)
	}
	path := o.str("json-path", "")
	if path != "" {
		if msg, good := checkJSON(m.payload, path, o); !good {
			return failKeep(r, ReasonAssertFailed, "the message on %s: %s", topic, strings.Replace(msg, "response is not", "it is not", 1))
		}
	}
	v, isNum := 0.0, false
	if path != "" {
		v, isNum = jsonNumber(m.payload, path)
	} else if f, err := strconv.ParseFloat(strings.TrimSpace(string(m.payload[:min(len(m.payload), 64)])), 64); err == nil && len(m.payload) <= 64 && finite(f) {
		v, isNum = f, true
	}
	if !isNum {
		if rulesSet(o) {
			return noData(r, "the message on %s is not a number", topic)
		}
		return r
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	r.Metrics["value"] = v
	r.Detail += ": " + strconv.FormatFloat(v, 'f', -1, 64)
	return r
}

// validateMQTT checks what the check waits for or sends.
func validateMQTT(o opts) error {
	topic, round := o.str("topic", ""), o.on("roundtrip")
	if o.has("topic") {
		if err := mqttTopic(topic); err != nil {
			return err
		}
	}
	if round && (strings.ContainsAny(topic, "+#") || strings.HasPrefix(topic, "$")) {
		return errors.New("topic must be one topic for roundtrip=yes, without + and # and not one of the broker's own ($…)")
	}
	for _, k := range []string{"keyword", "json-path", "json-expect", "json-expect-num"} {
		switch {
		case !o.has(k):
		case topic == "":
			return fmt.Errorf("%s needs topic=", k)
		case round:
			return fmt.Errorf("%s judges a message that arrives; roundtrip=yes waits for its own", k)
		case o.str(k, "") == "":
			return fmt.Errorf("%s is empty", k)
		}
	}
	return validateJSONOpts(o)
}

// mqttTopic checks a topic or a filter as the protocol defines them: + for
// one level, # for all levels below, at the end.
func mqttTopic(s string) error {
	if s == "" || len(s) > mqttMaxTopic || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return fmt.Errorf("topic must be a topic of 1 to %d bytes", mqttMaxTopic)
	}
	levels := strings.Split(s, "/")
	for i, l := range levels {
		if strings.ContainsAny(l, "+#") && (len(l) > 1 || l == "#" && i < len(levels)-1) {
			return errors.New("topic: + stands for one whole level, # for all levels at the end (sensors/+/temperature, sensors/#)")
		}
	}
	return nil
}
