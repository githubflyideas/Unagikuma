package probe

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// Checks that send a message through a broker and wait for it, or wait for
// one that arrives, against brokers that behave and brokers that do not.
// The real ones are asked in live_deep_test.go and live_services_test.go.

// ---- MQTT ----

// fakeMQTT accepts a client and answers what it sends: on is called with
// each packet after CONNECT and returns what the broker says to it.
func fakeMQTT(on func(head byte, body []byte) []byte) func(net.Conn) {
	return func(c net.Conn) {
		br := bufio.NewReader(c)
		for first := true; ; first = false {
			head, err := br.ReadByte()
			if err != nil {
				return
			}
			n, err := binary.ReadUvarint(br)
			if err != nil || n > 1<<16 {
				return
			}
			b := make([]byte, n)
			if _, err := io.ReadFull(br, b); err != nil {
				return
			}
			if first {
				_, _ = c.Write([]byte{0x20, 2, 0, 0})
				continue
			}
			out := on(head, b)
			if out == nil && head != 0xe0 {
				return // hangs up
			}
			_, _ = c.Write(out)
		}
	}
}

func mqttMsg(topic, payload string, flags byte) []byte {
	return mqttPacket(0x30|flags, append(mqttString(topic), payload...))
}

func TestMQTTMessages(t *testing.T) {
	suback := func(code byte, then ...byte) []byte { return append([]byte{0x90, 3, 0, 1, code}, then...) }
	says := func(b ...byte) func(net.Conn) { return fakeMQTT(func(byte, []byte) []byte { return b }) }
	message := func(payload string) func(net.Conn) { return says(suback(0, mqttMsg("s/1", payload, 1)...)...) }
	// echo is a broker that hands a message on, after noise.
	echo := func(noise []byte, ack bool, change func(string) string) func(net.Conn) {
		return fakeMQTT(func(head byte, b []byte) []byte {
			if head == 0x82 {
				return append(append([]byte{}, noise...), suback(0)...)
			}
			if head != 0x32 {
				return nil
			}
			n := int(binary.BigEndian.Uint16(b))
			out := []byte{}
			if ack {
				out = append(out, 0x40, 2, b[2+n], b[3+n])
			}
			if change != nil {
				out = append(out, mqttMsg(string(b[2:2+n]), change(string(b[4+n:])), 0)...)
			}
			return out
		})
	}
	same := func(s string) string { return s }
	topic := func(kv ...string) map[string]string {
		return deepOpts("mqtt", append([]string{"topic", "s/1"}, kv...)...)
	}
	round := topic("roundtrip", "yes")
	many := bytes.Repeat(mqttMsg("s/1", "x", 0), 3000)
	runDeep(t, []deepCase{
		{"kept message", message("21.5"), topic(), ReasonOK, "message of 4 bytes, kept by the broker: 21.5", 21.5},
		{"before the confirmation", says(append(mqttMsg("s/1", "on", 1), suback(0)...)...), topic(), ReasonOK, "message of 2 bytes", -1},
		{"arrives with an id", says(suback(1, mqttPacket(0x32, append(append(mqttString("s/1"), 0, 9), "7"...))...)...), topic(), ReasonOK, ": 7", 7},
		{"nothing comes", says(suback(0)...), topic(), ReasonTimeout, "no message on the MQTT topic s/1", 0},
		{"not allowed", says(suback(0x80)...), topic(), ReasonAuthError, "refused the subscription", 0},
		{"hangs up", says(), topic(), ReasonAuthError, "may not read it", 0},
		{"keyword", message("state: online"), topic("keyword", "online"), ReasonOK, "", -1},
		{"no keyword", message("state: offline!"), topic("keyword", "online"), ReasonAssertFailed, `does not contain "online"`, 0},
		{"json", message(`{"t":{"c":21.5},"s":"up"}`), topic("json-path", "$.t.c", "crit", "> 30"), ReasonOK, ": 21.5", 21.5},
		{"json text", message(`{"s":"up"}`), topic("json-path", "$.s", "json-expect", "up"), ReasonOK, "", -1},
		{"json other text", message(`{"s":"down"}`), topic("json-path", "$.s", "json-expect", "up"), ReasonAssertFailed, `$.s is "down", expected "up"`, 0},
		{"json number", message(`{"n":9}`), topic("json-path", "$.n", "json-expect-num", "< 5"), ReasonAssertFailed, "expected", 0},
		{"no json", message("plain"), topic("json-path", "$.s"), ReasonAssertFailed, "is not valid JSON", 0},
		{"rule and no number", message("online"), topic("crit", "> 30"), ReasonNoData, "not a number", 0},

		{"round trip", echo(nil, true, same), round, ReasonOK, "a message was sent and received in", -1},
		{"round trip through noise", echo(append(mqttMsg("s/1", "old", 1), mqttMsg("s/1", "another's", 0)...), true, same), round, ReasonOK, "sent and received", -1},
		{"round trip, own text", echo(mqttMsg("s/1", "ping", 1), true, same), topic("roundtrip", "yes", "message", "ping"), ReasonOK, "sent and received", -1},
		{"taken and not delivered", echo(nil, true, nil), round, ReasonAssertFailed, "did not deliver it", 0},
		{"never taken", echo(nil, false, nil), round, ReasonTimeout, "did not take the message", 0},
		{"delivered changed", echo(nil, true, strings.ToUpper), round, ReasonAssertFailed, "did not deliver it", 0},
		{"hangs up at the message", fakeMQTT(func(head byte, _ []byte) []byte {
			if head == 0x82 {
				return suback(0)
			}
			return nil
		}), round, ReasonProtoError, "closed the connection", 0},

		{"length without end", says(0x30, 0xff, 0xff, 0xff, 0xff, 0xff), topic(), ReasonProtoError, "not MQTT", 0},
		{"message of 200 MB", says(0x30, 0xff, 0xff, 0xff, 0x5f), topic(), ReasonProtoError, "more than the check reads", 0},
		{"topic longer than its packet", says(suback(0, 0x30, 3, 0xff, 0xff, 'x')...), topic(), ReasonProtoError, "not MQTT", 0},
		{"short confirmation", says(0x90, 2, 0, 1), topic(), ReasonProtoError, "not MQTT", 0},
		{"messages without end", echo(append(append([]byte{}, many...), many...), true, nil), round, ReasonProtoError, "more messages arrive", 0},
	})
}

// ---- AMQP ----

func TestAMQPRoundtrip(t *testing.T) {
	const declare, consume, publish = 50<<16 | 10, 60<<16 | 20, 60<<16 | 40
	// broker is one that carries a message through its queue; change says
	// what it makes of it.
	broker := func(change func(string) []byte) func(net.Conn) {
		return func(c net.Conn) {
			a, b := net.Pipe()
			defer a.Close()
			go fakeAMQP("PLAIN", map[uint32][]byte{
				declare: amqpFrame(1, 1, append(amqpM(50, 11), append(amqpShort("amq.gen-1"), 0, 0, 0, 0, 0, 0, 0, 0)...)),
				consume: amqpFrame(1, 1, append(amqpM(60, 21), amqpShort("ctag")...)),
			})(b)
			go func() { _, _ = io.Copy(c, a) }()
			head := make([]byte, 8)
			if _, err := io.ReadFull(c, head); err != nil {
				return
			}
			_, _ = a.Write(head)
			for {
				var fh [7]byte
				if _, err := io.ReadFull(c, fh[:]); err != nil {
					return
				}
				p := make([]byte, binary.BigEndian.Uint32(fh[3:])+1)
				if _, err := io.ReadFull(c, p); err != nil {
					return
				}
				switch {
				case fh[0] == 1 && binary.BigEndian.Uint32(p) == declare && p[4+2+1+int(p[6])] != 4|8:
					t.Errorf("the queue is declared with %b, want exclusive and auto-delete", p[4+2+1+int(p[6])])
				case fh[0] == 1 && binary.BigEndian.Uint32(p) == publish:
					if !bytes.Contains(p, []byte("\x09amq.gen-1")) {
						t.Errorf("published to %q", p)
					}
					continue
				case fh[0] == 2:
					continue
				case fh[0] == 3:
					_, _ = c.Write(change(string(p[:len(p)-1])))
					continue
				}
				_, _ = a.Write(append(fh[:], p...))
			}
		}
	}
	deliver := func(size int, parts ...string) []byte {
		args := append(amqpShort("ctag"), 0, 0, 0, 0, 0, 0, 0, 1, 0, 0)
		out := amqpFrame(1, 1, append(amqpM(60, 60), append(args, amqpShort("amq.gen-1")...)...))
		out = append(out, amqpFrame(2, 1, append(binary.BigEndian.AppendUint64([]byte{0, 60, 0, 0}, uint64(size)), 0, 0))...)
		for _, p := range parts {
			out = append(out, amqpFrame(3, 1, []byte(p))...)
		}
		return out
	}
	round := deepOpts("amqp", "roundtrip", "yes")
	runDeep(t, []deepCase{
		{"round trip", broker(func(s string) []byte { return deliver(len(s), s) }), round, ReasonOK, "virtual host /; a message was sent and received in", -1},
		{"in two parts", broker(func(s string) []byte { return deliver(len(s), s[:5], s[5:]) }), round, ReasonOK, "sent and received", -1},
		{"another message", broker(func(s string) []byte { return deliver(len(s), strings.Repeat("x", len(s))) }), round, ReasonProtoError, "is not the one sent", 0},
		{"another size", broker(func(s string) []byte { return deliver(1<<40, s) }), round, ReasonProtoError, "is not the one sent", 0},
		{"parts without end", broker(func(s string) []byte {
			return append(deliver(len(s)), bytes.Repeat(amqpFrame(3, 1, nil), 100)...)
		}), round, ReasonProtoError, "is not the one sent", 0},
		{"returned", broker(func(string) []byte {
			return amqpFrame(1, 1, append(amqpM(60, 50, 1, 0x38), append(amqpShort("NO_ROUTE"), 0, 0)...))
		}), round, ReasonAssertFailed, "returned the message", 0},
		{"not allowed", broker(func(string) []byte {
			return amqpFrame(1, 1, append(amqpM(20, 40, 0x01, 0x93), append(amqpShort("ACCESS_REFUSED - write access"), 0, 0, 0, 0)...))
		}), round, ReasonAuthError, "ACCESS_REFUSED - write access", 0},
		{"swallowed", broker(func(string) []byte { return nil }), round, ReasonTimeout, "no reply in time", 0},
	})
}

// ---- Kafka ----

// kafkaLog is a broker that leads some partitions of the topic orders and
// keeps what is written to them.
type kafkaLog struct {
	leads   map[int32]bool
	code    int16                            // for writing
	read    int16                            // for reading
	records func(batch []byte, n int) []byte // what the n-th fetch returns, nil for what was written
	wrote   [][]byte
	fetches int
}

func (k *kafkaLog) reply(t *testing.T) func(int16, []byte, []byte) []byte {
	return func(api int16, corr, body []byte) []byte {
		rd := &kafkaReader{b: body}
		out := append([]byte{}, corr...)
		u32 := func(v int32) { out = binary.BigEndian.AppendUint32(out, uint32(v)) }
		switch api {
		case 0:
			if transaction, acks := rd.i16(), rd.i16(); transaction != -1 || acks != -1 {
				t.Error("a message has to be confirmed by all replicas, and outside a transaction")
			}
			rd.i32()
			rd.count()
			topic := rd.str()
			rd.count()
			part, batch := rd.i32(), rd.bytes()
			if rd.err != nil || topic != "orders" {
				t.Errorf("the request to write is malformed: %v, %q", rd.err, topic)
			}
			if sum := binary.BigEndian.Uint32(batch[17:]); sum != crc32.Checksum(batch[21:], crc32.MakeTable(crc32.Castagnoli)) {
				t.Error("the checksum of the batch is wrong")
			}
			code := k.code
			if !k.leads[part] {
				code = 6
			} else if code == 0 {
				k.wrote = append(k.wrote, batch)
			}
			u32(1)
			out = append(out, kafkaString("orders")...)
			u32(1)
			u32(part)
			out = binary.BigEndian.AppendUint16(out, uint16(code))
			out = binary.BigEndian.AppendUint64(out, 41)
			out = append(out, make([]byte, 8+8+4)...)
		case 1:
			rd.skip(4 + 4 + 4 + 4 + 1)
			rd.count()
			rd.str()
			rd.count()
			part, offset := rd.i32(), rd.i64()
			if offset != 41 {
				t.Errorf("read from offset %d, want the one the broker named", offset)
			}
			batch := binary.BigEndian.AppendUint64(nil, 41)
			if len(k.wrote) > 0 {
				batch = append(batch, k.wrote[len(k.wrote)-1][8:]...)
			}
			k.fetches++
			if k.records != nil {
				batch = k.records(batch, k.fetches)
			}
			u32(0)
			u32(1)
			out = append(out, kafkaString("orders")...)
			u32(1)
			u32(part)
			out = binary.BigEndian.AppendUint16(out, uint16(k.read))
			out = append(out, make([]byte, 16)...)
			u32(-1) // no transactions
			out = append(out, kafkaBytes(batch)...)
		}
		return append(binary.BigEndian.AppendUint32(nil, uint32(len(out))), out...)
	}
}

func TestKafkaRoundtrip(t *testing.T) {
	meta := kafkaMeta7(3, 0, "orders", [][3]int{{0, 3, 3}, {1, 3, 3}, {1, 3, 3}, {2, 3, 3}})
	serve := func(k *kafkaLog, apis map[int16]int16) func(net.Conn) {
		if apis == nil {
			apis = map[int16]int16{0: 11, 1: 17, 3: 12, 17: 1, 36: 2, 18: 4}
		}
		answer := k.reply(t)
		f := &fakeKafka{metadata: meta, mechs: []string{"PLAIN"}, apis: apis}
		f.replyTo = func(api int16, corr, body []byte) []byte {
			if api > 1 {
				return nil
			}
			return answer(api, corr, body)
		}
		return f.serve
	}
	leads := func(p ...int32) map[int32]bool {
		m := map[int32]bool{}
		for _, x := range p {
			m[x] = true
		}
		return m
	}
	round := deepOpts("kafka", "topic", "orders", "roundtrip", "yes")
	cut := func(b []byte, _ int) []byte { return b[:len(b)-5] }
	runDeep(t, []deepCase{
		{"round trip", serve(&kafkaLog{leads: leads(0)}, nil), round, ReasonOK, "a message was written and read in", -1},
		{"led by the last broker asked", serve(&kafkaLog{leads: leads(3)}, nil), round, ReasonOK, "written and read", -1},
		{"own text", serve(&kafkaLog{leads: leads(0)}, nil), deepOpts("kafka", "topic", "orders", "roundtrip", "yes", "message", `{"check":true}`), ReasonOK, "written and read", -1},
		{"leads nothing", serve(&kafkaLog{leads: leads()}, nil), round, ReasonAssertFailed, "leads no partition", 0},
		{"replicas missing", serve(&kafkaLog{leads: leads(0), code: 19}, nil), round, ReasonAssertFailed, "not enough replicas are in sync", 0},
		{"may not write", serve(&kafkaLog{leads: leads(0), code: 29}, nil), round, ReasonAuthError, "did not take the message", 0},
		{"may not read", serve(&kafkaLog{leads: leads(0), read: 29}, nil), round, ReasonAuthError, "does not let it be read", 0},
		{"there at the third time", serve(&kafkaLog{leads: leads(0), records: func(b []byte, n int) []byte {
			if n < 3 {
				return nil
			}
			return b
		}}, nil), round, ReasonOK, "written and read", -1},
		{"never there", serve(&kafkaLog{leads: leads(0), records: func([]byte, int) []byte { return nil }}, nil), round, ReasonAssertFailed, "did not return it", 0},
		{"another message", serve(&kafkaLog{leads: leads(0), records: func(b []byte, _ int) []byte { return bytes.Replace(b, []byte("check"), []byte("chick"), 1) }}, nil), round, ReasonAssertFailed, "another message", 0},
		{"packed by the topic", serve(&kafkaLog{leads: leads(0), records: func(b []byte, _ int) []byte { b[22] |= 2; return b }}, nil), round, ReasonOK, "written and read", -1},
		{"cut off", serve(&kafkaLog{leads: leads(0), records: cut}, nil), round, ReasonAssertFailed, "did not return it", 0},
		{"a billion records", serve(&kafkaLog{leads: leads(0), records: func(b []byte, _ int) []byte { copy(b[57:], []byte{0x3f, 0xff, 0xff, 0xff}); b[61] = 0; return b }}, nil), round, ReasonProtoError, "malformed", 0},
		{"no version in common", serve(&kafkaLog{leads: leads(0)}, map[int16]int16{0: 2, 1: 3, 3: 7, 17: 1, 36: 0}), round, ReasonProtoError, "no version of writing", 0},
	})
	// Nothing is written unless it is asked for, and then once.
	k := &kafkaLog{leads: leads(0)}
	serveDeep(t, serve(k, nil), deepOpts("kafka", "topic", "orders"), time.Second)
	if len(k.wrote) != 0 {
		t.Error("a check without roundtrip=yes wrote a message")
	}
	serveDeep(t, serve(k, nil), round, time.Second)
	if len(k.wrote) != 1 {
		t.Errorf("%d messages were written, want 1", len(k.wrote))
	}
}

func TestRoundtripSettings(t *testing.T) {
	for _, o := range []map[string]string{
		{"proto": "amqp", "roundtrip": "yes"}, deepOpts("amqp", "roundtrip", "maybe"), deepOpts("amqp", "roundtrip", "yes", "message", "x"),
		deepOpts("amqp", "queue", "q", "field", "roundtrip"), deepOpts("amqp", "queue", "q", "crit", "roundtrip > 5"), deepOpts("amqp", "roundtrip", "yes", "field", "messages"),
		{"proto": "kafka", "roundtrip": "yes"}, deepOpts("kafka", "topic", "t", "message", "x"), deepOpts("kafka", "topic", "t", "crit", "roundtrip > 5"),
		deepOpts("kafka", "topic", "t", "roundtrip", "yes", "message", strings.Repeat("x", 1025)), deepOpts("kafka", "topic", "t", "roundtrip", "yes", "message", ""),
		{"proto": "mqtt", "roundtrip": "yes"}, {"proto": "mqtt", "topic": ""}, {"proto": "mqtt", "topic": "a#"}, {"proto": "mqtt", "topic": "#/a"}, {"proto": "mqtt", "topic": "a+/b"}, {"proto": "mqtt", "topic": "a\x00"},
		{"proto": "mqtt", "topic": strings.Repeat("t", 1025)}, {"proto": "mqtt", "topic": "a/+", "roundtrip": "yes"}, {"proto": "mqtt", "topic": "$SYS/x", "roundtrip": "yes"},
		{"proto": "mqtt", "keyword": "x"}, {"proto": "mqtt", "topic": "t", "keyword": "x", "roundtrip": "yes"}, {"proto": "mqtt", "topic": "t", "keyword": ""}, {"proto": "mqtt", "topic": "t", "json-expect": "x"},
		{"proto": "mqtt", "topic": "t", "json-path": "$["}, {"proto": "mqtt", "topic": "t", "json-path": "$.a", "json-expect-num": "many"}, {"proto": "mqtt", "crit": "> 5"},
		{"proto": "redis", "roundtrip": "yes"}, {"proto": "smtp", "topic": "t"}, {"proto": "kafka", "keyword": "x"}, {"roundtrip": "yes"},
	} {
		if Validate(Spec{Type: "TCP", Target: "10.0.0.1:1", Opts: o}) == nil {
			t.Errorf("accepted %.150v", o)
		}
	}
	for _, c := range []struct {
		o    map[string]string
		unit string
	}{
		{deepOpts("amqp", "roundtrip", "yes", "crit", "> 200ms"), "ms"}, {deepOpts("amqp", "queue", "q", "roundtrip", "yes", "crit", "messages > 100 or roundtrip > 1s"), ""},
		{deepOpts("kafka", "topic", "t", "roundtrip", "yes", "message", "ping", "field", "roundtrip", "warn", "> 0.5s"), "ms"}, {deepOpts("kafka", "topic", "t"), ""},
		{map[string]string{"proto": "mqtt", "topic": "a/+/b/#", "keyword": "x"}, ""}, {map[string]string{"proto": "mqtt", "topic": "$SYS/broker/uptime", "json-path": "$.a", "crit": "> 5"}, ""},
		{map[string]string{"proto": "mqtt", "topic": "t", "roundtrip": "yes", "warn": "> 100ms"}, "ms"},
	} {
		s := Spec{Type: "TCP", Target: "10.0.0.1:1", Opts: c.o}
		if err := Validate(s); err != nil {
			t.Errorf("refused %v: %v", c.o, err)
		}
		if got := ValueUnit(s); got != c.unit {
			t.Errorf("%v judges a number in %q, want %q", c.o, got, c.unit)
		}
	}
}

func FuzzBrokerMessages(f *testing.F) {
	f.Add(append(binary.BigEndian.AppendUint64(nil, 41), kafkaRecord("x", time.Now())[8:]...), int64(41))
	f.Add(mqttMsg("a", "b", 0), int64(0))
	f.Fuzz(func(t *testing.T, b []byte, offset int64) {
		if text, _, found, _ := kafkaFindRecord(b, offset); found && len(text) > len(b) {
			t.Errorf("%d bytes out of %d", len(text), len(b))
		}
		if len(b) > 0 {
			if m, err := mqttPublish(b[0], b[1:]); err == nil && m != nil {
				_ = mqttJudge(*m, "t", opts{"json-path": "$.a"}, Result{Vote: VoteOK})
				_ = mqttJudge(*m, "t", opts{"crit": "> 1"}, Result{Vote: VoteOK})
			}
		}
		_ = mqttTopic(string(b))
	})
}
