package probe

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func mcVarint(n int) []byte {
	var b []byte
	u := uint32(n)
	for {
		if u&^0x7f == 0 {
			return append(b, byte(u))
		}
		b = append(b, byte(u&0x7f|0x80))
		u >>= 7
	}
}

func mcStatus(json string) []byte {
	body := append([]byte{0x00}, mcVarint(len(json))...)
	body = append(body, json...)
	return append(mcVarint(len(body)), body...)
}

// minecraftServer reads the handshake and the status request, then answers with reply.
func minecraftServer(reply func(net.Conn)) func(net.Conn) {
	return func(s net.Conn) {
		buf := make([]byte, 512)
		got := 0
		for got < 4 { // the handshake and the request arrive in one or two writes
			n, err := s.Read(buf[got:])
			if err != nil {
				return
			}
			got += n
			if got > 3 && buf[got-2] == 0x01 && buf[got-1] == 0x00 {
				break
			}
		}
		reply(s)
	}
}

func TestMinecraftCheck(t *testing.T) {
	run := func(reply func(net.Conn)) Result {
		return pipeServe(t, minecraftServer(reply), func(c net.Conn) Result {
			return minecraftCheck(c, "mc.example.net", "25565", opts{}, okResult())
		})
	}
	ok := run(func(s net.Conn) {
		s.Write(mcStatus(`{"version":{"name":"1.21","protocol":767},"players":{"max":20,"online":3},"description":{"text":"hi"}}`))
	})
	want(t, ok, VoteOK, ReasonOK)
	if ok.Metrics["minecraft.players"] != 3 || !strings.Contains(ok.Detail, "1.21") {
		t.Errorf("detail/metrics: %q %v", ok.Detail, ok.Metrics)
	}
	// Misbehaving servers end as down, in bounded time and memory.
	want(t, run(func(s net.Conn) { s.Write(mcStatus(`not json`)) }), VoteFail, ReasonProtoError)
	want(t, run(func(s net.Conn) { s.Write(mcStatus(`{"players":"x"}`)) }), VoteFail, ReasonProtoError)
	want(t, run(func(s net.Conn) { s.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n")) }), VoteFail, ReasonProtoError)
	// A length that promises 2 GiB is refused before anything is read.
	want(t, run(func(s net.Conn) { s.Write(mcVarint(1 << 30)) }), VoteFail, ReasonProtoError)
	// A varint that never ends.
	want(t, run(func(s net.Conn) { s.Write([]byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80}) }), VoteFail, ReasonProtoError)
	// A wrong packet id.
	want(t, run(func(s net.Conn) {
		b := []byte{0x07, 0x05, 0x01, 'a', 'b', 'c', 'd'}
		s.Write(b)
	}), VoteFail, ReasonProtoError)
	// Hang up at once.
	want(t, run(func(s net.Conn) {}), VoteFail, ReasonProtoError)
}

// Endless data after a short promised frame must not be read to the end.
func TestMinecraftEndlessReply(t *testing.T) {
	c, s := net.Pipe()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_ = s.SetDeadline(time.Now().Add(5 * time.Second))
	sent := make(chan int, 1)
	go func() {
		defer s.Close()
		buf := make([]byte, 512)
		_, _ = s.Read(buf) // handshake and request in one write
		n := 0
		chunk := make([]byte, 4096)
		_, _ = s.Write(mcVarint(100 << 10)) // promises 100 KiB, a status reply is never that much of JSON
		for n < 8<<20 {
			w, err := s.Write(chunk)
			n += w
			if err != nil {
				break
			}
		}
		sent <- n
	}()
	r := minecraftCheck(c, "h", "25565", opts{}, okResult())
	c.Close() // the server's writes now fail
	want(t, r, VoteFail, ReasonProtoError)
	if n := <-sent; n > 1<<20 {
		t.Errorf("read %d bytes of an endless reply", n)
	}
	_ = io.Discard
	_ = binary.BigEndian
}

// Through the whole check: connect, speak, judge.
func TestMinecraftOverTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 512)
				_, _ = c.Read(buf)
				c.Write(mcStatus(`{"version":{"name":"Paper 1.21"},"players":{"online":7,"max":50}}`))
			}()
		}
	}()
	r := Run(t.Context(), Spec{Type: "TCP", Target: ln.Addr().String(), Timeout: 3 * time.Second, Opts: map[string]string{"proto": "minecraft"}})
	if r.Vote != VoteOK || r.Metrics["minecraft.players"] != 7 {
		t.Fatalf("%+v", r)
	}
}
