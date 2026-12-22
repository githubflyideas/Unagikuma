package probe

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"
)

var a2sQuery = append([]byte{0xff, 0xff, 0xff, 0xff, 'T'}, append([]byte("Source Engine Query"), 0)...)

func a2sInfo(name, mapName string, players, max byte) []byte {
	b := []byte{0xff, 0xff, 0xff, 0xff, 'I', 17}
	for _, s := range []string{name, mapName, "cstrike", "Counter-Strike"} {
		b = append(b, s...)
		b = append(b, 0)
	}
	return append(b, 0x0a, 0x00, players, max, 0, 'd', 'l', 0, 1)
}

// fakeA2S answers from handler(request) on a loopback UDP port.
func fakeA2S(t *testing.T, handler func(req []byte, c *net.UDPConn, to *net.UDPAddr)) string {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			handler(append([]byte(nil), buf[:n]...), c, from)
		}
	}()
	return c.LocalAddr().String()
}

func probeA2S(addr string) Result {
	return Run(context.Background(), Spec{Type: "UDP", Target: addr, Timeout: 1500 * time.Millisecond, Opts: map[string]string{"template": "a2s"}})
}

func TestA2SInfo(t *testing.T) {
	addr := fakeA2S(t, func(req []byte, c *net.UDPConn, to *net.UDPAddr) {
		if bytes.HasPrefix(req, a2sQuery) {
			c.WriteToUDP(a2sInfo("My Server", "de_dust2", 5, 24), to)
		}
	})
	r := probeA2S(addr)
	want(t, r, VoteOK, ReasonOK)
	if r.Metrics["steam.players"] != 5 || r.Metrics["steam.max_players"] != 24 {
		t.Errorf("metrics %v", r.Metrics)
	}
}

// Newer servers answer the first query with a challenge that must be sent back.
func TestA2SChallenge(t *testing.T) {
	ch := []byte{1, 2, 3, 4}
	addr := fakeA2S(t, func(req []byte, c *net.UDPConn, to *net.UDPAddr) {
		if !bytes.HasPrefix(req, a2sQuery) {
			return
		}
		if bytes.Equal(req[len(a2sQuery):], ch) {
			c.WriteToUDP(a2sInfo("S", "m", 1, 2), to)
			return
		}
		c.WriteToUDP(append([]byte{0xff, 0xff, 0xff, 0xff, 'A'}, ch...), to)
	})
	want(t, probeA2S(addr), VoteOK, ReasonOK)
	// A server that always asks for a challenge is not looped on.
	loop := fakeA2S(t, func(req []byte, c *net.UDPConn, to *net.UDPAddr) {
		c.WriteToUDP(append([]byte{0xff, 0xff, 0xff, 0xff, 'A'}, ch...), to)
	})
	want(t, probeA2S(loop), VoteFail, ReasonProtoError)
}

func TestA2SMisbehaving(t *testing.T) {
	reply := func(b []byte) string {
		return fakeA2S(t, func(req []byte, c *net.UDPConn, to *net.UDPAddr) { c.WriteToUDP(b, to) })
	}
	// A reply of another protocol, a truncated one, one with an unterminated
	// string, and one far past a datagram: each ends as down.
	// Not the A2S header: a stray datagram is ignored, so it ends as a timeout.
	if r := probeA2S(reply([]byte("HTTP/1.1 200 OK\r\n\r\n"))); r.Vote != VoteFail {
		t.Errorf("another protocol: %+v", r)
	}
	want(t, probeA2S(reply([]byte{0xff, 0xff, 0xff, 0xff, 'I', 17, 'a'})), VoteFail, ReasonProtoError)
	want(t, probeA2S(reply(append([]byte{0xff, 0xff, 0xff, 0xff, 'I', 17}, bytes.Repeat([]byte("x"), 300)...))), VoteFail, ReasonProtoError)
	if r := probeA2S(reply(bytes.Repeat([]byte{0xff}, 9000))); r.Vote != VoteFail { // too big to be an answer: ignored, so a timeout
		t.Errorf("oversized reply: %+v", r)
	}
	// Silence is a timeout.
	silent := fakeA2S(t, func([]byte, *net.UDPConn, *net.UDPAddr) {})
	if r := probeA2S(silent); r.Vote != VoteFail {
		t.Errorf("silence: %+v", r)
	}
}

func TestA2SRejectsOptions(t *testing.T) {
	if err := Validate(Spec{Type: "UDP", Target: "10.0.0.1:27015", Opts: map[string]string{"template": "a2s", "send": "x"}}); err == nil {
		t.Error("send= accepted on a2s")
	}
	if err := Validate(Spec{Type: "UDP", Target: "10.0.0.1:27015", Opts: map[string]string{"template": "a2s"}}); err != nil {
		t.Errorf("plain a2s: %v", err)
	}
}
