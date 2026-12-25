package probe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// AMQP 0-9-1 (RabbitMQ, LavinMQ, Qpid). Without credentials the check ends
// at connection.start, which shows that a broker answers. With user= it
// signs in (SASL PLAIN), opens the virtual host, and with queue= asks for
// that queue with a passive declaration, which creates nothing and takes no
// message: how many messages wait, and how many consumers there are. With
// roundtrip=yes it sends a message through a queue of its own, which only
// this connection sees and which ends with it.

const (
	amqpFrameMax  = 128 << 10 // what is offered; the broker's frames stay below it
	amqpMaxFrames = 32        // frames read in one check
)

// amqpFields are the numbers of a queue that value rules can judge.
var amqpFields = []string{"messages", "consumers", roundtripField}

func amqpCheck(conn net.Conn, o opts, r Result) Result {
	if _, err := conn.Write([]byte("AMQP\x00\x00\x09\x01")); err != nil {
		return protoFail(r, "protocol header", err)
	}
	h := make([]byte, 7)
	if _, err := io.ReadFull(conn, h); err != nil {
		return protoFail(r, "connection.start", err)
	}
	if string(h[:4]) == "AMQP" {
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
	if amqpMethod(body) != 10<<16|10 || body[size] != 0xce {
		return failKeep(r, ReasonProtoError, "AMQP broker did not answer connection.start")
	}
	if size < 6 {
		return failKeep(r, ReasonProtoError, "AMQP broker sent a short connection.start")
	}
	r.Detail = fmt.Sprintf("AMQP connection.start (version %d-%d)", body[4], body[5])
	if !o.has("user") {
		return r
	}
	c := &amqpConn{conn: conn, o: o}
	return c.login(body[6:size], r)
}

type amqpConn struct {
	conn   net.Conn
	o      opts
	frames int
	open   bool // the channel
}

// amqpMethod is a method's class and number as one figure (0 for none).
func amqpMethod(p []byte) uint32 {
	if len(p) < 4 {
		return 0
	}
	return binary.BigEndian.Uint32(p)
}

func amqpShort(s string) []byte { return append([]byte{byte(len(s))}, s...) }

func amqpLong(s string) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(s))), s...)
}

// amqpFrameOf is one frame: a method (1), the head (2) or the body (3) of a
// message.
func amqpFrameOf(typ byte, channel uint16, body []byte) []byte {
	b := binary.BigEndian.AppendUint16([]byte{typ}, channel)
	b = binary.BigEndian.AppendUint32(b, uint32(len(body)))
	return append(append(b, body...), 0xce)
}

func amqpMethodOf(class, method uint16, args []byte) []byte {
	return append(binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, class), method), args...)
}

// send writes one method frame.
func (c *amqpConn) send(channel uint16, class, method uint16, args []byte) error {
	_, err := c.conn.Write(amqpFrameOf(1, channel, amqpMethodOf(class, method, args)))
	return err
}

// errAMQP is a reply that is not AMQP.
var errAMQP = errors.New("the reply is not an AMQP method")

// frame returns the next frame; heartbeats are passed over.
func (c *amqpConn) frame() (byte, []byte, error) {
	for {
		if c.frames++; c.frames > amqpMaxFrames {
			return 0, nil, errors.New("too many frames")
		}
		var h [7]byte
		if _, err := io.ReadFull(c.conn, h[:]); err != nil {
			return 0, nil, err
		}
		n := binary.BigEndian.Uint32(h[3:])
		if n > amqpFrameMax {
			return 0, nil, errAMQP
		}
		b := make([]byte, n+1)
		if _, err := io.ReadFull(c.conn, b); err != nil {
			return 0, nil, err
		}
		if b[n] != 0xce {
			return 0, nil, errAMQP
		}
		if h[0] != 8 {
			return h[0], b[:n], nil
		}
	}
}

// read returns the next method.
func (c *amqpConn) read() ([]byte, error) {
	typ, b, err := c.frame()
	if err == nil && (typ != 1 || len(b) < 4) {
		err = errAMQP
	}
	return b, err
}

// expect reads the next method and returns its arguments when it is the
// one awaited; a close says why the broker refused.
func (c *amqpConn) expect(class, method uint16, what string, r Result) ([]byte, Result, bool) {
	p, err := c.read()
	if err != nil {
		return nil, protoFail(r, what, err), false
	}
	switch m := amqpMethod(p); m {
	case uint32(class)<<16 | uint32(method):
		return p[4:], r, true
	case 10<<16 | 50, 20<<16 | 40: // connection.close, channel.close
		code, text := amqpClose(p[4:])
		return nil, amqpRefused(r, what, code, text), false
	default:
		return nil, failKeep(r, ReasonProtoError, "%s: the broker answered with method %d.%d", what, m>>16, m&0xffff), false
	}
}

// amqpClose reads the code and the text of a close method.
func amqpClose(b []byte) (int, string) {
	if len(b) < 3 || len(b) < 3+int(b[2]) {
		return 0, ""
	}
	return int(binary.BigEndian.Uint16(b)), string(b[3 : 3+int(b[2])])
}

// amqpRefused names what a close means at this point of the check.
func amqpRefused(r Result, what string, code int, text string) Result {
	switch {
	case what == "login" && (code == 403 || code == 0):
		return failKeep(r, ReasonAuthError, "AMQP broker refused the login: %s", text)
	case what == "vhost", code == 403:
		return failKeep(r, ReasonAuthError, "AMQP broker refused the %s: %s (%d)", what, text, code)
	}
	return failKeep(r, ReasonAssertFailed, "AMQP broker: %s (%d)", text, code)
}

// login answers connection.start; args are what follows its version.
func (c *amqpConn) login(args []byte, r Result) Result {
	mechs := ""
	if len(args) >= 4 { // the server's properties, then its mechanisms
		if n := binary.BigEndian.Uint32(args); uint64(n)+8 <= uint64(len(args)) {
			rest := args[4+n:]
			if m := binary.BigEndian.Uint32(rest); uint64(m)+4 <= uint64(len(rest)) {
				mechs = string(rest[4 : 4+m])
			}
		}
	}
	if !strings.Contains(" "+mechs+" ", " PLAIN ") {
		return failKeep(r, ReasonAuthError, "the AMQP broker does not offer PLAIN sign-in (it offers %s)", mechs)
	}
	// Told that the client understands it, the broker says why it refuses a
	// login; else it only closes the connection.
	caps := append(amqpShort("authentication_failure_close"), 't', 1)
	props := append(amqpShort("product"), 'S')
	props = append(props, amqpLong("unagikuma")...)
	props = append(append(props, amqpShort("capabilities")...), 'F')
	props = append(props, amqpLong(string(caps))...)
	a := amqpLong(string(props))
	a = append(a, amqpShort("PLAIN")...)
	a = append(a, amqpLong("\x00"+c.o.str("user", "")+"\x00"+c.o.str("password", ""))...)
	a = append(a, amqpShort("en_US")...)
	if err := c.send(0, 10, 11, a); err != nil {
		return protoFail(r, "login", err)
	}
	p, res, ok := c.expect(10, 30, "login", r) // connection.tune
	if !ok {
		if res.Reason == ReasonProtoError && strings.Contains(res.Detail, "closed the connection") {
			return failKeep(r, ReasonAuthError, "AMQP broker closed the connection at the login: wrong user or password, or no access")
		}
		return res
	}
	if len(p) < 8 {
		return failKeep(r, ReasonProtoError, "AMQP broker sent a short connection.tune")
	}
	frameMax := binary.BigEndian.Uint32(p[2:])
	if frameMax == 0 || frameMax > amqpFrameMax {
		frameMax = amqpFrameMax
	}
	tune := binary.BigEndian.AppendUint16(nil, 1) // one channel
	tune = binary.BigEndian.AppendUint32(tune, frameMax)
	tune = binary.BigEndian.AppendUint16(tune, 0) // no heartbeats: the check is over soon
	if err := c.send(0, 10, 31, tune); err != nil {
		return protoFail(r, "login", err)
	}
	vhost := c.o.str("vhost", "/")
	if err := c.send(0, 10, 40, append(amqpShort(vhost), 0, 0)); err != nil {
		return protoFail(r, "vhost", err)
	}
	if _, res, ok = c.expect(10, 41, "vhost", r); !ok {
		return res
	}
	defer c.close()
	r.Detail = "AMQP login ok, virtual host " + vhost
	if q := c.o.str("queue", ""); q != "" {
		if r = c.queue(q, r); r.Vote != VoteOK {
			return r
		}
	}
	if c.o.on("roundtrip") {
		return c.roundtrip(r)
	}
	return r
}

// channel opens the one channel of the check.
func (c *amqpConn) channel(r Result) (Result, bool) {
	if c.open {
		return r, true
	}
	if err := c.send(1, 20, 10, []byte{0}); err != nil {
		return protoFail(r, "channel", err), false
	}
	_, res, ok := c.expect(20, 11, "channel", r)
	c.open = ok
	return res, ok
}

// queue asks for one queue without creating it.
func (c *amqpConn) queue(name string, r Result) Result {
	if res, ok := c.channel(r); !ok {
		return res
	}
	a := append([]byte{0, 0}, amqpShort(name)...)
	a = append(a, 1)          // passive
	a = append(a, 0, 0, 0, 0) // no arguments
	if err := c.send(1, 50, 10, a); err != nil {
		return protoFail(r, "queue", err)
	}
	p, res, ok := c.expect(50, 11, "queue", r)
	if !ok {
		return res
	}
	if len(p) < 1 || len(p) < 1+int(p[0])+8 {
		return failKeep(r, ReasonProtoError, "AMQP broker sent a short queue.declare-ok")
	}
	n := p[1+int(p[0]):]
	vals := map[string]float64{"messages": float64(binary.BigEndian.Uint32(n)), "consumers": float64(binary.BigEndian.Uint32(n[4:]))}
	r.Detail = fmt.Sprintf("AMQP queue %s: %d messages ready, %d consumers", name, uint32(vals["messages"]), uint32(vals["consumers"]))
	return namedValues(r, vals, judgedField(c.o, "amqp"))
}

// roundtrip sends a message to a queue of its own and receives it.
func (c *amqpConn) roundtrip(r Result) Result {
	if res, ok := c.channel(r); !ok {
		return res
	}
	// The broker names the queue; exclusive and auto-delete end it with the
	// connection, whatever becomes of the check.
	if err := c.send(1, 50, 10, []byte{0, 0, 0, 4 | 8, 0, 0, 0, 0}); err != nil {
		return protoFail(r, "temporary queue", err)
	}
	p, res, ok := c.expect(50, 11, "temporary queue", r)
	if !ok {
		if res.Reason == ReasonTimeout {
			// It says nothing: the nodes that are left wait for the others.
			res.Detail = "the AMQP broker created no queue in time; a RabbitMQ cluster that has lost its majority answers like this"
		}
		return res
	}
	if len(p) < 1 || p[0] == 0 || len(p) < 1+int(p[0]) {
		return failKeep(r, ReasonProtoError, "AMQP broker sent a short queue.declare-ok")
	}
	name := string(p[1 : 1+int(p[0])])
	a := append([]byte{0, 0}, amqpShort(name)...)
	if err := c.send(1, 60, 20, append(a, 0, 2, 0, 0, 0, 0)); err != nil { // no confirmation of what is received
		return protoFail(r, "consumer", err)
	}
	if _, res, ok = c.expect(60, 21, "consumer", r); !ok {
		return res
	}
	text := roundtripText(c.o)
	begin := time.Now()
	pub := append(append([]byte{0, 0, 0}, amqpShort(name)...), 1) // to the queue itself; returned when it cannot be
	msg := amqpFrameOf(1, 1, amqpMethodOf(60, 40, pub))
	head := append(binary.BigEndian.AppendUint64([]byte{0, 60, 0, 0}, uint64(len(text))), 0, 0)
	msg = append(append(msg, amqpFrameOf(2, 1, head)...), amqpFrameOf(3, 1, []byte(text))...)
	if _, err := c.conn.Write(msg); err != nil {
		return protoFail(r, "message", err)
	}
	if _, res, ok = c.expect(60, 60, "message", r); !ok {
		if strings.Contains(res.Detail, "method 60.50") {
			return failKeep(r, ReasonAssertFailed, "the AMQP broker returned the message: it could not be delivered to the temporary queue")
		}
		return res
	}
	typ, b, err := c.frame()
	if err == nil && (typ != 2 || len(b) < 12 || binary.BigEndian.Uint64(b[4:]) != uint64(len(text))) {
		err = errors.New("the message that came back is not the one sent")
	}
	for got := ""; err == nil && got != text; {
		if typ, b, err = c.frame(); err != nil {
			break
		}
		if got += string(b); typ != 3 || len(b) == 0 || !strings.HasPrefix(text, got) {
			err = errors.New("the message that came back is not the one sent")
		}
	}
	if err != nil {
		return protoFail(r, "message", err)
	}
	took := ms(time.Since(begin))
	r.Detail += fmt.Sprintf("; a message was sent and received in %.1f ms", took)
	return namedValues(r, map[string]float64{roundtripField: took}, judgedField(c.o, "amqp"))
}

// close says goodbye; the answer is not waited for.
func (c *amqpConn) close() {
	a := binary.BigEndian.AppendUint16(nil, 200)
	a = append(a, amqpShort("bye")...)
	_ = c.send(0, 10, 50, append(a, 0, 0, 0, 0))
}

// namedValues records the numbers a check read: each under its name, for
// conditions that name them, and the one the monitor judges.
func namedValues(r Result, vals map[string]float64, field string) Result {
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	for k, v := range vals {
		r.Metrics["app."+k] = v
	}
	if v, ok := vals[field]; ok {
		r.Metrics["value"] = v
	}
	return r
}
