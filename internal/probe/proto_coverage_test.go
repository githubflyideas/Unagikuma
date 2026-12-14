package probe

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/keywords"
)

func startMockTCP(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
				handle(conn)
			}(c)
		}
	}()
	return ln.Addr().String()
}

func startMockUDP(t *testing.T, handle func(net.PacketConn, net.Addr, []byte)) string {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			pkt := append([]byte(nil), buf[:n]...)
			handle(pc, addr, pkt)
		}
	}()
	return pc.LocalAddr().String()
}

func buildTDSPreLoginReply(ver []byte) []byte {
	var body []byte
	if len(ver) > 0 {
		// Single VERSION token (0x00) starting at offset 6, terminated by 0xff.
		body = append(body, 0x00, 0x00, 0x06, 0x00, byte(len(ver)), 0xff)
		body = append(body, ver...)
	} else {
		body = []byte{0xff, 0, 0, 0, 0, 0}
	}
	pkt := []byte{0x04, 0x01, 0, 0, 0, 0, 1, 0}
	binary.BigEndian.PutUint16(pkt[2:], uint16(8+len(body)))
	return append(pkt, body...)
}

func TestMSSQLHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Valid TDS pre-login reply carrying version 16.0.4105.
	var sawPreLogin atomic.Bool
	addr := startMockTCP(t, func(c net.Conn) {
		hdr := make([]byte, 8)
		if _, err := io.ReadFull(c, hdr); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(hdr[2:]))
		if hdr[0] == 0x12 && n >= 8 {
			_, _ = io.CopyN(io.Discard, c, int64(n-8))
			sawPreLogin.Store(true)
		}
		_, _ = c.Write(buildTDSPreLoginReply([]byte{16, 0, 0x10, 0x09, 0, 0}))
	})
	res := runTCP(ctx, Spec{Type: "TCP", Target: addr, Opts: map[string]string{"proto": "mssql"}})
	if res.Vote != VoteOK || !sawPreLogin.Load() || res.Detail != "SQL Server 16.0.4105" {
		t.Fatalf("expected SQL Server 16.0.4105 OK, got vote=%v detail=%q saw=%v", res.Vote, res.Detail, sawPreLogin.Load())
	}

	// Valid TDS pre-login reply without VERSION option falls back cleanly.
	addrNoVer := startMockTCP(t, func(c net.Conn) {
		hdr := make([]byte, 8)
		if _, err := io.ReadFull(c, hdr); err == nil {
			_, _ = io.CopyN(io.Discard, c, int64(binary.BigEndian.Uint16(hdr[2:]))-8)
		}
		_, _ = c.Write(buildTDSPreLoginReply(nil))
	})
	res = runTCP(ctx, Spec{Type: "TCP", Target: addrNoVer, Opts: map[string]string{"proto": "mssql"}})
	if res.Vote != VoteOK || res.Detail != "SQL Server pre-login answered" {
		t.Fatalf("expected fallback OK, got %+v", res)
	}

	// Non-TDS reply fails with ReasonProtoError.
	addrBad := startMockTCP(t, func(c net.Conn) {
		_, _ = c.Write([]byte("NOTATDSSERVER"))
	})
	res = runTCP(ctx, Spec{Type: "TCP", Target: addrBad, Opts: map[string]string{"proto": "mssql"}})
	if res.Vote != VoteFail || res.Reason != ReasonProtoError {
		t.Fatalf("expected proto error, got %+v", res)
	}
}

func buildMongoOpMsg(opcode uint32, docFields []byte) []byte {
	doc := make([]byte, 4, 4+len(docFields)+1)
	doc = append(doc, docFields...)
	doc = append(doc, 0)
	binary.LittleEndian.PutUint32(doc, uint32(len(doc)))

	msg := make([]byte, 16, 16+5+len(doc))
	msg = append(msg, 0, 0, 0, 0, 0) // flagBits + kind 0 body section
	msg = append(msg, doc...)
	binary.LittleEndian.PutUint32(msg[0:], uint32(len(msg)))
	binary.LittleEndian.PutUint32(msg[12:], opcode)
	return msg
}

func TestMongoDBHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// ok: 1.0 (double), maxWireVersion: 21 (int32).
	var okFields []byte
	okFields = append(okFields, 0x01)
	okFields = append(okFields, "ok\x00"...)
	okFields = binary.LittleEndian.AppendUint64(okFields, math.Float64bits(1))
	okFields = append(okFields, 0x10)
	okFields = append(okFields, "maxWireVersion\x00"...)
	okFields = binary.LittleEndian.AppendUint32(okFields, 21)

	addrOK := startMockTCP(t, func(c net.Conn) {
		h := make([]byte, 16)
		if _, err := io.ReadFull(c, h); err == nil {
			_, _ = io.CopyN(io.Discard, c, int64(binary.LittleEndian.Uint32(h))-16)
		}
		_, _ = c.Write(buildMongoOpMsg(2013, okFields))
	})
	res := runTCP(ctx, Spec{Type: "TCP", Target: addrOK, Opts: map[string]string{"proto": "mongodb"}})
	if res.Vote != VoteOK || !strings.Contains(res.Detail, "wire version 21") {
		t.Fatalf("expected MongoDB OK with wire version 21, got %+v", res)
	}

	// ok: 0 with code 13 (Unauthorized) -> ReasonAuthError with errmsg.
	var authFields []byte
	authFields = append(authFields, 0x10)
	authFields = append(authFields, "ok\x00"...)
	authFields = binary.LittleEndian.AppendUint32(authFields, 0)
	authFields = append(authFields, 0x10)
	authFields = append(authFields, "code\x00"...)
	authFields = binary.LittleEndian.AppendUint32(authFields, 13)
	authFields = append(authFields, 0x02)
	authFields = append(authFields, "errmsg\x00"...)
	errmsg := "unauthorized\x00"
	authFields = binary.LittleEndian.AppendUint32(authFields, uint32(len(errmsg)))
	authFields = append(authFields, errmsg...)

	addrAuth := startMockTCP(t, func(c net.Conn) {
		h := make([]byte, 16)
		if _, err := io.ReadFull(c, h); err == nil {
			_, _ = io.CopyN(io.Discard, c, int64(binary.LittleEndian.Uint32(h))-16)
		}
		_, _ = c.Write(buildMongoOpMsg(2013, authFields))
	})
	res = runTCP(ctx, Spec{Type: "TCP", Target: addrAuth, Opts: map[string]string{"proto": "mongodb"}})
	if res.Vote != VoteFail || res.Reason != ReasonAuthError || !strings.Contains(res.Detail, "unauthorized") {
		t.Fatalf("expected MongoDB auth error, got %+v", res)
	}

	// Wrong opcode -> ReasonProtoError.
	addrBad := startMockTCP(t, func(c net.Conn) {
		h := make([]byte, 16)
		_, _ = io.ReadFull(c, h)
		_, _ = c.Write(buildMongoOpMsg(1, okFields))
	})
	res = runTCP(ctx, Spec{Type: "TCP", Target: addrBad, Opts: map[string]string{"proto": "mongodb"}})
	if res.Vote != VoteFail || res.Reason != ReasonProtoError {
		t.Fatalf("expected MongoDB proto error, got %+v", res)
	}
}

func TestAMQPHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var sawHeader atomic.Bool
	addrOK := startMockTCP(t, func(c net.Conn) {
		hdr := make([]byte, 8)
		if _, err := io.ReadFull(c, hdr); err == nil && string(hdr) == "AMQP\x00\x00\x09\x01" {
			sawHeader.Store(true)
		}
		// Method frame (1), channel 0, payload: class 10, method 10, version 0-9, frame-end 0xce.
		payload := []byte{0, 10, 0, 10, 0, 9}
		frame := []byte{1, 0, 0, 0, 0, 0, byte(len(payload))}
		frame = append(frame, payload...)
		frame = append(frame, 0xce)
		_, _ = c.Write(frame)
	})
	res := runTCP(ctx, Spec{Type: "TCP", Target: addrOK, Opts: map[string]string{"proto": "amqp"}})
	if res.Vote != VoteOK || !sawHeader.Load() || res.Detail != "AMQP connection.start (version 0-9)" {
		t.Fatalf("expected AMQP OK, got vote=%v detail=%q saw=%v", res.Vote, res.Detail, sawHeader.Load())
	}

	// Broker rejecting 0-9-1 by replying with its supported protocol header.
	addrVer := startMockTCP(t, func(c net.Conn) {
		buf := make([]byte, 8)
		_, _ = io.ReadFull(c, buf)
		_, _ = c.Write([]byte("AMQP\x00\x01\x00\x00"))
	})
	res = runTCP(ctx, Spec{Type: "TCP", Target: addrVer, Opts: map[string]string{"proto": "amqp"}})
	if res.Vote != VoteFail || res.Reason != ReasonProtoError || !strings.Contains(res.Detail, "does not accept 0-9-1") {
		t.Fatalf("expected AMQP version mismatch failure, got %+v", res)
	}
}

func TestMQTTHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var sawCredFlags atomic.Bool
	discCh := make(chan bool, 1)
	addrOK := startMockTCP(t, func(c net.Conn) {
		buf := make([]byte, 256)
		n, err := c.Read(buf)
		if err != nil || n < 10 {
			discCh <- false
			return
		}
		// Byte 0 = 0x10 (CONNECT), byte 1 = remLen (<128), variable header byte 7 = connect flags (0x80|0x40|0x02).
		if buf[0] == 0x10 && buf[9] == 0xc2 && bytes.Contains(buf[:n], []byte("alice")) {
			sawCredFlags.Store(true)
		}
		_, _ = c.Write([]byte{0x20, 0x02, 0x00, 0x00})
		disc := make([]byte, 2)
		errRead := error(nil)
		_, errRead = io.ReadFull(c, disc)
		discCh <- (errRead == nil && disc[0] == 0xe0 && disc[1] == 0x00)
	})
	res := runTCP(ctx, Spec{Type: "TCP", Target: addrOK, Opts: map[string]string{"proto": "mqtt", "user": "alice", "password": "pw"}})
	var sawDisconnect bool
	select {
	case sawDisconnect = <-discCh:
	case <-time.After(time.Second):
	}
	if res.Vote != VoteOK || !sawCredFlags.Load() || !sawDisconnect {
		t.Fatalf("expected MQTT OK with creds & disconnect, got vote=%v detail=%q creds=%v disc=%v", res.Vote, res.Detail, sawCredFlags.Load(), sawDisconnect)
	}

	// CONNACK return code 5 -> not authorized (ReasonAuthError).
	addrAuth := startMockTCP(t, func(c net.Conn) {
		buf := make([]byte, 256)
		_, _ = c.Read(buf)
		_, _ = c.Write([]byte{0x20, 0x02, 0x00, 0x05})
	})
	res = runTCP(ctx, Spec{Type: "TCP", Target: addrAuth, Opts: map[string]string{"proto": "mqtt"}})
	if res.Vote != VoteFail || res.Reason != ReasonAuthError {
		t.Fatalf("expected MQTT auth error, got %+v", res)
	}

	// Non-MQTT banner -> ReasonProtoError.
	addrBad := startMockTCP(t, func(c net.Conn) {
		buf := make([]byte, 256)
		_, _ = c.Read(buf)
		_, _ = c.Write([]byte("HTTP"))
	})
	res = runTCP(ctx, Spec{Type: "TCP", Target: addrBad, Opts: map[string]string{"proto": "mqtt"}})
	if res.Vote != VoteFail || res.Reason != ReasonProtoError {
		t.Fatalf("expected MQTT proto error, got %+v", res)
	}

	// Password without user fails with ReasonConfig inside mqttCheck.
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	resCfg := mqttCheck(c1, opts{"password": "only"}, ok(""))
	if resCfg.Vote != VoteFail || resCfg.Reason != ReasonConfig {
		t.Fatalf("expected MQTT config error without user=, got %+v", resCfg)
	}
}

func extractSIPHeader(req []byte, name string) string {
	for _, line := range strings.Split(string(req), "\r\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), name) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func TestSIPHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Provisional 100 Trying is skipped; final 200 OK succeeds.
	addrOK := startMockUDP(t, func(pc net.PacketConn, addr net.Addr, pkt []byte) {
		callID := extractSIPHeader(pkt, "Call-ID")
		cseq := extractSIPHeader(pkt, "CSeq")
		_, _ = pc.WriteTo([]byte("SIP/2.0 100 Trying\r\nCall-ID: "+callID+"\r\nCSeq: "+cseq+"\r\nContent-Length: 0\r\n\r\n"), addr)
		_, _ = pc.WriteTo([]byte("SIP/2.0 200 OK\r\nCall-ID: "+callID+"\r\nCSeq: "+cseq+"\r\nContent-Length: 0\r\n\r\n"), addr)
	})
	res := runUDP(ctx, Spec{Type: "UDP", Target: addrOK, Opts: map[string]string{"template": "sip", "retransmit": "0"}})
	if res.Vote != VoteOK || res.Detail != "SIP 200 OK" {
		t.Fatalf("expected SIP 200 OK, got %+v", res)
	}

	// 401 Unauthorized -> ReasonAuthError.
	addrAuth := startMockUDP(t, func(pc net.PacketConn, addr net.Addr, pkt []byte) {
		callID := extractSIPHeader(pkt, "Call-ID")
		cseq := extractSIPHeader(pkt, "CSeq")
		_, _ = pc.WriteTo([]byte("SIP/2.0 401 Unauthorized\r\nCall-ID: "+callID+"\r\nCSeq: "+cseq+"\r\nContent-Length: 0\r\n\r\n"), addr)
	})
	res = runUDP(ctx, Spec{Type: "UDP", Target: addrAuth, Opts: map[string]string{"template": "sip", "retransmit": "0"}})
	if res.Vote != VoteFail || res.Reason != ReasonAuthError {
		t.Fatalf("expected SIP auth error, got %+v", res)
	}

	// 503 Service Unavailable -> ReasonProtoError.
	addrErr := startMockUDP(t, func(pc net.PacketConn, addr net.Addr, pkt []byte) {
		callID := extractSIPHeader(pkt, "Call-ID")
		cseq := extractSIPHeader(pkt, "CSeq")
		_, _ = pc.WriteTo([]byte("SIP/2.0 503 Service Unavailable\r\nCall-ID: "+callID+"\r\nCSeq: "+cseq+"\r\nContent-Length: 0\r\n\r\n"), addr)
	})
	res = runUDP(ctx, Spec{Type: "UDP", Target: addrErr, Opts: map[string]string{"template": "sip", "retransmit": "0"}})
	if res.Vote != VoteFail || res.Reason != ReasonProtoError {
		t.Fatalf("expected SIP proto error, got %+v", res)
	}
}

func TestSNMPTrapProbe(t *testing.T) {
	pkt := snmpTrap("trapSecret99")
	if len(pkt) == 0 || pkt[0] != berSeq || !bytes.Contains(pkt, []byte("trapSecret99")) || !bytes.Contains(pkt, []byte("unagikuma-probe")) {
		t.Fatalf("unexpected snmpTrap packet: %x", pkt)
	}
	masked := maskCommunity(pkt, "trapSecret99")
	if bytes.Contains(masked, []byte("trapSecret99")) {
		t.Fatal("maskCommunity left SNMP community visible")
	}

	received := make(chan []byte, 1)
	addr := startMockUDP(t, func(pc net.PacketConn, peer net.Addr, b []byte) {
		select {
		case received <- b:
		default:
		}
		_, _ = pc.WriteTo([]byte{0x00}, peer)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res := runUDP(ctx, Spec{Type: "UDP", Target: addr, Opts: map[string]string{
		"template":   "snmptrap",
		"community":  "trapSecret99",
		"host-check": "off",
	}})
	if res.Reason == ReasonPlatform {
		t.Skip("platform does not report UDP ICMP unreachable errors")
	}
	if res.Vote != VoteOK || res.Depth != keywords.L1 {
		t.Fatalf("expected snmptrap L1 OK, got %+v", res)
	}
	select {
	case got := <-received:
		if !bytes.Contains(got, []byte("trapSecret99")) {
			t.Fatalf("mock trap listener did not receive community string: %x", got)
		}
	case <-time.After(time.Second):
		t.Fatal("mock trap listener received no datagram")
	}
}
