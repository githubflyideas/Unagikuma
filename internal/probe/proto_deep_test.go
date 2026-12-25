package probe

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"hash"
	"io"
	"math"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

// The checks that sign in to a broker or a database and read a value from
// it, against servers that behave and servers that do not: silent, slow,
// endless, lying about lengths, or not who they say they are. The same
// checks run against the real services in live_deep_test.go.

const deepPass = "s3cret-Pa55"

// serveDeep runs handler for every connection and checks opts against it,
// with the check's own timeout.
func serveDeep(t *testing.T, handler func(net.Conn), opts map[string]string, timeout time.Duration) (Result, time.Duration) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _ = c.SetDeadline(time.Now().Add(10 * time.Second)); handler(c) }()
		}
	}()
	start := time.Now()
	r := Run(context.Background(), Spec{Type: "TCP", Target: ln.Addr().String(), Opts: opts, Timeout: timeout})
	if strings.Contains(r.Detail, deepPass) {
		t.Errorf("the password is in the result: %s", r.Detail)
	}
	return r, time.Since(start)
}

func deepOpts(proto string, kv ...string) map[string]string {
	o := map[string]string{"proto": proto, "user": "mon", "password": deepPass}
	for i := 0; i+1 < len(kv); i += 2 {
		o[kv[i]] = kv[i+1]
	}
	return o
}

type deepCase struct {
	name   string
	serve  func(net.Conn)
	opts   map[string]string
	reason string // ReasonOK for a pass
	detail string
	value  float64
}

func runDeep(t *testing.T, cases []deepCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			const timeout = 700 * time.Millisecond
			r, took := serveDeep(t, c.serve, c.opts, timeout)
			if (r.Vote == VoteOK) != (c.reason == ReasonOK) || r.Reason != c.reason {
				t.Fatalf("got %s/%s: %s; want %s", r.Vote, r.Reason, r.Detail, c.reason)
			}
			if !strings.Contains(r.Detail, c.detail) {
				t.Errorf("detail %q lacks %q", r.Detail, c.detail)
			}
			if c.reason == ReasonOK && c.value >= 0 && r.Metrics["value"] != c.value {
				t.Errorf("value %v, want %v (%s)", r.Metrics["value"], c.value, r.Detail)
			}
			if took > timeout+600*time.Millisecond {
				t.Errorf("the check took %s, its timeout is %s", took, timeout)
			}
		})
	}
}

// Servers no protocol should survive on: each must end the check in time.
func silent(c net.Conn) { _, _ = io.Copy(io.Discard, c) }
func drip(c net.Conn) { // a byte now and then keeps no check alive
	go func() { _, _ = io.Copy(io.Discard, c) }()
	for {
		if _, err := c.Write([]byte{0}); err != nil {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
}
func flood(c net.Conn) {
	go func() { _, _ = io.Copy(io.Discard, c) }()
	b := bytes.Repeat([]byte{0xff}, 1<<16)
	for {
		if _, err := c.Write(b); err != nil {
			return
		}
	}
}

func TestDeepSurvivesBadPeers(t *testing.T) {
	for _, p := range []string{"amqp", "kafka", "mongodb", "mssql", "oracle", "mqtt"} {
		for name, peer := range map[string]func(net.Conn){"silent": silent, "drip": drip, "flood": flood, "closes": func(net.Conn) {}} {
			t.Run(p+" "+name, func(t *testing.T) {
				t.Parallel()
				r, took := serveDeep(t, peer, deepOpts(p), 500*time.Millisecond)
				if r.Vote != VoteFail || (r.Reason != ReasonTimeout && r.Reason != ReasonProtoError) {
					t.Errorf("%s/%s: %s", r.Vote, r.Reason, r.Detail)
				}
				if took > 1100*time.Millisecond {
					t.Errorf("took %s", took)
				}
			})
		}
	}
}

// ---- AMQP ----

func amqpFrame(typ byte, ch uint16, body []byte) []byte {
	b := append([]byte{typ}, byte(ch>>8), byte(ch))
	b = binary.BigEndian.AppendUint32(b, uint32(len(body)))
	return append(append(b, body...), 0xce)
}

func amqpM(class, method uint16, args ...byte) []byte {
	return append(binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, class), method), args...)
}

// fakeAMQP walks through the exchange; replies overrides the answer to a
// method of the client by class<<16|method.
func fakeAMQP(mechs string, replies map[uint32][]byte) func(net.Conn) {
	return func(c net.Conn) {
		h := make([]byte, 8)
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		start := amqpM(10, 10, 0, 9, 0, 0, 0, 0)
		start = append(append(start, amqpLong(mechs)...), amqpLong("en_US")...)
		_, _ = c.Write(amqpFrame(1, 0, start))
		for {
			var fh [7]byte
			if _, err := io.ReadFull(c, fh[:]); err != nil {
				return
			}
			p := make([]byte, binary.BigEndian.Uint32(fh[3:])+1)
			if _, err := io.ReadFull(c, p); err != nil {
				return
			}
			m := binary.BigEndian.Uint32(p)
			if r, ok := replies[m]; ok {
				_, _ = c.Write(r)
				continue
			}
			switch m {
			case 10<<16 | 11: // start-ok
				if !bytes.Contains(p, []byte("\x00mon\x00"+deepPass)) {
					_, _ = c.Write(amqpFrame(1, 0, append(amqpM(10, 50, 0x01, 0x93), append(amqpShort("ACCESS_REFUSED"), 0, 0, 0, 0)...)))
					return
				}
				_, _ = c.Write(amqpFrame(1, 0, amqpM(10, 30, 7, 255, 0, 2, 0, 0, 0, 60)))
			case 10<<16 | 40:
				_, _ = c.Write(amqpFrame(1, 0, amqpM(10, 41, 0)))
			case 20<<16 | 10:
				_, _ = c.Write(amqpFrame(1, 1, amqpM(20, 11, 0, 0, 0, 0)))
			case 50<<16 | 10:
				if p[4+2+1+int(p[6])]&1 == 0 {
					panic("the declaration is not passive: it would create the queue")
				}
				_, _ = c.Write(amqpFrame(1, 1, append(amqpM(50, 11), append(amqpShort("orders"), 0, 0, 0, 42, 0, 0, 0, 3)...)))
			}
		}
	}
}

func TestAMQPDeep(t *testing.T) {
	const declare = 50<<16 | 10
	runDeep(t, []deepCase{
		{"login", fakeAMQP("PLAIN AMQPLAIN", nil), deepOpts("amqp"), ReasonOK, "virtual host /", -1},
		{"queue", fakeAMQP("PLAIN", nil), deepOpts("amqp", "queue", "orders"), ReasonOK, "42 messages ready, 3 consumers", 42},
		{"consumers", fakeAMQP("PLAIN", nil), deepOpts("amqp", "queue", "orders", "field", "consumers"), ReasonOK, "", 3},
		{"wrong password", fakeAMQP("PLAIN", nil), map[string]string{"proto": "amqp", "user": "mon", "password": "x"}, ReasonAuthError, "refused the login", 0},
		{"no plain", fakeAMQP("EXTERNAL", nil), deepOpts("amqp"), ReasonAuthError, "EXTERNAL", 0},
		{"heartbeats without end", fakeAMQP("PLAIN", map[uint32][]byte{declare: bytes.Repeat(amqpFrame(8, 0, nil), 200)}), deepOpts("amqp", "queue", "orders"), ReasonProtoError, "too many frames", 0},
		{"huge frame", fakeAMQP("PLAIN", map[uint32][]byte{declare: {1, 0, 1, 0x7f, 0xff, 0xff, 0xff}}), deepOpts("amqp", "queue", "orders"), ReasonProtoError, "not an AMQP method", 0},
		{"no frame end", fakeAMQP("PLAIN", map[uint32][]byte{declare: append(amqpFrame(1, 1, amqpM(50, 11))[:11], 0)}), deepOpts("amqp", "queue", "orders"), ReasonProtoError, "not an AMQP method", 0},
		{"name longer than its frame", fakeAMQP("PLAIN", map[uint32][]byte{declare: amqpFrame(1, 1, amqpM(50, 11, 255, 'a'))}), deepOpts("amqp", "queue", "orders"), ReasonProtoError, "short queue.declare-ok", 0},
		{"short tune", fakeAMQP("PLAIN", map[uint32][]byte{10<<16 | 11: amqpFrame(1, 0, amqpM(10, 30, 0))}), deepOpts("amqp"), ReasonProtoError, "short connection.tune", 0},
		{"no such queue", fakeAMQP("PLAIN", map[uint32][]byte{declare: amqpFrame(1, 1, append(amqpM(20, 40, 0x01, 0x94), append(amqpShort("NOT_FOUND - no queue"), 0, 0, 0, 0)...))}), deepOpts("amqp", "queue", "orders"), ReasonAssertFailed, "NOT_FOUND", 0},
		{"close text longer than its frame", fakeAMQP("PLAIN", map[uint32][]byte{declare: amqpFrame(1, 1, amqpM(20, 40, 0x01, 0x94, 200, 'x'))}), deepOpts("amqp", "queue", "orders"), ReasonAssertFailed, "(0)", 0},
	})
}

// ---- SCRAM, the server's side ----

type scramServer struct {
	hash        func() hash.Hash
	pass        string
	iter        int
	bare, first string
	lie         bool // signs with another password: it does not know this one
}

func (s *scramServer) mac(key []byte, m string) []byte {
	h := hmac.New(s.hash, key)
	h.Write([]byte(m))
	return h.Sum(nil)
}

func (s *scramServer) challenge(clientFirst string) string {
	s.bare = strings.TrimPrefix(clientFirst, "n,,")
	_, nonce, _ := strings.Cut(s.bare, ",r=")
	s.first = "r=" + nonce + "srv,s=" + base64.StdEncoding.EncodeToString([]byte("saltsalt")) + ",i=" + big.NewInt(int64(s.iter)).String()
	return s.first
}

// finish returns the server's last message; ok is whether the proof holds.
func (s *scramServer) finish(final string) (string, bool) {
	without, proof, _ := strings.Cut(final, ",p=")
	auth := s.bare + "," + s.first + "," + without
	salted, _ := pbkdf2.Key(s.hash, s.pass, []byte("saltsalt"), s.iter, s.hash().Size())
	clientKey := s.mac(salted, "Client Key")
	h := s.hash()
	h.Write(clientKey)
	sig := s.mac(h.Sum(nil), auth)
	for i := range sig {
		sig[i] ^= clientKey[i]
	}
	ok := base64.StdEncoding.EncodeToString(sig) == proof
	if s.lie {
		salted, _ = pbkdf2.Key(s.hash, "another", []byte("saltsalt"), s.iter, s.hash().Size())
		ok = true
	}
	return "v=" + base64.StdEncoding.EncodeToString(s.mac(s.mac(salted, "Server Key"), auth)), ok
}

func TestSCRAMRefusesABadServer(t *testing.T) {
	c := newSCRAM(sha256.New, "a,b=c", "p")
	if f := c.clientFirst(); !strings.HasPrefix(f, "n,,n=a=2Cb=3Dc,r=") {
		t.Errorf("the name is not escaped: %s", f)
	}
	for _, m := range []string{"", "r=other,s=c2FsdA==,i=4096", "r=" + c.nonce + ",s=c2FsdA==,i=4096", // the server added nothing
		"r=" + c.nonce + "x,s=c2FsdA==,i=0", "r=" + c.nonce + "x,s=c2FsdA==,i=999999999", "r=" + c.nonce + "x,s=!,i=4096", "r=" + c.nonce + "x,i=4096"} {
		if _, err := c.clientFinal(m); err == nil {
			t.Errorf("accepted %q", m)
		}
	}
	if c.verify("v=" + base64.StdEncoding.EncodeToString(make([]byte, 32))) {
		t.Error("a signature is accepted before the exchange")
	}
}

// ---- Kafka ----

type fakeKafka struct {
	scram    *scramServer
	metadata []byte // the body after the correlation id
	apis     map[int16]int16
	mechs    []string
	reply    func(api int16, corr []byte) []byte // overrides, with its length
	replyTo  func(api int16, corr, body []byte) []byte
	asked    chan []byte
}

func (f *fakeKafka) serve(c net.Conn) {
	step := 0
	for {
		var l [4]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return
		}
		req := make([]byte, binary.BigEndian.Uint32(l[:]))
		if _, err := io.ReadFull(c, req); err != nil {
			return
		}
		api, corr := int16(binary.BigEndian.Uint16(req)), req[4:8]
		body := req[10+int(binary.BigEndian.Uint16(req[8:])):]
		if f.reply != nil {
			if b := f.reply(api, corr); b != nil {
				_, _ = c.Write(b)
				continue
			}
		}
		if f.replyTo != nil {
			if b := f.replyTo(api, corr, body); b != nil {
				_, _ = c.Write(b)
				continue
			}
		}
		out := append([]byte{}, corr...)
		switch api {
		case 18:
			apis := f.apis
			if apis == nil {
				apis = map[int16]int16{3: 12, 17: 1, 36: 2, 18: 4}
			}
			out = binary.BigEndian.AppendUint32(append(out, 0, 0), uint32(len(apis)))
			for k, v := range apis {
				out = append(out, byte(k>>8), byte(k), 0, 0, byte(v>>8), byte(v))
			}
		case 17:
			mech := string(body[2:])
			code := byte(33)
			for _, m := range f.mechs {
				if m == mech {
					code = 0
				}
			}
			out = binary.BigEndian.AppendUint32(append(out, 0, code), uint32(len(f.mechs)))
			for _, m := range f.mechs {
				out = append(out, kafkaString(m)...)
			}
		case 36:
			token := string(body[4:])
			code, msg, answer := byte(0), "", ""
			switch {
			case f.scram == nil:
				if token != "\x00mon\x00"+deepPass {
					code, msg = 58, "Invalid username or password"
				}
			case step == 0:
				answer = f.scram.challenge(token)
				step++
			default:
				var ok bool
				if answer, ok = f.scram.finish(token); !ok {
					code, msg, answer = 58, "", ""
				}
			}
			out = append(append(append(out, 0, code), kafkaString(msg)...), kafkaBytes([]byte(answer))...)
		case 3:
			if f.asked != nil {
				f.asked <- body
			}
			out = append(out, f.metadata...)
		}
		_, _ = c.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(out))), out...))
	}
}

// kafkaMeta7 is a metadata reply of version 7: brokers, and topics given as
// error code, name and per partition its leader, replicas and in-sync ones.
func kafkaMeta7(brokers int, topics ...any) []byte {
	u32 := func(b []byte, v int) []byte { return binary.BigEndian.AppendUint32(b, uint32(int32(v))) }
	b := u32(u32(nil, 0), brokers)
	for i := range brokers {
		b = append(u32(append(u32(b, i), kafkaString("b.example")...), 9092), 0xff, 0xff)
	}
	b = u32(append(b, kafkaString("cluster")...), 0)
	b = u32(b, len(topics)/3)
	for i := 0; i < len(topics); i += 3 {
		b = append(append(append(b, 0, byte(topics[i].(int))), kafkaString(topics[i+1].(string))...), 0)
		parts := topics[i+2].([][3]int)
		b = u32(b, len(parts))
		for n, p := range parts {
			b = u32(u32(u32(append(b, 0, 0), n), p[0]), 1)
			for _, k := range p[1:] {
				b = u32(b, k)
				for j := range k {
					b = u32(b, j)
				}
			}
			b = u32(b, 0)
		}
	}
	return b
}

func TestKafkaDeep(t *testing.T) {
	healthy := kafkaMeta7(3, 0, "orders", [][3]int{{0, 3, 3}, {1, 3, 3}})
	sick := kafkaMeta7(2, 0, "orders", [][3]int{{0, 3, 2}, {-1, 3, 0}, {1, 3, 3}})
	plain := func(meta []byte) func(net.Conn) { return (&fakeKafka{metadata: meta, mechs: []string{"PLAIN"}}).serve }
	scram := func(s scramServer) func(net.Conn) {
		return func(c net.Conn) {
			one := s
			(&fakeKafka{metadata: healthy, mechs: []string{"SCRAM-SHA-256"}, scram: &one}).serve(c)
		}
	}
	good := scramServer{hash: sha256.New, pass: deepPass, iter: 4096}
	liar, slow := good, good
	liar.lie, slow.iter = true, 1<<30
	lies := func(n int) []byte { return binary.BigEndian.AppendUint32([]byte{0, 0, 0, 0}, uint32(n)) }
	sized := func(n uint32) func(net.Conn) {
		return (&fakeKafka{mechs: []string{"PLAIN"}, reply: func(api int16, corr []byte) []byte {
			if api != 3 {
				return nil
			}
			return append(binary.BigEndian.AppendUint32(nil, n), corr...)
		}}).serve
	}
	runDeep(t, []deepCase{
		{"plain", plain(healthy), deepOpts("kafka"), ReasonOK, "3 brokers", 3},
		{"topic", plain(healthy), deepOpts("kafka", "topic", "orders"), ReasonOK, "2 partitions, 0 without a leader", 0},
		{"no leader", plain(sick), deepOpts("kafka", "topic", "orders"), ReasonAssertFailed, "1 of 3 partitions have no leader", 0},
		{"judged by a rule", plain(sick), deepOpts("kafka", "topic", "orders", "field", "offline", "crit", ">1"), ReasonOK, "1 without a leader, 2 under-replicated", 1},
		{"a rule about something else", plain(sick), deepOpts("kafka", "topic", "orders", "field", "under_replicated", "warn", ">9"), ReasonAssertFailed, "have no leader", 0},
		{"all topics", plain(sick), deepOpts("kafka", "field", "offline"), ReasonOK, "all topics: 3 partitions", 1},
		{"no topic", plain(kafkaMeta7(1, 3, "orders", [][3]int{})), deepOpts("kafka", "topic", "orders"), ReasonAssertFailed, "no topic orders", 0},
		{"not allowed", plain(kafkaMeta7(1, 29, "orders", [][3]int{})), deepOpts("kafka", "topic", "orders"), ReasonAuthError, "may not describe", 0},
		{"wrong password", plain(healthy), map[string]string{"proto": "kafka", "user": "mon", "password": "x"}, ReasonAuthError, "Invalid username", 0},
		{"mechanism not offered", plain(healthy), deepOpts("kafka", "mechanism", "scram-sha-512"), ReasonAuthError, "it offers plain", 0},
		{"scram", scram(good), deepOpts("kafka", "mechanism", "scram-sha-256"), ReasonOK, "3 brokers", 3},
		{"scram wrong password", scram(good), map[string]string{"proto": "kafka", "user": "mon", "password": "x", "mechanism": "scram-sha-256"}, ReasonAuthError, "wrong user or password", 0},
		{"scram impostor", scram(liar), deepOpts("kafka", "mechanism", "scram-sha-256"), ReasonAuthError, "does not know the password", 0},
		{"scram that asks for years of work", scram(slow), deepOpts("kafka", "mechanism", "scram-sha-256"), ReasonProtoError, "bad server-first", 0},
		{"brokers without end", plain(lies(1 << 30)), deepOpts("kafka"), ReasonProtoError, "too many items", 0},
		{"brokers that are not there", plain(lies(1000)), deepOpts("kafka"), ReasonProtoError, "middle of a field", 0},
		{"huge reply", sized(1 << 31), deepOpts("kafka"), ReasonProtoError, "not a Kafka broker", 0},
		{"reply longer than what comes", sized(4 << 20), deepOpts("kafka"), ReasonTimeout, "no reply in time", 0},
		{"old broker", (&fakeKafka{mechs: []string{"PLAIN"}, apis: map[int16]int16{3: 2, 17: 1, 36: 0}}).serve, deepOpts("kafka"), ReasonProtoError, "0.11", 0},
		{"no sasl", (&fakeKafka{apis: map[int16]int16{3: 7}}).serve, deepOpts("kafka"), ReasonAuthError, "does not offer a sign-in", 0},
	})
	// The topic is asked for by name, and never created by asking.
	f := &fakeKafka{metadata: healthy, mechs: []string{"PLAIN"}, asked: make(chan []byte, 1)}
	serveDeep(t, f.serve, deepOpts("kafka", "topic", "orders"), time.Second)
	if got, want := <-f.asked, append(append([]byte{0, 0, 0, 1}, kafkaString("orders")...), 0); !bytes.Equal(got, want) {
		t.Errorf("metadata request %x, want %x", got, want)
	}
}

// ---- MongoDB ----

type fakeMongo struct {
	hello   *bsonDoc
	scram   *scramServer
	replies map[string][]byte // by command name
	short   bool              // no skipEmptyExchange: one step more
}

func okDoc() *bsonDoc { return (&bsonDoc{}).f64("ok", 1) }

func (d *bsonDoc) f64(k string, v float64) *bsonDoc {
	return d.add(0x01, k, binary.LittleEndian.AppendUint64(nil, math.Float64bits(v)))
}

func (f *fakeMongo) serve(c net.Conn) {
	for {
		h := make([]byte, 16)
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		b := make([]byte, binary.LittleEndian.Uint32(h)-16)
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		cmd := b[5:]
		name := string(cmd[5 : 5+bytes.IndexByte(cmd[5:], 0)])
		reply, over := f.replies[name]
		if !over {
			switch name {
			case "isMaster":
				reply = f.hello.f64("ok", 1).bytes()
			case "saslStart", "saslContinue":
				_, v, _ := bsonField(cmd, "payload")
				switch in := string(v[5:]); {
				case name == "saslStart":
					reply = okDoc().i32("conversationId", 7).flag("done", false).bin("payload", []byte(f.scram.challenge(in))).bytes()
				case in == "":
					reply = okDoc().i32("conversationId", 7).flag("done", true).bin("payload", nil).bytes()
				default:
					sig, ok := f.scram.finish(in)
					if !ok {
						reply = (&bsonDoc{}).f64("ok", 0).i32("code", 18).str("errmsg", "Authentication failed.").bytes()
						break
					}
					reply = okDoc().i32("conversationId", 7).flag("done", !f.short).bin("payload", []byte(sig)).bytes()
				}
			case "serverStatus":
				reply = okDoc().doc("connections", (&bsonDoc{}).i32("current", 12).i64("totalCreated", 1<<40).bytes()).bytes()
			case "count":
				reply = okDoc().i32("n", 5).bytes()
			}
		}
		out := make([]byte, 16, 21+len(reply))
		out = append(append(out, 0, 0, 0, 0, 0), reply...)
		binary.LittleEndian.PutUint32(out, uint32(len(out)))
		binary.LittleEndian.PutUint32(out[12:], 2013)
		_, _ = c.Write(out)
	}
}

func TestMongoDeep(t *testing.T) {
	srv := func(s scramServer, short bool, replies map[string][]byte) func(net.Conn) {
		return func(c net.Conn) {
			one := s
			mechs := (&bsonDoc{}).str("0", "SCRAM-SHA-256").bytes()
			hello := (&bsonDoc{}).flag("ismaster", true).str("setName", "rs0").i32("maxWireVersion", 25).add(0x04, "saslSupportedMechs", mechs)
			(&fakeMongo{hello: hello, scram: &one, short: short, replies: replies}).serve(c)
		}
	}
	good := scramServer{hash: sha256.New, pass: deepPass, iter: 4096}
	liar := good
	liar.lie = true
	refused := (&bsonDoc{}).f64("ok", 0).i32("code", 13).str("errmsg", "not authorized on admin").bytes()
	lying := okDoc().str("x", "y").bytes()
	binary.LittleEndian.PutUint32(lying[len(lying)-7:], 1<<30) // a string longer than its document
	deep := okDoc().bytes()
	for range 200 {
		deep = okDoc().doc("a", deep).bytes()
	}
	runDeep(t, []deepCase{
		{"login", srv(good, false, nil), deepOpts("mongodb"), ReasonOK, "login ok, primary", -1},
		{"login in four steps", srv(good, true, nil), deepOpts("mongodb"), ReasonOK, "login ok, primary", -1},
		{"role", srv(good, false, nil), deepOpts("mongodb", "role", "secondary"), ReasonAssertFailed, "primary, expected secondary", 0},
		{"field", srv(good, false, nil), deepOpts("mongodb", "field", "connections.current"), ReasonOK, "= 12", 12},
		{"long field", srv(good, false, nil), deepOpts("mongodb", "field", "connections.totalCreated"), ReasonOK, "", 1 << 40},
		{"field not there", srv(good, false, nil), deepOpts("mongodb", "field", "a.b.c"), ReasonNoData, "no a.b.c", 0},
		{"field is a document", srv(good, false, nil), deepOpts("mongodb", "field", "connections"), ReasonNoData, "not a number", 0},
		{"count", srv(good, false, nil), deepOpts("mongodb", "database", "shop", "collection", "orders"), ReasonOK, "5 documents", 5},
		{"command", srv(good, false, nil), deepOpts("mongodb", "command", `{"serverStatus":1}`), ReasonOK, "serverStatus ok", -1},
		{"command, number", srv(good, false, nil), deepOpts("mongodb", "command", `{"serverStatus":1}`, "json-path", "$.connections.current", "crit", "> 100"), ReasonOK, "$.connections.current = 12", 12},
		{"command, expected", srv(good, false, nil), deepOpts("mongodb", "command", `{"serverStatus":1}`, "json-path", "$.ok", "json-expect", "1"), ReasonOK, "", 1},
		{"command, not expected", srv(good, false, nil), deepOpts("mongodb", "command", `{"serverStatus":1}`, "json-path", "$.connections.current", "json-expect-num", "< 5"), ReasonAssertFailed, "is 12, expected", 0},
		{"command, not there", srv(good, false, nil), deepOpts("mongodb", "command", `{"serverStatus":1}`, "json-path", "$.a[0].b"), ReasonNoData, "has no $.a[0].b", 0},
		{"command, a document", srv(good, false, nil), deepOpts("mongodb", "command", `{"serverStatus":1}`, "json-path", "$.connections", "crit", "> 1"), ReasonNoData, "not a number", 0},
		{"command, may not", srv(good, false, map[string][]byte{"count": refused}), deepOpts("mongodb", "command", `{"count":"orders"}`, "database", "shop"), ReasonNoData, "may not run count", 0},
		{"wrong password", srv(good, false, nil), map[string]string{"proto": "mongodb", "user": "mon", "password": "x"}, ReasonAuthError, "Authentication failed", 0},
		{"impostor", srv(liar, false, nil), deepOpts("mongodb"), ReasonAuthError, "does not know the password", 0},
		{"may not count", srv(good, false, map[string][]byte{"count": refused}), deepOpts("mongodb", "database", "shop", "collection", "orders"), ReasonNoData, "may not read the collection", 0},
		{"lying lengths", srv(good, false, map[string][]byte{"count": lying}), deepOpts("mongodb", "database", "shop", "collection", "orders"), ReasonProtoError, "without a number", 0},
		{"nested without end", srv(good, false, map[string][]byte{"serverStatus": deep}), deepOpts("mongodb", "field", "a.a.a.a.a.a.a.b"), ReasonNoData, "no a.a.a.a.a.a.a.b", 0},
		{"empty reply", srv(good, false, map[string][]byte{"serverStatus": {5, 0, 0, 0, 0}}), deepOpts("mongodb", "field", "connections.current"), ReasonProtoError, "no ok field", 0},
	})
}

func TestMongoFilter(t *testing.T) {
	for _, ok := range []string{`{}`, `{"status":"failed"}`, `{"n":{"$gte":2,"$lt":1e3}}`, `{"a":[1,true,null,"x"]}`, `{"_id":{"$oid":"0123456789abcdef01234567"}}`, `{"at":{"$date":"2026-01-02T03:04:05Z"}}`} {
		b, err := filterDocument(ok)
		if err != nil {
			t.Errorf("%s: %v", ok, err)
		} else if n, sound := bsonSize(0x03, b); !sound || n != len(b) {
			t.Errorf("%s: %x is not a document", ok, b)
		}
	}
	for _, bad := range []string{``, `[]`, `1`, `{"a":1} x`, `{"a":`, `{"$where":"sleep(1000)"}`, `{"a":{"$expr":{"$function":{"body":"x"}}}}`, `{"a":{"$accumulator":{}}}`,
		`{"a":{"$oid":"zz"}}`, `{"a":{"$date":"soon"}}`, `{"a\u0000b":1}`, strings.Repeat(`{"a":`, 40) + "1" + strings.Repeat("}", 40), `{"a":"` + strings.Repeat("x", 3000) + `"}`} {
		if _, err := filterDocument(bad); err == nil {
			t.Errorf("accepted %.60s", bad)
		}
	}
}

// ---- SQL Server ----

func tdsMessage(body []byte) []byte {
	var out []byte
	for first := true; first || len(body) > 0; first = false {
		n := min(len(body), 4000)
		h := []byte{tdsReply, 0, 0, 0, 0, 0, 1, 0}
		if n == len(body) {
			h[1] = 1
		}
		binary.BigEndian.PutUint16(h[2:], uint16(n+8))
		out = append(append(out, h...), body[:n]...)
		body = body[n:]
	}
	return out
}

func tdsRead(c net.Conn) (typ byte, body []byte, err error) {
	for {
		var h [8]byte
		if _, err := io.ReadFull(c, h[:]); err != nil {
			return 0, nil, err
		}
		b := make([]byte, int(binary.BigEndian.Uint16(h[2:]))-8)
		if _, err := io.ReadFull(c, b); err != nil {
			return 0, nil, err
		}
		body = append(body, b...)
		if h[1]&1 != 0 {
			return h[0], body, nil
		}
	}
}

func tdsErr(code int, msg string) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(code))
	b = append(b, 1, 14)
	b = append(binary.LittleEndian.AppendUint16(b, uint16(len(utf16le(msg))/2)), utf16le(msg)...)
	b = append(b, 0, 0, 1, 0, 0, 0)
	return append(append(binary.LittleEndian.AppendUint16([]byte{0xaa}, uint16(len(b))), b...), tdsDone()...)
}

func tdsDone() []byte { return append([]byte{0xfd}, make([]byte, 12)...) }

// tdsRows is one int column and its rows.
func tdsRows(vals ...int32) []byte {
	b := []byte{0x81, 1, 0, 0, 0, 0, 0, 0, 0, 0x38, 0}
	for _, v := range vals {
		b = binary.LittleEndian.AppendUint32(append(b, 0xd1), uint32(v))
	}
	return append(b, tdsDone()...)
}

type fakeMSSQL struct {
	encrypt byte
	login   []byte // nil: judged by the password
	batch   func(sql string, c net.Conn) []byte
	seen    chan string
}

var tdsCert = func() tls.Certificate {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}()

func (f *fakeMSSQL) serve(c net.Conn) {
	if _, _, err := tdsRead(c); err != nil {
		return
	}
	pre := []byte{0, 0, 11, 0, 6, 1, 0, 17, 0, 1, 0xff, 16, 0, 0x10, 0xef, 0, 0, f.encrypt}
	_, _ = c.Write(tdsMessage(pre))
	if f.encrypt == 2 { // no encryption: nothing more may come
		b, _ := io.ReadAll(c)
		f.seen <- string(b)
		return
	}
	hs := &tdsHandshake{Conn: c}
	tc := tls.Server(hs, &tls.Config{Certificates: []tls.Certificate{tdsCert}, MaxVersion: tls.VersionTLS12})
	if tc.Handshake() != nil {
		return
	}
	hs.done = true
	_, login, err := tdsRead(tc)
	if err != nil {
		return
	}
	off, n := int(binary.LittleEndian.Uint16(login[44:])), int(binary.LittleEndian.Uint16(login[46:]))
	pw := append([]byte{}, login[off:off+2*n]...)
	for i, x := range pw {
		x ^= 0xa5
		pw[i] = x<<4 | x>>4
	}
	ack := append([]byte{0xad, 2, 0, 1, 1}, tdsDone()...)
	switch {
	case f.login != nil:
		ack = f.login
	case fromUTF16(pw) != deepPass:
		ack = tdsErr(18456, "Login failed for user 'mon'.")
	}
	_, _ = tc.Write(tdsMessage(ack))
	for {
		typ, b, err := tdsRead(tc)
		if err != nil {
			return
		}
		if typ == tdsAttention {
			f.seen <- "attention"
			return
		}
		_, _ = tc.Write(f.batch(fromUTF16(b[22:]), tc))
	}
}

func TestMSSQLDeep(t *testing.T) {
	answer := func(b []byte) func(net.Conn) {
		return (&fakeMSSQL{encrypt: 1, batch: func(string, net.Conn) []byte { return tdsMessage(b) }, seen: make(chan string, 9)}).serve
	}
	logged := func(b []byte) func(net.Conn) {
		return (&fakeMSSQL{encrypt: 1, login: b, batch: func(string, net.Conn) []byte { return nil }, seen: make(chan string, 9)}).serve
	}
	q := deepOpts("mssql", "query", "SELECT n FROM t")
	routing := []byte{0xe3, 0, 0, 20, 0, 0, 0, 0x99, 5, 4, 0, 'e', 0, 'v', 0, 'i', 0, 'l', 0}
	binary.LittleEndian.PutUint16(routing[1:], uint16(len(routing)-3))
	routing = append(append([]byte{0xad, 1, 0, 1}, routing...), tdsDone()...)
	many := append([]byte{0x81, 0, 8}, bytes.Repeat([]byte{0, 0, 0, 0, 0, 0, 0x38, 0}, 2048)...)
	runDeep(t, []deepCase{
		{"login", answer(tdsRows(1)), deepOpts("mssql"), ReasonOK, "SQL Server 16.0.4335: login and SELECT 1 ok", -1},
		{"wrong password", answer(nil), map[string]string{"proto": "mssql", "user": "mon", "password": "x"}, ReasonAuthError, "Login failed", 0},
		{"query", answer(tdsRows(-7)), q, ReasonOK, "= -7", -1},
		{"no rows", answer(tdsRows()), q, ReasonNoData, "no rows", 0},
		{"two rows", answer(tdsRows(1, 2)), q, ReasonNoData, "more than one row", 0},
		{"no permission", answer(tdsErr(229, "The SELECT permission was denied")), q, ReasonNoData, "permission was denied", 0},
		{"syntax", answer(tdsErr(102, "Incorrect syntax")), q, ReasonAssertFailed, "Incorrect syntax (102)", 0},
		{"no database", logged(tdsErr(4060, `Cannot open database "x"`)), deepOpts("mssql", "database", "x"), ReasonAssertFailed, "4060", 0},
		{"sent on elsewhere", logged(routing), deepOpts("mssql"), ReasonAssertFailed, "evil:1433", 0},
		{"verified certificate", answer(tdsRows(1)), deepOpts("mssql", "ssl", "yes"), ReasonTLS, "certificate", 0},
		{"unknown token", answer([]byte{0x01, 2, 3}), q, ReasonProtoError, "unknown token", 0},
		{"thousands of columns", answer(many), q, ReasonProtoError, "too many columns", 0},
		{"row without columns", answer([]byte{0xd1, 1, 2, 3, 4}), q, ReasonProtoError, "row without columns", 0},
		{"rows without end", answer(append([]byte{0x81, 0, 4}, append(bytes.Repeat([]byte{0, 0, 0, 0, 0, 0, 0x1f, 0}, 1024), bytes.Repeat([]byte{0xd1}, 900_000)...)...)), q, ReasonProtoError, "more rows than were asked for", 0},
		{"error longer than the reply", answer([]byte{0xaa, 0xff, 0xff, 1}), q, ReasonProtoError, "middle of a field", 0},
		{"reply without end", answer(make([]byte, 2<<20)), q, ReasonProtoError, "too large", 0},
	})
	t.Run("no encryption, no password", func(t *testing.T) {
		f := &fakeMSSQL{encrypt: 2, seen: make(chan string, 1)}
		r, _ := serveDeep(t, f.serve, deepOpts("mssql"), time.Second)
		if r.Reason != ReasonAssertFailed || !strings.Contains(r.Detail, "not sent") {
			t.Errorf("%s: %s", r.Reason, r.Detail)
		}
		if got := <-f.seen; got != "" {
			t.Errorf("%d bytes were sent to a server without encryption", len(got))
		}
	})
	t.Run("a slow query is cancelled and bounded", func(t *testing.T) {
		f := &fakeMSSQL{encrypt: 1, seen: make(chan string, 2)}
		f.batch = func(sql string, _ net.Conn) []byte { f.seen <- sql; return nil }
		r, _ := serveDeep(t, f.serve, q, 500*time.Millisecond)
		if r.Reason != ReasonTimeout {
			t.Errorf("%s: %s", r.Reason, r.Detail)
		}
		if sql := <-f.seen; !strings.HasPrefix(sql, "SET LOCK_TIMEOUT ") || !strings.Contains(sql, "SET ROWCOUNT 2; SELECT n FROM t") {
			t.Errorf("batch %q", sql)
		}
		select {
		case got := <-f.seen:
			if got != "attention" {
				t.Errorf("got %q, want the server told to stop", got)
			}
		case <-time.After(2 * time.Second):
			t.Error("the server was not told to stop")
		}
	})
}

func TestTSQLOnlyReads(t *testing.T) {
	for _, ok := range []string{
		"SELECT count(*) FROM orders", "select top 1 [delete] from t with (nolock) order by id desc", "SELECT 'drop table x' + N'it''s'", `SELECT "update" FROM t`,
		"SELECT a FROM t ORDER BY a OFFSET 1 ROWS FETCH NEXT 1 ROWS ONLY", "SELECT CASE WHEN a > 1 THEN 1 ELSE 0 END FROM t", "SELECT count(*) FROM (SELECT 1 AS x UNION SELECT 2) q", "SELECT @@VERSION", "SELECT max(updated) FROM t;",
	} {
		if err := validateTSQL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"SELECT 1 DELETE FROM t", "SELECT 1\nDrOp TABLE t", "SELECT 1 EXEC sp_who", "SELECT 1; SELECT 2", "SELECT * INTO x FROM t", "SELECT 1 WAITFOR DELAY '0:0:9'", "SELECT 1 /**/ DELETE t",
		"SELECT 1 -- x", "SELECT 'a", "SELECT [a", "SELECT a FROM t WITH (UPDLOCK)", "SELECT a FROM t WITH (TABLOCKX)", "SELECT a FROM t WITH (REPEATABLEREAD)", "SELECT 1 SHUTDOWN", "SELECT NEXT VALUE FOR s", "SELECT * FROM OPENROWSET('x','y','z')",
		"SELECT 1 USE master", "SELECT 1 SET NOCOUNT ON", "SELECT 1 BEGIN TRAN", "UPDATE t SET a=1", "WITH x AS (SELECT 1) SELECT 1", "", "SELECT", "SELECT 1 GRANT CONTROL TO x", "SELECT 'x'DELETE FROM t",
	} {
		if err := validateTSQL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestTDSValues(t *testing.T) {
	le := binary.LittleEndian
	for _, c := range []struct {
		col  tdsColumn
		b    []byte // the value as a row holds it
		want string
	}{
		{tdsColumn{typ: 0x26}, []byte{1, 200}, "200"}, // tinyint has no sign
		{tdsColumn{typ: 0x26}, []byte{2, 0xff, 0xff}, "-1"},
		{tdsColumn{typ: 0x26}, append([]byte{8}, le.AppendUint64(nil, 1<<63)...), "-9223372036854775808"},
		{tdsColumn{typ: 0x68}, []byte{1, 1}, "1"},
		{tdsColumn{typ: 0x6d}, append([]byte{8}, le.AppendUint64(nil, math.Float64bits(2.5))...), "2.5"},
		{tdsColumn{typ: 0x6c, scale: 2}, []byte{5, 1, 5, 0, 0, 0}, "0.05"},
		{tdsColumn{typ: 0x6c, scale: 2}, []byte{5, 0, 0x39, 0x30, 0, 0}, "-123.45"},
		{tdsColumn{typ: 0x6e}, []byte{8, 0, 0, 0, 0, 0x10, 0x27, 0, 0}, "1.0000"},
		{tdsColumn{typ: 0xe7, size: 8}, []byte{4, 0, '4', 0, '2', 0}, "42"},
		{tdsColumn{typ: 0xe7, size: 0xffff}, []byte{0xfe, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 2, 0, 0, 0, '7', 0, 2, 0, 0, 0, '1', 0, 0, 0, 0, 0}, "71"},
	} {
		r := &tdsReader{b: c.b}
		got, null := r.value(c.col)
		if got != c.want || null || r.err != nil || len(r.b) != 0 {
			t.Errorf("%x: %q (null %v, %v, %d left), want %q", c.b, got, null, r.err, len(r.b), c.want)
		}
	}
	for _, null := range []struct {
		col tdsColumn
		b   []byte
	}{{tdsColumn{typ: 0x26}, []byte{0}}, {tdsColumn{typ: 0xe7, size: 8}, []byte{0xff, 0xff}}, {tdsColumn{typ: 0xe7, size: 0xffff}, bytes.Repeat([]byte{0xff}, 8)}, {tdsColumn{typ: 0x6c}, []byte{0}}} {
		r := &tdsReader{b: null.b}
		if _, isNull := r.value(null.col); !isNull || r.err != nil {
			t.Errorf("%x is not read as NULL (%v)", null.b, r.err)
		}
	}
	// A numeric type of length 1 with only its sign, and rows that name
	// their NULL columns first.
	_ = tdsText(tdsColumn{typ: 0x6c, scale: 3}, []byte{1})
	nbc := []byte{0x81, 2, 0, 0, 0, 0, 0, 0, 0, 0x38, 0, 0, 0, 0, 0, 0, 0, 0x38, 0, 0xd2, 1, 9, 0, 0, 0}
	if a, err := tdsParse(append(nbc, tdsDone()...)); err != nil || a.rows != 1 || !a.null {
		t.Errorf("%+v, %v", a, err)
	}
}

// ---- settings ----

func TestDeepSettings(t *testing.T) {
	long := strings.Repeat("x", 300)
	bad := []map[string]string{
		{"proto": "amqp", "queue": "q"}, {"proto": "amqp", "vhost": "/"}, {"proto": "amqp", "password": "x"},
		deepOpts("amqp", "queue", long), deepOpts("amqp", "vhost", long), deepOpts("amqp", "field", "messages"), deepOpts("amqp", "field", "zzz"), deepOpts("amqp", "queue", "q", "field", "bytes"),
		deepOpts("amqp", "crit", "> 5"), deepOpts("amqp", "topic", "t"), deepOpts("amqp", "queue", "q", "crit", "nothing > 5"), deepOpts("amqp", "query", "SELECT 1"),
		deepOpts("kafka", "mechanism", "gssapi"), deepOpts("kafka", "topic", "a b"), deepOpts("kafka", "topic", strings.Repeat("t", 250)), deepOpts("kafka", "field", "lag"), {"proto": "kafka", "mechanism": "plain"},
		deepOpts("mongodb", "field", "a", "collection", "c", "database", "d"), deepOpts("mongodb", "collection", "c"), deepOpts("mongodb", "database", "d"), deepOpts("mongodb", "filter", "{}"),
		deepOpts("mongodb", "field", "a..b"), deepOpts("mongodb", "field", "$x"), deepOpts("mongodb", "database", "a/b", "collection", "c"), deepOpts("mongodb", "database", "d", "collection", "$cmd"),
		deepOpts("mongodb", "database", "d", "collection", "c", "filter", `{"$where":"1"}`), deepOpts("mongodb", "role", "master"),
		deepOpts("mongodb", "command", `{"dropDatabase":1}`), deepOpts("mongodb", "command", `{"aggregate":"c","pipeline":[{"$out":"x"}]}`), deepOpts("mongodb", "command", `{}`), deepOpts("mongodb", "command", `ping`),
		deepOpts("mongodb", "command", `{"ping":1,"$db":"other"}`), deepOpts("mongodb", "command", `{"ping":1}`, "field", "a"), deepOpts("mongodb", "json-path", "$.a"), deepOpts("mongodb", "command", `{"count":"c","query":{"$where":"1"}}`),
		deepOpts("mongodb", "command", `{"dbStats":1}`, "crit", "> 1"), deepOpts("mongodb", "command", `{"dbStats":1}`, "json-expect", "1"), deepOpts("mongodb", "warn", "> 1"), {"proto": "mongodb", "auth-source": "x"},
		{"proto": "mssql", "query": "SELECT 1"}, {"proto": "mssql", "database": "d"}, deepOpts("mssql", "query", "DELETE FROM t"), deepOpts("mssql", "crit", "> 1"), deepOpts("mssql", "ssl", "maybe"),
		deepOpts("mssql", "ssl", "yes", "tls", "yes"), deepOpts("mssql", "database", long), {"proto": "mssql", "user": long}, deepOpts("mssql", "role", "primary"),
		{"proto": "oracle", "query": "SELECT 1 FROM DUAL"}, {"proto": "oracle", "user": "u"}, {"proto": "oracle", "password": "x"}, {"proto": "oracle", "user": long, "password": "x"}, deepOpts("oracle", "crit", "> 1"),
		deepOpts("oracle", "query", "DELETE FROM t"), deepOpts("oracle", "query", "SELECT dbms_random.value FROM DUAL"), deepOpts("oracle", "service", "a b"), deepOpts("oracle", "service", "X)(ADDRESS=(HOST=evil)"), deepOpts("oracle", "database", "d"),
		deepOpts("oracle", "ssl", "yes"), deepOpts("oracle", "query", "SELECT '"+strings.Repeat("x", 2000)+"' FROM DUAL"),
		{"proto": "redis", "vhost": "/"}, {"proto": "postgres", "user": "u", "collection": "c"}, {"proto": "ssh", "crit": "> 1"}, {"queue": "q"},
		{"proto": "amqp", "user": strings.Repeat("u", 2000), "password": "x"},
	}
	for _, o := range bad {
		if err := Validate(Spec{Type: "TCP", Target: "10.0.0.1:1", Opts: o}); err == nil {
			t.Errorf("accepted %.120v", o)
		} else if strings.Contains(err.Error(), deepPass) {
			t.Errorf("the password is in the error: %v", err)
		}
	}
	for _, o := range []map[string]string{
		deepOpts("amqp", "vhost", "/", "queue", "订单", "field", "consumers", "crit", "< 1"), deepOpts("amqp", "queue", "q", "crit", "messages > 1000 or consumers = 0"),
		deepOpts("kafka", "mechanism", "SCRAM-SHA-512", "topic", "a.b_c-1", "crit", "offline > 0 or brokers < 3"), {"proto": "kafka", "topic": "t"},
		deepOpts("mongodb", "field", "opcounters.insert", "change", "50%"), deepOpts("mongodb", "command", `{"dbStats":1,"scale":1024}`, "database", "shop", "json-path", "$.dataSize", "crit", "> 5000"), deepOpts("mongodb", "command", `{"replsetgetstatus":1}`, "json-path", "$.members[0].state", "json-expect-num", "<= 2"),
		deepOpts("mongodb", "role", "secondary", "database", "d", "collection", "c.d", "filter", `{"a":1}`, "crit", "> 0"),
		deepOpts("mssql", "database", "d", "query", "SELECT count(*) FROM t", "ssl", "yes", "crit", "> 10"), {"proto": "mssql"},
		deepOpts("oracle", "service", "ORCLPDB1.lan", "query", "SELECT count(*) FROM t", "warn", "> 5", "crit", "> 10"), {"proto": "oracle"},
	} {
		if err := Validate(Spec{Type: "TCP", Target: "10.0.0.1:1", Opts: o}); err != nil {
			t.Errorf("refused %v: %v", o, err)
		}
	}
}

// ---- fuzz ----

func FuzzDeepReplies(f *testing.F) {
	f.Add([]byte{0x81, 1, 0, 0, 0, 0, 0, 0, 0, 0x38, 0, 0xd1, 1, 0, 0, 0})
	f.Add(tdsRows(1, 2))
	f.Add(tdsErr(18456, "x"))
	f.Add(kafkaMeta7(2, 0, "orders", [][3]int{{0, 3, 2}}))
	f.Add(okDoc().doc("a", okDoc().bytes()).bytes())
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = tdsParse(b)
		for v := int16(4); v <= 7; v++ {
			if m, err := kafkaParseMetadata(b, v, "orders"); err == nil && m.partitions > len(b) {
				t.Errorf("%d partitions out of %d bytes", m.partitions, len(b))
			}
		}
		typ, v, ok := bsonPath(b, "a.ok")
		if ok {
			_, _ = bsonNumber(typ, v)
			_, _ = bsonString(typ, v)
		}
		_, _ = amqpClose(b)
		_, _ = newSCRAM(sha256.New, "u", "p").clientFinal(string(b))
		if d, err := filterDocument(string(b)); err == nil {
			if n, sound := bsonSize(0x03, d); !sound || n != len(d) {
				t.Errorf("filter %q makes an unsound document", b)
			}
		}
		if q := string(b); validateTSQL(q) == nil && strings.Contains(strings.ToLower(q), " delete from ") && !strings.ContainsAny(q, `'"[`) {
			t.Errorf("accepted %q", q)
		}
	})
}
