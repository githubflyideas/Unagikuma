package probe

import (
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// What one check may put on the wire. A monitor sends what its author
// wrote, so the numbers someone sets in a hurry (a 2 MB body, a 1400-byte
// ping every second, a datagram that fragments) are bounded here instead
// of turning Unagikuma into a traffic source aimed at their own service.
const (
	// MaxRunBytes is the most one run of a check sends: payload and, for
	// ping and UDP, the IP and transport headers.
	MaxRunBytes = 64 << 10
	// MaxDatagram is the largest UDP payload: one 1500-byte packet, so it
	// is never fragmented.
	MaxDatagram = 1472
	// MaxBytesPerSecond is what one monitor may send on average:
	// SendBytes x attempts / interval.
	MaxBytesPerSecond = 16 << 10
	// MinEchoGap is the shortest wait between two echoes of one ping run.
	MinEchoGap = 10 * time.Millisecond

	headerBytes = 28 // IPv4 + ICMP or UDP header

	// What all the monitors of one host may send it together. Each is within
	// its own limit; a hundred of them are still an attack on the host. This
	// machine itself is exempt: it is nobody's victim.
	MaxTargetBytesPerSecond = 64 << 10
	MaxTargetRunsPerSecond  = 100
	// MinRunBytes is what a run of a check counts for in the host total at
	// least: a small request still costs the host a connection.
	MinRunBytes = 200
)

// SendBytes is how many bytes one run of the check sends, as far as the
// monitor's own options decide it. Checks whose request is fixed and small
// (a DNS question, an NTP packet, a login) count as 0.
func SendBytes(s Spec) int {
	o := opts(s.Opts)
	switch strings.ToUpper(s.Type) {
	case "HTTP":
		return len(o.str("body", ""))
	case "TCP":
		if o.has("proto") {
			return 0
		}
		return len(tcpSend(o))
	case "PING":
		count, _ := o.intOpt("count", 3, 1, 20)
		size, _ := o.intOpt("size", 32, 8, 1400)
		n := count * (size + headerBytes)
		// A name with both families may be tried on the second one too.
		if o.str("family", "") == "" {
			if _, err := netip.ParseAddr(strings.Trim(s.Target, "[]")); err != nil {
				n *= 2
			}
		}
		return n
	case "UDP":
		switch strings.ToLower(o.str("template", "")) {
		case "raw":
			return len(rawPayload(o)) + headerBytes
		case "echo":
			size, _ := o.intOpt("size", 24, 4, 1024)
			return size + headerBytes
		}
	}
	return 0
}

// tcpSend is the bytes a TCP check writes after connecting.
func tcpSend(o opts) []byte {
	if v := o.str("send-hex", ""); v != "" {
		b, _ := decodeHex(v)
		return b
	}
	return unescape(o.str("send", ""))
}

// checkRunBytes refuses a check that sends more than one run may.
func checkRunBytes(s Spec) error {
	if n := SendBytes(s); n > MaxRunBytes {
		return fmt.Errorf("it would send %d bytes in one run: at most %d", n, MaxRunBytes)
	}
	return nil
}

// CheckRate refuses a monitor whose requests, over its attempts, average
// more than MaxBytesPerSecond for its interval.
func CheckRate(s Spec, attempts int, interval time.Duration) error {
	if interval <= 0 || attempts < 1 {
		return nil
	}
	perSecond := float64(SendBytes(s)) * float64(attempts) / interval.Seconds()
	if perSecond > MaxBytesPerSecond {
		return fmt.Errorf("it would send %.0f bytes per second (%d bytes x %d attempts every %s): at most %d; lengthen the interval or shrink the payload",
			perSecond, SendBytes(s), attempts, interval, MaxBytesPerSecond)
	}
	return nil
}

// Load is one monitor's sending, for the total on one host.
type Load struct {
	Host     string
	Bytes    int // SendBytes of one run
	Attempts int
	Interval time.Duration
	Nodes    int // machines that check it (1 when not known)
	Disabled bool
}

// CheckTargetLoads adds the loads host by host, in order, and returns for
// each one the error it earns when it is the one that takes its host past
// MaxTargetBytesPerSecond or MaxTargetRunsPerSecond (nil otherwise).
func CheckTargetLoads(loads []Load) []error {
	errs := make([]error, len(loads))
	type sum struct{ bytes, runs float64 }
	total := map[string]*sum{}
	for i, l := range loads {
		h := strings.ToLower(strings.Trim(l.Host, "[]"))
		if l.Disabled || h == "" || l.Interval <= 0 || exemptHost(h) {
			continue
		}
		att, nodes := max(l.Attempts, 1), max(l.Nodes, 1)
		// A run a second is the steady state; the attempts are what a failing
		// check adds to the bytes, as for the monitor itself.
		runs := float64(nodes) / l.Interval.Seconds()
		bytes := runs * float64(att) * float64(max(l.Bytes, MinRunBytes))
		t := total[h]
		if t == nil {
			t = &sum{}
			total[h] = t
		}
		before := *t
		t.bytes += bytes
		t.runs += runs
		switch {
		case t.runs > MaxTargetRunsPerSecond && before.runs <= MaxTargetRunsPerSecond:
			errs[i] = fmt.Errorf("%s would get %.0f checks per second from all the monitors that check it: at most %d; lengthen intervals or drop monitors", h, t.runs, MaxTargetRunsPerSecond)
		case t.bytes > MaxTargetBytesPerSecond && before.bytes <= MaxTargetBytesPerSecond:
			errs[i] = fmt.Errorf("%s would get %.0f bytes per second from all the monitors that check it: at most %d; lengthen intervals or shrink payloads", h, t.bytes, MaxTargetBytesPerSecond)
		}
	}
	return errs
}

// exemptHost: this machine and its loopback names.
func exemptHost(h string) bool {
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	a, err := netip.ParseAddr(h)
	return err == nil && (a.IsLoopback() || a.IsUnspecified())
}
