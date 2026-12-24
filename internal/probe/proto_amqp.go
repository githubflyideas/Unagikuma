package probe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
)

// AMQP 0-9-1 (RabbitMQ, LavinMQ, Qpid). Without credentials the check ends
// at connection.start, which shows that a broker answers. With user= it
// signs in (SASL PLAIN), opens the virtual host, and with queue= asks for
// that queue with a passive declaration, which creates nothing and takes no
// message: how many messages wait, and how many consumers there are.

const (
	amqpFrameMax  = 128 << 10 // what is offered; the broker's frames stay below it
	amqpMaxFrames = 32        // frames read in one check
)

// amqpFields are the numbers of a queue that value rules can judge.
var amqpFields = []string{"messages", "consumers"}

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

// send writes one method frame.
func (c *amqpConn) send(channel uint16, class, method uint16, args []byte) error {
	b := []byte{1}
	b = binary.BigEndian.AppendUint16(b, channel)
	b = binary.BigEndian.AppendUint32(b, uint32(4+len(args)))
	b = binary.BigEndian.AppendUint16(b, class)
	b = binary.BigEndian.AppendUint16(b, method)
	b = append(append(b, args...), 0xce)
	_, err := c.conn.Write(b)
	return err
}

// errAMQP is a reply that is not AMQP.
var errAMQP = errors.New("the reply is not an AMQP method")

// read returns the next method; heartbeats are passed over.
func (c *amqpConn) read() ([]byte, error) {
	for {
		if c.frames++; c.frames > amqpMaxFrames {
			return nil, errors.New("too many frames")
		}
		var h [7]byte
		if _, err := io.ReadFull(c.conn, h[:]); err != nil {
			return nil, err
		}
		n := binary.BigEndian.Uint32(h[3:])
		if n > amqpFrameMax {
			return nil, errAMQP
		}
		b := make([]byte, n+1)
		if _, err := io.ReadFull(c.conn, b); err != nil {
			return nil, err
		}
		if b[n] != 0xce {
			return nil, errAMQP
		}
		switch {
		case h[0] == 8:
			continue
		case h[0] != 1 || n < 4:
			return nil, errAMQP
		}
		return b[:n], nil
	}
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
		return c.queue(q, r)
	}
	return r
}

// queue asks for one queue without creating it.
func (c *amqpConn) queue(name string, r Result) Result {
	if err := c.send(1, 20, 10, []byte{0}); err != nil {
		return protoFail(r, "channel", err)
	}
	if _, res, ok := c.expect(20, 11, "channel", r); !ok {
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
	return namedValues(r, vals, c.o.str("field", "messages"))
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
