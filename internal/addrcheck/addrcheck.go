// Package addrcheck judges the host part of a monitor target when new
// input arrives. Three classes:
//
//   - Impossible forms (10.0.0.256, five numeric labels) are refused:
//     they are not an IP address and never a host name either, because a
//     top-level label of digits alone does not exist.
//   - So are names with a character no host name has (a comma, a quote,
//     a blank).
//   - Ambiguous forms (010.0.0.1, 127.1, 0x7f.0.0.1, 2130706433) are
//     refused with the plain dotted-quad form suggested. Some systems
//     read these as addresses, each in its own way; silently picking a
//     reading is how a check ends up aimed somewhere else than written.
//   - Legitimate special forms are accepted: an IPv6 zone
//     (fe80::1%eth0), a .local name, a single-label name (nas), a
//     trailing dot (example.com.), an underscore name
//     (_dmarc.example.com).
//
// Check has no opinion on ordinary host names or on IPv6 syntax; the
// validators that already own those keep owning them. It also has no
// opinion on a reference (${env:HOST}): the value is not known here.
package addrcheck

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// Error is a refused address form. Suggestion is the plain form to
// write instead, or "" when the form is impossible and no address can
// be guessed. The fields let callers word the refusal in the user's
// language; Error() is the English wording.
type Error struct {
	Host       string
	Suggestion string
}

func (e *Error) Error() string {
	if e.Suggestion == "" {
		return fmt.Sprintf("%q is not a valid IP address or host name", e.Host)
	}
	return fmt.Sprintf("%q can be read more than one way; write %s if that is the address you mean",
		e.Host, e.Suggestion)
}

// impossible are the characters no name server has in a host name: two
// addresses joined by a comma, a pasted quote or bracket.
const impossible = " \t,;!'\"`()<>{}|\\^&=+*?#"

// Check returns nil when host may be used as written, or an *Error
// naming the input and, for an ambiguous form, suggesting the plain
// form to write instead. Nothing is rewritten: the caller refuses the
// input and the user decides.
func Check(host string) error {
	h := strings.Trim(host, "[]")
	if h == "" || strings.Contains(h, "$") {
		return nil
	}
	if strings.ContainsAny(h, impossible) {
		return &Error{Host: host}
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return nil // a plain IP address, zone included
	}
	if strings.Contains(h, ":") {
		return nil // IPv6 syntax is another validator's business
	}
	labels := strings.Split(strings.TrimSuffix(h, "."), ".")
	parts := make([]uint64, len(labels))
	plain := true // every label plain decimal, no leading zero, no hex
	for i, l := range labels {
		v, form, ok := part(l)
		if !ok {
			return nil // a host name label: not this package's business
		}
		parts[i] = v
		if form != formDecimal {
			plain = false
		}
	}
	// Every label is a number: the writer meant an IPv4 address.
	n := len(parts)
	if n > 4 {
		return &Error{Host: host}
	}
	for _, v := range parts[:n-1] {
		if v > 255 {
			return &Error{Host: host}
		}
	}
	// The last part fills the remaining bytes (the inet_aton reading);
	// a part that does not fit is impossible, not ambiguous.
	if parts[n-1] > (uint64(1)<<(8*(5-n)))-1 {
		return &Error{Host: host}
	}
	if n == 4 && plain {
		return nil // a plain dotted quad (ParseAddr already agreed)
	}
	quad := make([]string, 4)
	for i := 0; i < n-1; i++ {
		quad[i] = strconv.FormatUint(parts[i], 10)
	}
	last := parts[n-1]
	for i := 3; i >= n-1; i-- {
		quad[i] = strconv.FormatUint(last&0xff, 10)
		last >>= 8
	}
	return &Error{Host: host, Suggestion: strings.Join(quad, ".")}
}

type partForm int

const (
	formDecimal partForm = iota // plain decimal, no leading zero
	formPadded                  // decimal with a leading zero (010)
	formHex                     // 0x7f
)

// part reads one numeric label. A label that is not a number at all
// reports ok=false. A number too large for any address reports a value
// above every limit, so the caller refuses it as impossible.
func part(l string) (uint64, partForm, bool) {
	if l == "" {
		return 0, 0, false
	}
	if len(l) > 2 && l[0] == '0' && (l[1] == 'x' || l[1] == 'X') {
		for _, c := range l[2:] {
			if !isHex(c) {
				return 0, 0, false
			}
		}
		v, err := strconv.ParseUint(l[2:], 16, 64)
		if err != nil {
			return ^uint64(0), formHex, true
		}
		return v, formHex, true
	}
	for _, c := range l {
		if c < '0' || c > '9' {
			return 0, 0, false
		}
	}
	v, err := strconv.ParseUint(l, 10, 64)
	if err != nil {
		return ^uint64(0), formPadded, true
	}
	if len(l) > 1 && l[0] == '0' {
		return v, formPadded, true
	}
	return v, formDecimal, true
}

func isHex(c rune) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// TargetHost extracts the host part of a monitor target of the given
// type. ok=false means the type has no address target (a script, a
// service name, a container) or the target's shape is not one this
// package reads; shape errors belong to the configuration builder.
func TargetHost(typ, target string) (string, bool) {
	switch strings.ToUpper(typ) {
	case "HTTP":
		u, err := url.Parse(target)
		if err != nil || u.Host == "" {
			return "", false
		}
		return u.Hostname(), true
	case "APP":
		if strings.Contains(target, "://") {
			u, err := url.Parse(target)
			if err != nil || u.Host == "" {
				return "", false
			}
			return u.Hostname(), true
		}
		return hostPort(target), true
	case "TCP", "UDP":
		h, _, err := net.SplitHostPort(target)
		if err != nil {
			return "", false
		}
		return h, true
	case "REDIS", "POSTGRES", "MYSQL", "GRPC", "SMTP", "WEBSOCKET", "MQTT",
		"AMQP", "MONGODB", "SSH", "KAFKA", "MSSQL", "ORACLE", "MINECRAFT", "SFTP",
		"DNS", "NTP", "SNMP", "SYSLOG", "SIP", "RADIUS", "STEAM":
		return hostPort(target), true
	case "PING", "DOMAIN":
		return strings.Trim(target, "[]"), true
	}
	return "", false
}

// hostPort is the host of a host or host:port target.
func hostPort(target string) string {
	if h, _, err := net.SplitHostPort(target); err == nil {
		return h
	}
	return strings.Trim(target, "[]")
}

// CheckTarget is Check on the host part of a monitor target. A type
// with no address target always passes.
func CheckTarget(typ, target string) error {
	host, ok := TargetHost(typ, target)
	if !ok {
		return nil
	}
	return Check(host)
}

// metadataAddrs are the cloud metadata and credential addresses a check
// may reach only when its record lifts the guard (allow-metadata=yes): the
// instance metadata services, and the container credential endpoints of
// ECS task roles (169.254.170.2) and EKS Pod Identity (169.254.170.23,
// fd00:ec2::23). The rest of link-local is the user's network to check.
var metadataAddrs = []netip.Addr{
	netip.MustParseAddr("169.254.169.254"),
	netip.MustParseAddr("169.254.170.2"),
	netip.MustParseAddr("169.254.170.23"),
	netip.MustParseAddr("100.100.100.200"),
	netip.MustParseAddr("fd00:ec2::254"),
	netip.MustParseAddr("fd00:ec2::23"),
}

// LocalHost reports a host written as this machine itself or as a cloud
// metadata address: a localhost name, a loopback or unspecified address,
// or a metadata address. An ambiguous numeric form (2130706433, 127.1)
// counts as the address it would be read as. A name that merely resolves
// here is not seen by this; the dial guard judges resolved addresses.
func LocalHost(host string) bool { return classifyHost(host) != hostElsewhere }

// ThisMachineHost reports a host written as this machine itself (a
// localhost name, a loopback or unspecified address), not a metadata
// address: aiming at metadata does not aim at this machine.
func ThisMachineHost(host string) bool { return classifyHost(host) == hostThisMachine }

type hostClass int

const (
	hostElsewhere hostClass = iota
	hostThisMachine
	hostMetadata
)

func classifyHost(host string) hostClass {
	h := strings.TrimSuffix(strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]"), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return hostThisMachine
	}
	if a, err := netip.ParseAddr(h); err == nil {
		return classifyAddr(a)
	}
	if err := Check(h); err == nil {
		return hostElsewhere
	} else {
		var ae *Error
		if errors.As(err, &ae) && ae.Suggestion != "" {
			if a, err := netip.ParseAddr(ae.Suggestion); err == nil {
				return classifyAddr(a)
			}
		}
	}
	return hostElsewhere
}

func classifyAddr(a netip.Addr) hostClass {
	a = a.Unmap()
	switch {
	case a.IsLoopback() || a.IsUnspecified():
		return hostThisMachine
	case MetadataAddr(a):
		return hostMetadata
	}
	return hostElsewhere
}

// MetadataAddr reports a cloud metadata address.
func MetadataAddr(a netip.Addr) bool {
	a = a.Unmap()
	for _, m := range metadataAddrs {
		if a == m {
			return true
		}
	}
	return false
}
