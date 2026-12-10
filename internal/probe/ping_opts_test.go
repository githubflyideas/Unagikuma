package probe

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

func TestPingNewOptionsBounded(t *testing.T) {
	for _, bad := range []string{"source=localhost", "source=999.1.1.1", "source=10.0.0.0/8", "source=", "source=0.0.0.0", "source=::", "source=224.0.0.1",
		"echo-timeout=50ms", "echo-timeout=61s", "echo-timeout=abc", "echo-timeout=-1s"} {
		k, v, _ := strings.Cut(bad, "=")
		if err := Validate(Spec{Type: "PING", Target: "192.0.2.1", Opts: map[string]string{k: v}}); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	for _, good := range []string{"source=192.0.2.9", "source=::1", "echo-timeout=100ms", "echo-timeout=60s", "echo-timeout=2s"} {
		k, v, _ := strings.Cut(good, "=")
		if err := Validate(Spec{Type: "PING", Target: "192.0.2.1", Opts: map[string]string{k: v}}); err != nil {
			t.Errorf("%s refused: %v", good, err)
		}
	}
}

// A reply that comes after echo-timeout is a lost packet, not a slow one.
func TestPingEchoTimeout(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.1")
	mk := func(age time.Duration) *pinger {
		pg := &pinger{ip: ip, proto: 1, reply: icmp.Type(ipv4.ICMPTypeEchoReply), nonce: make([]byte, 32), echoTimeout: time.Second,
			sent: map[int]time.Time{1: time.Now().Add(-age)}}
		pg.nonce[2], pg.nonce[3] = 0, 1
		return pg
	}
	reply := func(pg *pinger) *icmp.Message {
		d := append([]byte(nil), pg.nonce...)
		d[2], d[3] = 0, 1
		return &icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{ID: 1, Seq: 1, Data: d}}
	}
	from := &net.IPAddr{IP: net.ParseIP("192.0.2.1")}
	on := mk(200 * time.Millisecond)
	on.message(reply(on), from)
	if len(on.rtts) != 1 {
		t.Errorf("a reply within the timeout was dropped")
	}
	late := mk(1500 * time.Millisecond)
	late.message(reply(late), from)
	if len(late.rtts) != 0 {
		t.Errorf("a reply after the timeout counted: %v", late.rtts)
	}
}

// With a name that has both address families a failed run is tried on the
// other one, so the check can send twice; the budget counts for that.
func TestPingSendBudgetCountsTheRetry(t *testing.T) {
	one := SendBytes(Spec{Type: "PING", Target: "192.0.2.1"})
	if one == 0 {
		t.Fatal("ping sends nothing?")
	}
	if got := SendBytes(Spec{Type: "PING", Target: "example.net"}); got != 2*one {
		t.Errorf("a name = %d, want %d (two families)", got, 2*one)
	}
	if got := SendBytes(Spec{Type: "PING", Target: "example.net", Opts: map[string]string{"family": "4"}}); got != one {
		t.Errorf("family=4 = %d, want %d", got, one)
	}
	if got := SendBytes(Spec{Type: "PING", Target: "2001:db8::1"}); got != one {
		t.Errorf("an address = %d, want %d", got, one)
	}
}

func TestPingSourceMustMatchTheFamily(t *testing.T) {
	r := runPing(context.Background(), Spec{Type: "PING", Target: "192.0.2.1", Opts: map[string]string{"source": "2001:db8::9"}})
	if r.Vote == VoteOK || !strings.Contains(r.Detail, "source") {
		t.Errorf("mismatched source: %+v", r)
	}
}

// Live, where this process may open an ICMP socket (skipped otherwise).
func TestPingLiveSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	run := func(src string) Result {
		o := map[string]string{"count": "2", "interval": "20ms", "echo-timeout": "1s", "fallback": "off"}
		if src != "" {
			o["source"] = src
		}
		return runPing(ctx, Spec{Type: "PING", Target: "127.0.0.1", Opts: o})
	}
	r := run("")
	if r.Reason == ReasonPrivilege || r.Reason == ReasonPlatform {
		t.Skip("no ICMP socket here: " + r.Detail)
	}
	if r.Vote != VoteOK {
		t.Fatalf("loopback ping: %+v", r)
	}
	if r := run("127.0.0.1"); r.Vote != VoteOK {
		t.Errorf("from 127.0.0.1: %+v", r)
	}
	if r := run("192.0.2.77"); r.Reason == ReasonPlatform || r.Reason == ReasonPrivilege {
		t.Log("this platform cannot bind a source address: " + r.Detail)
	} else if r.Vote == VoteOK || r.Reason != ReasonNoRoute || !strings.Contains(r.Detail, "source") {
		t.Errorf("a source this machine does not have: %+v", r)
	}
}
