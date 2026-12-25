package probe

import (
	"bufio"
	"crypto/hmac"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// serve runs a fake server on one end of a pipe and the check on the other.
func pipeServe(t *testing.T, server func(net.Conn), check func(net.Conn) Result) Result {
	t.Helper()
	c, s := net.Pipe()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_ = s.SetDeadline(time.Now().Add(5 * time.Second))
	go func() { defer s.Close(); server(s) }()
	defer c.Close()
	return check(c)
}

func okResult() Result { return Result{Vote: VoteOK, Reason: ReasonOK} }

func TestSMTPCheck(t *testing.T) {
	smtp := func(greet string, authOK bool) func(net.Conn) {
		return func(s net.Conn) {
			br := bufio.NewReader(s)
			s.Write([]byte(greet + "\r\n"))
			for {
				l, err := br.ReadString('\n')
				if err != nil {
					return
				}
				switch {
				case strings.HasPrefix(l, "EHLO"):
					s.Write([]byte("250-x\r\n250 AUTH PLAIN\r\n"))
				case strings.HasPrefix(l, "AUTH"):
					if authOK {
						s.Write([]byte("235 ok\r\n"))
					} else {
						s.Write([]byte("535 no\r\n"))
					}
				default:
					return
				}
			}
		}
	}
	run := func(srv func(net.Conn), o opts) Result {
		return pipeServe(t, srv, func(c net.Conn) Result { return smtpCheck(c, o, okResult()) })
	}
	want(t, run(smtp("220 hi", true), opts{}), VoteOK, ReasonOK)
	want(t, run(smtp("421 busy", true), opts{}), VoteFail, ReasonProtoError)
	want(t, run(smtp("220 hi", true), opts{"user": "u", "password": "p"}), VoteOK, ReasonOK)
	want(t, run(smtp("220 hi", false), opts{"user": "u", "password": "p"}), VoteFail, ReasonAuthError)
	want(t, run(smtp("junk", true), opts{}), VoteFail, ReasonProtoError)
}

func TestSSHCheck(t *testing.T) {
	banner := func(b string) func(net.Conn) { return func(s net.Conn) { s.Write([]byte(b)) } }
	run := func(b string) Result {
		return pipeServe(t, banner(b), func(c net.Conn) Result { return sshCheck(c, okResult()) })
	}
	want(t, run("SSH-2.0-OpenSSH_9\r\n"), VoteOK, ReasonOK)
	want(t, run("motd\r\nSSH-2.0-x\r\n"), VoteOK, ReasonOK)
	want(t, run("SSH-1.5-old\r\n"), VoteFail, ReasonProtoError)
	want(t, run("HTTP/1.1 400 Bad Request\r\n\r\n"), VoteFail, ReasonProtoError)
}

func TestMQTTCheck(t *testing.T) {
	run := func(rc byte, o opts) Result {
		srv := func(s net.Conn) {
			buf := make([]byte, 256)
			if n, _ := s.Read(buf); n > 0 && buf[0] == 0x10 {
				s.Write([]byte{0x20, 2, 0, rc})
			}
		}
		return pipeServe(t, srv, func(c net.Conn) Result { return mqttCheck(c, o, okResult()) })
	}
	want(t, run(0, opts{}), VoteOK, ReasonOK)
	want(t, run(5, opts{"user": "u", "password": "p"}), VoteFail, ReasonAuthError)
	want(t, run(3, opts{}), VoteFail, ReasonProtoError)
	want(t, run(0, opts{"password": "p"}), VoteFail, ReasonConfig)
}

func TestMQTTRemainingLength(t *testing.T) {
	for n, want := range map[int][]byte{0: {0}, 127: {127}, 128: {0x80, 1}, 16383: {0xff, 0x7f}, 16384: {0x80, 0x80, 1}} {
		if got := mqttRemaining(n); string(got) != string(want) {
			t.Errorf("%d: % x, want % x", n, got, want)
		}
	}
}

func TestWebSocketCheck(t *testing.T) {
	run := func(good bool, o opts) Result {
		srv := func(s net.Conn) {
			br := bufio.NewReader(s)
			var key string
			for {
				l, err := br.ReadString('\n')
				if err != nil || l == "\r\n" {
					break
				}
				if k, v, ok := strings.Cut(l, ": "); ok && strings.EqualFold(k, "Sec-WebSocket-Key") {
					key = strings.TrimSpace(v)
				}
			}
			if !good {
				s.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"))
				return
			}
			acc := wsAccept(key)
			s.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + acc + "\r\n\r\n"))
			time.Sleep(10 * time.Millisecond)
		}
		return pipeServe(t, srv, func(c net.Conn) Result { return websocketCheck(c, "h", o, okResult()) })
	}
	want(t, run(true, opts{}), VoteOK, ReasonOK)
	want(t, run(false, opts{}), VoteFail, ReasonProtoError)
}

func TestBSONField(t *testing.T) {
	doc := []byte{0, 0, 0, 0, 0x01, 'o', 'k', 0, 0, 0, 0, 0, 0, 0, 0xf0, 0x3f, 0x02, 'e', 0, 2, 0, 0, 0, 'h', 0, 0}
	binary.LittleEndian.PutUint32(doc, uint32(len(doc)))
	ty, v, found := bsonField(doc, "ok")
	if n, isNum := bsonNumber(ty, v); !found || !isNum || n != 1 {
		t.Errorf("ok: %v %v %v", found, isNum, n)
	}
	if ty, v, found = bsonField(doc, "e"); !found || ty != 0x02 || string(v[4:len(v)-1]) != "h" {
		t.Errorf("string field: %v %v", found, v)
	}
	if _, _, found = bsonField(doc, "none"); found {
		t.Error("found a field that is not there")
	}
	// A length that runs past the data must not panic.
	bad := append([]byte{}, doc...)
	bad[16] = 0x02
	bad[17] = 'e'
	bad[19] = 0xff
	for i := 0; i < len(bad); i++ {
		bsonField(bad[:i], "e")
	}
}

func TestKafkaAndOracleReplies(t *testing.T) {
	kafka := func(code int16, corrDelta uint32) Result {
		srv := func(s net.Conn) {
			req := make([]byte, 64)
			s.Read(req)
			b := make([]byte, 10)
			binary.BigEndian.PutUint32(b, binary.BigEndian.Uint32(req[8:])+corrDelta)
			binary.BigEndian.PutUint16(b[4:], uint16(code))
			out := append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...)
			s.Write(out)
		}
		return pipeServe(t, srv, func(c net.Conn) Result { return kafkaCheck(c, opts{}, okResult()) })
	}
	want(t, kafka(0, 0), VoteOK, ReasonOK)
	want(t, kafka(35, 0), VoteFail, ReasonProtoError)
	want(t, kafka(0, 1), VoteFail, ReasonProtoError)

	oracle := func(typ byte) Result {
		srv := func(s net.Conn) {
			req := make([]byte, 512)
			s.Read(req)
			h := make([]byte, 8)
			binary.BigEndian.PutUint16(h, 8)
			h[4] = typ
			s.Write(h)
		}
		return pipeServe(t, srv, func(c net.Conn) Result {
			return oracleCheck(t.Context(), c, "127.0.0.1", opts{"service": "XE"}, okResult())
		})
	}
	want(t, oracle(2), VoteOK, ReasonOK)
	want(t, oracle(4), VoteFail, ReasonProtoError)
	want(t, oracle(9), VoteFail, ReasonProtoError)
}

// A RADIUS reply counts only when its response authenticator was made with
// the shared secret and the request's authenticator.
func TestRADIUSReplyValid(t *testing.T) {
	secret, reqAuth := []byte("s3"), make([]byte, 16)
	reqAuth[0] = 7
	reply := make([]byte, 20, 38)
	reply[0], reply[1] = 2, 9
	reply = append(reply, 80, 18)
	reply = append(reply, make([]byte, 16)...)
	binary.BigEndian.PutUint16(reply[2:], uint16(len(reply)))
	z := append([]byte{}, reply...)
	copy(z[4:], reqAuth)
	copy(reply[22:], hmacMD5(secret, z))
	sum := md5.Sum(append(append([]byte{}, reply...)[:4:4], append(append(append([]byte{}, reqAuth...), reply[20:]...), secret...)...))
	copy(reply[4:], sum[:])
	if !radiusReplyValid(reply, reqAuth, secret) {
		t.Fatal("a correct reply is refused")
	}
	if radiusReplyValid(reply, reqAuth, []byte("other")) {
		t.Error("a reply signed with another secret is accepted")
	}
	forged := append([]byte{}, reply...)
	forged[0] = 3
	if radiusReplyValid(forged, reqAuth, secret) {
		t.Error("a reply whose code was changed is accepted")
	}
	forged = append([]byte{}, reply...)
	forged[30] ^= 1
	if radiusReplyValid(forged, reqAuth, secret) || !hmac.Equal(hmacMD5(secret, nil), hmacMD5(secret, nil)) {
		t.Error("a reply with a wrong Message-Authenticator is accepted")
	}
	if radiusReplyValid([]byte{2, 1, 0, 10, 0, 0, 0, 0, 0, 0}, reqAuth, secret) {
		t.Error("a short packet is accepted")
	}
}

func TestMoreProtoValidation(t *testing.T) {
	for _, o := range []map[string]string{
		{"proto": "ssh", "user": "x"}, {"proto": "kafka", "password": "x"}, {"proto": "smtp", "path": "/"},
		{"proto": "websocket", "path": "ws"}, {"proto": "mqtt", "service": "x"}, {"proto": "oracle", "service": "a b"},
		{"proto": "amqp", "send": "x"}, {"proto": "smtp", "ssl": "yes"},
	} {
		if err := Validate(Spec{Type: "TCP", Target: "10.0.0.1:1", Opts: o}); err == nil {
			t.Errorf("accepted %v", o)
		}
	}
	for _, o := range []map[string]string{
		{"proto": "smtp", "user": "u", "password": "p", "tls": "yes"}, {"proto": "websocket", "path": "/ws"}, {"proto": "oracle", "service": "XE"},
		{"proto": "mqtt", "user": "u", "password": "p"}, {"proto": "mongodb"},
	} {
		if err := Validate(Spec{Type: "TCP", Target: "10.0.0.1:1", Opts: o}); err != nil {
			t.Errorf("refused %v: %v", o, err)
		}
	}
	if err := Validate(Spec{Type: "UDP", Target: "10.0.0.1:1812", Opts: map[string]string{"template": "radius"}}); err == nil {
		t.Error("radius without a secret accepted")
	}
	if err := Validate(Spec{Type: "UDP", Target: "10.0.0.1:1812", Opts: map[string]string{"template": "radius", "secret": "x"}}); err != nil {
		t.Error(err)
	}
	if err := Validate(Spec{Type: "UDP", Target: "10.0.0.1:5060", Opts: map[string]string{"template": "sip", "secret": "x"}}); err == nil {
		t.Error("secret accepted on sip")
	}
}

func TestReadLineCapped(t *testing.T) {
	br := bufio.NewReaderSize(strings.NewReader("ok\r\n"+strings.Repeat("A", 1<<20)), 512)
	if l, err := readLine(br, lineCap); err != nil || l != "ok\r\n" {
		t.Fatalf("short line: %q, %v", l, err)
	}
	if _, err := readLine(br, lineCap); !errors.Is(err, errLineTooLong) {
		t.Fatalf("1 MiB without a line end: %v", err)
	}
	long := strings.Repeat("B", lineCap-2) + "\r\n"
	if l, err := readLine(bufio.NewReaderSize(strings.NewReader(long), 512), lineCap); err != nil || l != long {
		t.Fatalf("a line at the cap: %d bytes, %v", len(l), err)
	}
}

func TestSendBudget(t *testing.T) {
	big := strings.Repeat("a", MaxRunBytes+1)
	for _, c := range []struct {
		s  Spec
		ok bool
	}{
		{Spec{Type: "TCP", Target: "127.0.0.1:1", Opts: map[string]string{"send": strings.Repeat("a", MaxRunBytes)}}, true},
		{Spec{Type: "TCP", Target: "127.0.0.1:1", Opts: map[string]string{"send": big}}, false},
		{Spec{Type: "HTTP", Target: "http://127.0.0.1:1/", Opts: map[string]string{"method": "POST", "body": big}}, false},
		{Spec{Type: "UDP", Target: "127.0.0.1:1", Opts: map[string]string{"template": "raw", "send": strings.Repeat("a", MaxDatagram)}}, true},
		{Spec{Type: "UDP", Target: "127.0.0.1:1", Opts: map[string]string{"template": "raw", "send": strings.Repeat("a", MaxDatagram+1)}}, false},
		{Spec{Type: "PING", Target: "127.0.0.1", Opts: map[string]string{"count": "20", "interval": "1ms"}}, false},
	} {
		if err := Validate(c.s); (err == nil) != c.ok {
			t.Errorf("%s %v: %v", c.s.Type, c.s.Opts["template"], err)
		}
	}
	ping := Spec{Type: "PING", Target: "127.0.0.1", Opts: map[string]string{"count": "20", "size": "1400"}}
	if n := SendBytes(ping); n != 20*1428 {
		t.Errorf("ping sends %d bytes", n)
	}
	if CheckRate(ping, 1, time.Second) == nil || CheckRate(ping, 1, 10*time.Second) != nil || CheckRate(ping, 100, 0) != nil {
		t.Error("rate limit misjudged")
	}
}
