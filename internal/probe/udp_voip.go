package probe

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// ---- SIP (RFC 3261): an OPTIONS request outside any dialog ----

func runSIP(ctx context.Context, p udpPlan, o opts) Result {
	retr, _ := o.intOpt("retransmit", 1, 0, 5)
	u, r, good := dialUDP(ctx, p, o)
	if !good {
		return r
	}
	defer u.Close()
	local := u.c.LocalAddr().(*net.UDPAddr)
	lhost := local.IP.String()
	if local.IP.To4() == nil {
		lhost = "[" + lhost + "]"
	}
	tok := func() string { return hex.EncodeToString(randBytes(6)) }
	callID, branch, tag := tok()+"@"+lhost, "z9hG4bK"+tok(), tok()
	target := strings.TrimSuffix(strings.TrimPrefix(p.host, "["), "]")
	if strings.Contains(target, ":") {
		target = "[" + target + "]"
	}
	req := []byte("OPTIONS sip:" + target + " SIP/2.0\r\n" +
		"Via: SIP/2.0/UDP " + lhost + ":" + strconv.Itoa(local.Port) + ";branch=" + branch + ";rport\r\n" +
		"Max-Forwards: 70\r\n" +
		"From: <sip:unagikuma@" + lhost + ">;tag=" + tag + "\r\n" +
		"To: <sip:" + target + ">\r\n" +
		"Call-ID: " + callID + "\r\n" +
		"CSeq: 1 OPTIONS\r\n" +
		"User-Agent: unagikuma\r\n" +
		"Accept: application/sdp\r\n" +
		"Content-Length: 0\r\n\r\n")
	var status string
	resp, lat, err := u.exchange(ctx, req, retr, func(b []byte) bool {
		head, _, _ := strings.Cut(string(b), "\r\n\r\n")
		lines := strings.Split(head, "\r\n")
		f := strings.Fields(lines[0])
		if len(f) < 2 || f[0] != "SIP/2.0" {
			return false
		}
		var gotCall, gotSeq bool
		for _, l := range lines[1:] {
			k, v, _ := strings.Cut(l, ":")
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "call-id", "i":
				gotCall = strings.TrimSpace(v) == callID
			case "cseq":
				gotSeq = strings.EqualFold(strings.Join(strings.Fields(v), " "), "1 OPTIONS")
			}
		}
		if !gotCall || !gotSeq {
			return false
		}
		if len(f[1]) == 3 && f[1][0] == '1' { // provisional: the final answer follows
			return false
		}
		status = strings.TrimSpace(strings.TrimPrefix(lines[0], "SIP/2.0"))
		return true
	})
	if err != nil {
		return udpFail(u, err, req, o, "")
	}
	res := Result{Latency: lat, Evidence: newEvidence(u.peer, req, resp), Metrics: map[string]float64{"latency_ms": ms(lat)}}
	res.Evidence.Decoded = []Field{{"status", status}}
	code, _ := strconv.Atoi(strings.Fields(status)[0])
	switch {
	case code >= 200 && code < 300:
		res.Vote, res.Reason, res.Detail = VoteOK, ReasonOK, "SIP "+oneLine(status)
	case code == 401 || code == 403 || code == 407:
		res.Vote, res.Reason, res.Detail = VoteFail, ReasonAuthError, "SIP server refuses OPTIONS: "+oneLine(status)
	default:
		res.Vote, res.Reason, res.Detail = VoteFail, ReasonProtoError, "SIP server answered "+oneLine(status)
	}
	return res
}

// ---- RADIUS Status-Server (RFC 5997) ----

func validateRADIUS(o opts) error {
	if o.str("secret", "") == "" {
		return errors.New("template=radius needs secret= (the shared secret signs the Status-Server request)")
	}
	return nil
}

func runRADIUS(ctx context.Context, p udpPlan, o opts) Result {
	retr, _ := o.intOpt("retransmit", 1, 0, 5)
	secret := []byte(o.str("secret", ""))
	u, r, good := dialUDP(ctx, p, o)
	if !good {
		return r
	}
	defer u.Close()
	id := randBytes(1)[0]
	auth := randBytes(16)
	req := make([]byte, 20, 38)
	req[0], req[1] = 12, id // Status-Server
	copy(req[4:], auth)
	req = append(req, 80, 18) // Message-Authenticator, signed over the whole packet
	req = append(req, make([]byte, 16)...)
	binary.BigEndian.PutUint16(req[2:], uint16(len(req)))
	copy(req[22:], hmacMD5(secret, req))
	resp, lat, err := u.exchange(ctx, req, retr, func(b []byte) bool {
		return len(b) >= 20 && b[1] == id && int(binary.BigEndian.Uint16(b[2:])) <= len(b) && radiusReplyValid(b, auth, secret)
	})
	if err != nil {
		return udpFail(u, err, req, o, "no valid reply: the shared secret may be wrong, or this client is not allowed")
	}
	res := Result{Latency: lat, Evidence: newEvidence(u.peer, req, resp), Metrics: map[string]float64{"latency_ms": ms(lat)}}
	names := map[byte]string{2: "Access-Accept", 3: "Access-Reject", 11: "Access-Challenge"}
	name := names[resp[0]]
	if name == "" {
		name = "code " + strconv.Itoa(int(resp[0]))
	}
	res.Evidence.Decoded = []Field{{"code", name}}
	if resp[0] == 2 {
		res.Vote, res.Reason, res.Detail = VoteOK, ReasonOK, "RADIUS Status-Server answered Access-Accept"
	} else {
		res.Vote, res.Reason, res.Detail = VoteFail, ReasonProtoError, fmt.Sprintf("RADIUS Status-Server answered %s, expected Access-Accept", name)
	}
	return res
}

func hmacMD5(key, msg []byte) []byte {
	m := hmac.New(md5.New, key)
	m.Write(msg)
	return m.Sum(nil)
}

// radiusReplyValid checks a reply's response authenticator (RFC 2865 §3)
// and, when it carries one, its Message-Authenticator (RFC 3579 §3.2): a
// datagram that fails either did not come from a server that knows the
// secret, so it is ignored like any other stray datagram.
func radiusReplyValid(b, reqAuth, secret []byte) bool {
	n := int(binary.BigEndian.Uint16(b[2:]))
	if n < 20 {
		return false
	}
	b = b[:n]
	want := md5.Sum(append(append(append(append([]byte{}, b[:4]...), reqAuth...), b[20:]...), secret...))
	if !hmac.Equal(want[:], b[4:20]) {
		return false
	}
	for i := 20; i+2 <= len(b); {
		l := int(b[i+1])
		if l < 2 || i+l > len(b) {
			return false
		}
		if b[i] == 80 {
			if l != 18 {
				return false
			}
			z := append([]byte{}, b...)
			copy(z[4:], reqAuth)
			for j := i + 2; j < i+18; j++ {
				z[j] = 0
			}
			return hmac.Equal(hmacMD5(secret, z), b[i+2:i+18])
		}
		i += l
	}
	return true
}
