package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

var tcpOpts = map[string]bool{
	"send": true, "send-hex": true, "expect": true, "expect-hex": true, "expect-regex": true, "assert-match": true,
	"tls": true, "servername": true, "insecure": true, "cert-days": true, "cert-critical-days": true,
}

func validateTCP(target string, o opts) error {
	allowed := map[string]bool{}
	for k := range tcpOpts {
		allowed[k] = true
	}
	for k := range protoOpts {
		allowed[k] = true
	}
	if err := rejectUnknown(o, allowed, assertPrefix); err != nil {
		return err
	}
	if err := validateProto(o); err != nil {
		return err
	}
	if _, _, err := splitHostPort(target); err != nil {
		return err
	}
	if o.has("send") && o.has("send-hex") {
		return errors.New("use send or send-hex, not both")
	}
	if v := o.str("send-hex", ""); v != "" {
		if _, err := decodeHex(v); err != nil {
			return fmt.Errorf("send-hex: %v", err)
		}
	}
	if v := o.str("expect-hex", ""); v != "" {
		if _, err := decodeHex(v); err != nil {
			return fmt.Errorf("expect-hex: %v", err)
		}
	}
	if _, err := regexpOpt(o, "expect-regex"); err != nil {
		return err
	}
	if o.has("proto") && hasAssertOpts(o) {
		return errors.New("assert options apply only to raw TCP checks")
	}
	if !o.has("proto") {
		if _, _, err := parseAssertions(assertRaw, o); err != nil {
			return err
		}
	}
	for _, k := range []string{"tls", "insecure"} {
		if _, err := o.boolOpt(k, false); err != nil {
			return err
		}
	}
	for _, k := range []string{"cert-days", "cert-critical-days"} {
		if _, err := o.intOpt(k, 0, 0, 3650); err != nil {
			return err
		}
	}
	return nil
}

// decodeHex accepts "de ad be ef", "deadbeef" and "de:ad".
func decodeHex(s string) ([]byte, error) {
	s = strings.NewReplacer(" ", "", ":", "", "0x", "").Replace(s)
	return hex.DecodeString(s)
}

// unescape interprets \r \n \t \\ \xHH in send/expect strings.
func unescape(s string) []byte {
	var b bytes.Buffer
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		switch s[i] {
		case 'r':
			b.WriteByte('\r')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case '0':
			b.WriteByte(0)
		case 'x':
			if i+2 < len(s) {
				if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
					b.WriteByte(byte(v))
					i += 2
					continue
				}
			}
			b.WriteString(`\x`)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.Bytes()
}

func runTCP(ctx context.Context, s Spec) Result {
	o := opts(s.Opts)
	if r, held := logins.refusal(s); held {
		return r
	}
	host, port, _ := splitHostPort(s.Target)
	ips, err := resolveDial(ctx, host, o)
	if err != nil {
		return classify(err, false, o)
	}
	start := time.Now()
	var d net.Dialer
	conn, addr, err := dialAny(ctx, &d, ips, strconv.Itoa(port))
	if err != nil {
		r := classify(err, false, o)
		r.Evidence = &Evidence{Peer: addr}
		return r
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	r := ok("TCP connect ok")
	r.Latency = time.Since(start)
	r.Metrics = map[string]float64{"latency_ms": ms(r.Latency)}
	r.Evidence = &Evidence{Peer: addr}

	if o.on("tls") {
		sn := o.str("servername", host)
		tc := tls.Client(conn, &tls.Config{ServerName: sn, InsecureSkipVerify: o.on("insecure"), NextProtos: tlsALPN(o)}) //nolint:gosec // opt-in
		if err := tc.HandshakeContext(ctx); err != nil {
			return failKeep(r, ReasonTLS, "TLS handshake failed: %v", rootErr(err))
		}
		cs := tc.ConnectionState()
		r = annotateTLS(r, &cs)
		r.Detail = "TLS ok (" + tls.VersionName(cs.Version) + ")"
		if len(cs.PeerCertificates) > 0 {
			if res, done := certDays(r, o, cs.PeerCertificates[0], start); done {
				return res
			}
			r = certAnnotate(r, o, cs.PeerCertificates[0], start)
		}
		conn = tc
		r.Latency = time.Since(start)
	}

	if o.has("proto") {
		r = runProto(ctx, conn, host, o, r, start)
		logins.note(s, r)
		return r
	}

	var send []byte
	if v := o.str("send-hex", ""); v != "" {
		var herr error
		if send, herr = decodeHex(v); herr != nil {
			return failKeep(r, ReasonConfig, "send-hex: %v", herr)
		}
	} else if v := o.str("send", ""); v != "" {
		send = unescape(v)
	}
	checks, anyMatch, cerr := buildRawChecks(o)
	if cerr != nil {
		return failKeep(r, ReasonConfig, "%v", cerr)
	}
	if len(send) == 0 && len(checks) == 0 {
		return r
	}
	if len(send) > 0 {
		if _, err := conn.Write(send); err != nil {
			res := classify(err, false, o)
			res.Detail, res.Evidence, res.Latency = oneLine("send failed: "+rootErr(err).Error()), r.Evidence, r.Latency
			return res
		}
	}
	const tcpReplyCap = 4096
	buf := make([]byte, 0, tcpReplyCap)
	chunk := make([]byte, 1024)
	// Send-only (no assertion): nothing to read, do not wait for a reply.
	for len(checks) > 0 && len(buf) < tcpReplyCap {
		if len(buf) > 0 && (rawNegFailed(buf, checks, anyMatch) || rawSettled(buf, checks, anyMatch)) {
			break
		}
		rem := tcpReplyCap - len(buf)
		if rem > len(chunk) {
			rem = len(chunk)
		}
		n, err := conn.Read(chunk[:rem])
		buf = append(buf, chunk[:n]...)
		if err != nil {
			break
		}
	}
	decoded := r.Evidence.Decoded // the TLS lines, when tls=yes
	r.Evidence = newEvidence(addr, send, buf)
	r.Evidence.Decoded = append(r.Evidence.Decoded, decoded...)
	r.Latency = time.Since(start)
	if len(checks) > 0 {
		if msg, ok := evalRawChecks(buf, checks, anyMatch); !ok {
			if len(buf) == 0 {
				return failKeep(r, ReasonTimeout, "connected, but no reply arrived")
			}
			return failKeep(r, ReasonAssertFailed, "%s", msg)
		}
	}
	if len(checks) == 0 {
		r.Detail = "sent"
	} else {
		r.Detail = "reply matched"
	}
	return r
}
