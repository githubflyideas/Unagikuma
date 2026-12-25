package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sort"
	"syscall"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

var pingOpts = map[string]bool{"count": true, "interval": true, "loss": true, "rtt": true, "size": true, "fallback": true, "source": true, "echo-timeout": true,
	// Value rules, on the loss, jitter or round trip that value= names.
	"value": true, "warn": true, "crit": true, "change": true, "compare": true, "min": true, "for": true, "direction": true}

// pingValues are what value= may name on a PING, with their units.
var pingValues = map[string]string{"loss": "%", "jitter": "s", "rtt": "s"}

// pingUnit is the unit of the number a PING's rules judge.
func pingUnit(o opts) string { return pingValues[o.str("value", "")] }

func validatePing(o opts) error {
	if err := rejectUnknown(o, pingOpts); err != nil {
		return err
	}
	if _, err := o.intOpt("count", 3, 1, 20); err != nil {
		return err
	}
	if n, err := o.intOpt("size", 32, 0, 1400); err != nil || n > 0 && n < 8 {
		return errors.New("size: want 0 (no payload) or 8 to 1400 bytes")
	}
	if v := o.str("value", ""); o.has("value") && pingValues[v] == "" {
		return fmt.Errorf("value=%s: a PING judges loss, jitter or rtt", v)
	}
	if rulesSet(o) && !o.has("value") {
		return errors.New("warn=, crit= and change= on a PING need value=loss, jitter or rtt")
	}
	if err := validateValueRules(o, pingUnit(o)); err != nil {
		return err
	}
	if gap, err := o.durOpt("interval", 0); err != nil {
		return err
	} else if o.has("interval") && gap < MinEchoGap {
		return fmt.Errorf("interval=%s: the gap between echoes is at least %s", gap, MinEchoGap)
	} else if gap > MaxEchoGap {
		return fmt.Errorf("interval=%s: the gap between echoes is at most %s", gap, MaxEchoGap)
	}
	if _, err := o.durIn("rtt", 0, MinRTTLimit, MaxRTTLimit); err != nil {
		return err
	}
	if o.has("source") {
		a, err := netip.ParseAddr(o.str("source", ""))
		if err != nil {
			return fmt.Errorf("source: want an IP address of this machine (a name is not looked up), got %q", o.str("source", ""))
		}
		if a.IsUnspecified() || a.IsMulticast() {
			return fmt.Errorf("source=%s: want a unicast address of this machine", a)
		}
	}
	if et, err := o.durOpt("echo-timeout", 0); err != nil {
		return err
	} else if o.has("echo-timeout") && (et < MinEchoTimeout || et > MaxEchoTimeout) {
		return fmt.Errorf("echo-timeout=%s: between %s and %s", et, MinEchoTimeout, MaxEchoTimeout)
	}
	if f := o.str("fallback", "tcp"); f != "tcp" && f != "off" {
		return fmt.Errorf("fallback=%s: use tcp or off", f)
	}
	_, err := o.percent("loss", 0)
	return err
}

// echo-timeout bounds: a reply later than it counts as lost.
const (
	MinEchoTimeout = 100 * time.Millisecond
	MaxEchoTimeout = time.Minute

	// MaxEchoGap: a longer wait between echoes belongs into the interval
	// of the monitor.
	MaxEchoGap = 10 * time.Second

	// Bounds of rtt= and of max-offset=.
	MinRTTLimit   = time.Millisecond
	MaxRTTLimit   = time.Minute
	MinClockLimit = time.Millisecond
	MaxClockLimit = 24 * time.Hour
)

// errNoICMP: neither unprivileged nor raw ICMP sockets are available.
var errNoICMP = errors.New("cannot open an ICMP socket")

// errBadSource: source= names an address this machine does not have.
var errBadSource = errors.New("source address is not on this machine")

// listenICMP prefers unprivileged ICMP sockets (Linux with
// net.ipv4.ping_group_range, macOS) and falls back to raw sockets.
func listenICMP(v6 bool, source string) (*icmp.PacketConn, bool, error) {
	nets := [][2]string{{"udp4", "0.0.0.0"}, {"ip4:icmp", "0.0.0.0"}}
	if v6 {
		nets = [][2]string{{"udp6", "::"}, {"ip6:ipv6-icmp", "::"}}
	}
	if source != "" {
		nets[0][1], nets[1][1] = source, source
	}
	var lastErr error
	for i, n := range nets {
		c, err := icmp.ListenPacket(n[0], n[1])
		if err == nil {
			return c, i == 0, nil
		}
		lastErr = err
	}
	if source != "" && errors.Is(lastErr, syscall.EADDRNOTAVAIL) {
		return nil, false, errBadSource
	}
	if errors.Is(lastErr, syscall.EPERM) || errors.Is(lastErr, syscall.EACCES) || errors.Is(lastErr, syscall.EPROTONOSUPPORT) {
		return nil, false, errNoICMP
	}
	return nil, false, lastErr
}

// runPing pings the name's address; when the name has both families and
// the first one gets no answer (a host whose IPv6 is not routed, or an
// IPv4-only service behind a name that lists IPv6 first), it tries the
// other with the time that is left, as a browser would.
func runPing(ctx context.Context, s Spec) Result {
	o := opts(s.Opts)
	addrs, err := resolveDial(ctx, s.Target, o)
	if err != nil {
		return classify(err, false, o)
	}
	if len(addrs) < 2 {
		return pingOnce(ctx, s, o, addrs[0])
	}
	first := ctx
	if dl, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		first, cancel = context.WithTimeout(ctx, time.Until(dl)/2)
		defer cancel()
	}
	r := pingOnce(first, s, o, addrs[0])
	if !pingRetryable(r) || ctx.Err() != nil {
		return r
	}
	r2 := pingOnce(ctx, s, o, addrs[1])
	if r2.Vote == VoteOK {
		r2.Detail += fmt.Sprintf(" (%s did not answer)", addrs[0])
		return r2
	}
	return r
}

// pingRetryable: nothing came back, or this host has no way to send.
func pingRetryable(r Result) bool {
	switch r.Reason {
	case ReasonTimeout, ReasonHostUnreachable, ReasonNoRoute, ReasonConfig:
		return r.Vote != VoteOK
	}
	return false
}

func pingOnce(ctx context.Context, s Spec, o opts, ip netip.Addr) Result {
	count, _ := o.intOpt("count", 3, 1, 20)
	size, _ := o.intOpt("size", 32, 0, 1400)
	gap, _ := o.durOpt("interval", 200*time.Millisecond)
	echoTimeout, _ := o.durOpt("echo-timeout", 0)

	source := o.str("source", "")
	if sa, err := netip.ParseAddr(source); source != "" && err == nil && sa.Unmap().Is4() != ip.Is4() {
		return abstain(ReasonConfig, "source=%s is not an IPv%d address, the family of %s", source, map[bool]int{true: 4, false: 6}[ip.Is4()], ip)
	}
	v6 := !ip.Is4()
	conn, dgram, err := listenICMP(v6, source)
	if err != nil {
		if errors.Is(err, errBadSource) {
			return abstain(ReasonNoRoute, "source=%s is not an address of this machine", source)
		}
		if errors.Is(err, errNoICMP) {
			if o.str("fallback", "tcp") == "tcp" {
				return tcpReach(ctx, ip)
			}
			return abstain(ReasonPrivilege, privilegeHint)
		}
		return abstain(ReasonPlatform, "ICMP unavailable: %v", rootErr(err))
	}
	defer conn.Close()
	// The zone names the interface a link-local address lives on;
	// without it the packet has nowhere to go.
	var dst net.Addr = &net.IPAddr{IP: ip.AsSlice(), Zone: ip.Zone()}
	if dgram {
		dst = &net.UDPAddr{IP: ip.AsSlice(), Zone: ip.Zone()}
	}
	pg := &pinger{conn: conn, ip: ip, proto: 1, reply: icmp.Type(ipv4.ICMPTypeEchoReply), sent: map[int]time.Time{}, buf: make([]byte, 1500), echoTimeout: echoTimeout}
	typ := icmp.Type(ipv4.ICMPTypeEcho)
	if v6 {
		pg.proto, typ, pg.reply = 58, ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	}
	// The payload is the nonce: an identifier, the sequence and random
	// bytes a reply must echo. Without a payload (size=0) a reply is
	// matched by the header's identifier and sequence alone.
	var idb [2]byte
	_, _ = rand.Read(idb[:])
	id := int(idb[0])<<8 | int(idb[1])
	pg.id, pg.dgram = id, dgram
	pg.nonce = make([]byte, size)
	_, _ = rand.Read(pg.nonce)
	if size > 0 {
		pg.nonce[0], pg.nonce[1] = idb[0], idb[1]
	}
	deadline, _ := ctx.Deadline()
	readUntil := deadline
	peer := netip.AddrPortFrom(ip, 0).Addr().String()
	var lastReq []byte

	for seq := 1; seq <= count; seq++ {
		payload := append([]byte(nil), pg.nonce...)
		if size > 0 {
			payload[2], payload[3] = byte(seq>>8), byte(seq)
		}
		msg := icmp.Message{Type: typ, Body: &icmp.Echo{ID: id, Seq: seq, Data: payload}}
		b, err := msg.Marshal(nil)
		if err != nil {
			return abstain(ReasonInternal, "%v", err)
		}
		lastReq = b
		pg.sent[seq] = time.Now()
		if _, err := conn.WriteTo(b, dst); err != nil {
			r := classify(err, false, o)
			r.Evidence = &Evidence{Peer: peer}
			return r
		}
		// Collect replies until the next packet is due (or the end).
		next := time.Now().Add(gap)
		if seq == count || next.After(deadline) {
			next = readUntil
			// Nothing answers after echo-timeout: do not wait out the rest of the run.
			if echoTimeout > 0 && seq == count && time.Now().Add(echoTimeout).Before(next) {
				next = time.Now().Add(echoTimeout)
			}
		}
		if err := pg.collect(next, seq == count); err != nil {
			return abstain(ReasonPlatform, "ICMP read failed: %v", rootErr(err))
		}
		if ctx.Err() != nil {
			break
		}
	}
	r := pingVerdict(pg.rtts, count, pg.unreachable, o)
	r.Evidence = newEvidence(peer, lastReq, nil)
	return r
}

// pinger reads the replies to one run of echo requests.
type pinger struct {
	conn        net.PacketConn
	ip          netip.Addr
	proto       int
	reply       icmp.Type
	nonce       []byte
	id          int               // the identifier sent (a datagram socket's kernel may replace it)
	dgram       bool              // an unprivileged ICMP socket: the kernel matches the identifier
	sent        map[int]time.Time // sequence → sent at, until answered
	rtts        []time.Duration   // in arrival order
	unreachable string
	buf         []byte
	echoTimeout time.Duration // a reply later than this counts as lost (0: no limit)
}

// collect reads replies until next, or until every request is answered
// when last. A read error other than the deadline is returned.
func (pg *pinger) collect(next time.Time, last bool) error {
	for time.Now().Before(next) {
		_ = pg.conn.SetReadDeadline(next)
		n, from, err := pg.conn.ReadFrom(pg.buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, os.ErrDeadlineExceeded) {
				return nil
			}
			return err
		}
		if m, err := icmp.ParseMessage(pg.proto, pg.buf[:n]); err == nil {
			pg.message(m, from)
		}
		if len(pg.sent) == 0 && last {
			return nil
		}
	}
	return nil
}

// message records an echo reply or a destination unreachable that quotes
// one of this run's requests.
func (pg *pinger) message(m *icmp.Message, from net.Addr) {
	switch body := m.Body.(type) {
	case *icmp.Echo:
		if m.Type != pg.reply || !sameHost(from, pg.ip) {
			return
		}
		var q int
		if len(pg.nonce) == 0 {
			// No payload to compare: the reply must be as empty, and
			// on a raw socket carry this run's identifier.
			if len(body.Data) != 0 || !pg.dgram && body.ID != pg.id {
				return
			}
			q = body.Seq
		} else {
			if len(body.Data) < 4 || !bytes.Equal(body.Data[4:], pg.nonce[4:]) {
				return
			}
			q = int(body.Data[2])<<8 | int(body.Data[3])
		}
		if t0, ok := pg.sent[q]; ok {
			delete(pg.sent, q)
			if rtt := time.Since(t0); pg.echoTimeout == 0 || rtt <= pg.echoTimeout {
				pg.rtts = append(pg.rtts, rtt)
			}
		}
	case *icmp.DstUnreach:
		if len(body.Data) > 0 && pg.quotes(body.Data) {
			pg.unreachable = fmt.Sprintf("ICMP destination unreachable (code %d) from %v", m.Code, from)
		}
	}
}

// pingVerdict judges count requests from the replies' round trips.
func pingVerdict(rtts []time.Duration, count int, unreachable string, o opts) Result {
	lossMax, _ := o.percent("loss", 0)
	rttMax, _ := o.durOpt("rtt", 0)
	received := len(rtts)
	loss := float64(count-received) / float64(count)
	r := Result{Metrics: map[string]float64{"ping.loss": loss}}
	value := o.str("value", "")
	if value == "loss" {
		// in percent, from whole numbers: 6 of 20 is 30, not 30.000000000000004
		r.Metrics["value"] = float64((count-received)*100) / float64(count)
	}
	if received > 0 {
		r.Metrics["ping.jitter_ms"] = jitter(rtts) // arrival order
		if value == "jitter" && received >= 2 {
			r.Metrics["value"] = r.Metrics["ping.jitter_ms"] / 1000
		}
		sort.Slice(rtts, func(i, j int) bool { return rtts[i] < rtts[j] })
		var sum time.Duration
		for _, d := range rtts {
			sum += d
		}
		avg := sum / time.Duration(received)
		r.Latency = avg
		r.Metrics["ping.rtt_min_ms"] = ms(rtts[0])
		r.Metrics["ping.rtt_avg_ms"] = ms(avg)
		r.Metrics["ping.rtt_max_ms"] = ms(rtts[received-1])
		r.Metrics["latency_ms"] = ms(avg)
		if value == "rtt" {
			r.Metrics["value"] = avg.Seconds()
		}
	}
	switch {
	case received == 0 && unreachable != "":
		r.Vote, r.Reason, r.Detail = VoteFail, ReasonHostUnreachable, unreachable
	case received == 0:
		r.Vote, r.Reason, r.Detail = VoteFail, ReasonTimeout, fmt.Sprintf("no reply to %d echo requests", count)
	case lossMax > 0 && loss > lossMax:
		r.Vote, r.Reason, r.Detail = VoteFail, ReasonAssertFailed, fmt.Sprintf("packet loss %.0f%% above %.0f%%", loss*100, lossMax*100)
	default:
		r.Vote, r.Reason = VoteOK, ReasonOK
		r.Detail = fmt.Sprintf("%d/%d replies, avg %.1f ms", received, count, r.Metrics["ping.rtt_avg_ms"])
		if rttMax > 0 && r.Latency > rttMax {
			r.Degraded = true
			r.Detail += fmt.Sprintf(" (above %s)", rttMax)
		}
		if loss > 0 && lossMax == 0 {
			r.Degraded = true
		}
	}
	return r
}

// nonceTag is the random part of a request that an ICMP error quotes back:
// up to 8 bytes after the ID and sequence, fewer when size= is smaller.
func nonceTag(nonce []byte) []byte {
	return nonce[4:min(len(nonce), 12)]
}

// quotes reports whether an ICMP error quotes one of this run's requests:
// by the nonce, or without a payload by the quoted destination address
// (the quote holds the request's IP header and its first 8 bytes).
func (pg *pinger) quotes(data []byte) bool {
	if len(pg.nonce) > 0 {
		return bytes.Contains(data, nonceTag(pg.nonce))
	}
	return bytes.Contains(data, pg.ip.AsSlice())
}

func sameHost(a net.Addr, ip netip.Addr) bool {
	var got net.IP
	switch x := a.(type) {
	case *net.IPAddr:
		got = x.IP
	case *net.UDPAddr:
		got = x.IP
	default:
		return false
	}
	g, ok := netip.AddrFromSlice(got)
	return ok && g.Unmap() == ip.Unmap()
}

// jitter is the mean absolute difference between consecutive RTTs in
// arrival order, in milliseconds. It is summed in whole nanoseconds and
// divided once, so a limit of exactly that many milliseconds compares
// equal.
func jitter(rtts []time.Duration) float64 {
	if len(rtts) < 2 {
		return 0
	}
	var sum time.Duration
	for i := 1; i < len(rtts); i++ {
		d := rtts[i] - rtts[i-1]
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return float64(sum) / float64(len(rtts)-1) / float64(time.Millisecond)
}

// privilegeHint says how to allow ping for this process.
const privilegeHint = "ping is not allowed for this process: allow unprivileged ping (sysctl net.ipv4.ping_group_range=\"0 2147483647\") or grant CAP_NET_RAW (setcap cap_net_raw+ep, or AmbientCapabilities=CAP_NET_RAW in the systemd unit)"

// tcpReachPorts are knocked when ICMP is not allowed: a host that accepts
// or refuses a connection on any of them is up.
var tcpReachPorts = []uint16{443, 80, 22}

// tcpReach checks that a host is up without ICMP (no ping permission, as
// on a stock Debian or Ubuntu): a connection accepted or refused (TCP RST)
// on a common port proves it answers. A host that says "unreachable" is
// down. When every port stays silent (a firewall drops them) nothing can
// be concluded: the check abstains with a hint rather than raising a false
// alarm.
func tcpReach(ctx context.Context, ip netip.Addr) Result {
	type out struct {
		port uint16
		err  error
		rtt  time.Duration
	}
	ch := make(chan out, len(tcpReachPorts))
	var d net.Dialer
	for _, p := range tcpReachPorts {
		go func(p uint16) {
			t0 := time.Now()
			c, err := d.DialContext(ctx, "tcp", netip.AddrPortFrom(ip, p).String())
			if err == nil {
				c.Close()
			}
			ch <- out{p, err, time.Since(t0)}
		}(p)
	}
	peer := ip.String()
	var unreachable error
	for range tcpReachPorts {
		o := <-ch
		if o.err == nil || isConnRefused(o.err) {
			r := Result{Vote: VoteOK, Reason: ReasonOK, Latency: o.rtt, Evidence: &Evidence{Peer: peer},
				Metrics: map[string]float64{"latency_ms": ms(o.rtt)}}
			r.Detail = fmt.Sprintf("answered on TCP port %d in %.1f ms (checked over TCP: ping is not allowed for this process)", o.port, ms(o.rtt))
			return r
		}
		if errors.Is(o.err, syscall.EHOSTUNREACH) || errors.Is(o.err, syscall.EHOSTDOWN) {
			unreachable = o.err
		}
		if errors.Is(o.err, syscall.ENETUNREACH) {
			return abstain(ReasonNoRoute, "no route from this host (%v)", rootErr(o.err))
		}
	}
	if unreachable != nil {
		r := fail(ReasonHostUnreachable, "host unreachable (checked over TCP: ping is not allowed for this process)")
		r.Evidence = &Evidence{Peer: peer}
		return r
	}
	return abstain(ReasonPrivilege, privilegeHint)
}
