package probe

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
)

// ---- Steam / Source engine game servers: A2S_INFO ----
//
// One 25-byte query; a server may answer with a challenge first, which is
// sent back once. The reply is read only up to one datagram, and strings in
// it are length-checked: a server that rambles is down, not a memory problem.
// The query is sent from this machine's own address, so the (larger) reply
// comes back to it and to no one else.

var a2sRequest = append([]byte{0xff, 0xff, 0xff, 0xff, 'T'}, append([]byte("Source Engine Query"), 0)...)

// a2sMaxReply is the biggest datagram taken as an answer.
const a2sMaxReply = MaxDatagram

type a2sInfoReply struct {
	name, mapName, game string
	players, max        int
}

// parseA2SInfo reads a Source ('I') or GoldSrc ('m') info reply.
func parseA2SInfo(b []byte) (a2sInfoReply, error) {
	var in a2sInfoReply
	if len(b) < 6 || !bytes.HasPrefix(b, []byte{0xff, 0xff, 0xff, 0xff}) {
		return in, fmt.Errorf("not an A2S reply")
	}
	kind := b[4]
	p := 5
	str := func() (string, bool) {
		i := bytes.IndexByte(b[p:], 0)
		if i < 0 || i > 255 {
			return "", false
		}
		s := string(b[p : p+i])
		p += i + 1
		return s, true
	}
	switch kind {
	case 'I':
		p++ // protocol version
	case 'm':
		if _, ok := str(); !ok { // the server's address
			return in, fmt.Errorf("a string of the reply is not terminated")
		}
	default:
		return in, fmt.Errorf("not an info reply (type 0x%02x)", kind)
	}
	var ok bool
	if in.name, ok = str(); !ok {
		return in, fmt.Errorf("a string of the reply is not terminated")
	}
	if in.mapName, ok = str(); !ok {
		return in, fmt.Errorf("a string of the reply is not terminated")
	}
	if _, ok = str(); !ok { // folder
		return in, fmt.Errorf("a string of the reply is not terminated")
	}
	if in.game, ok = str(); !ok {
		return in, fmt.Errorf("a string of the reply is not terminated")
	}
	if kind == 'I' {
		p += 2 // app id
	}
	if p+2 > len(b) {
		return in, fmt.Errorf("the reply is cut short")
	}
	in.players, in.max = int(b[p]), int(b[p+1])
	return in, nil
}

func runA2S(ctx context.Context, p udpPlan, o opts) Result {
	retr, _ := o.intOpt("retransmit", 1, 0, 5)
	u, r, good := dialUDP(ctx, p, o)
	if !good {
		return r
	}
	defer u.Close()
	var got a2sInfoReply
	var parseErr error
	var challenge []byte
	accept := func(b []byte) bool {
		if len(b) > a2sMaxReply || len(b) < 5 || !bytes.HasPrefix(b, []byte{0xff, 0xff, 0xff, 0xff}) {
			return false
		}
		if b[4] == 'A' && len(b) == 9 {
			challenge = append(challenge[:0], b[5:9]...)
			return true
		}
		got, parseErr = parseA2SInfo(b)
		return true
	}
	req := a2sRequest
	resp, lat, err := u.exchange(ctx, req, retr, accept)
	if err != nil {
		return udpFail(u, err, req, o, "")
	}
	if challenge != nil { // the answer to the query is a challenge: send it back once
		req = append(append([]byte(nil), a2sRequest...), challenge...)
		challenge = nil
		resp, lat, err = u.exchange(ctx, req, retr, accept)
		if err != nil {
			return udpFail(u, err, req, o, "")
		}
		if challenge != nil {
			return failKeep(Result{Evidence: newEvidence(u.peer, req, resp)}, ReasonProtoError, "the server keeps asking for a challenge")
		}
	}
	res := Result{Latency: lat, Evidence: newEvidence(u.peer, req, resp), Metrics: map[string]float64{"latency_ms": ms(lat)}}
	if parseErr != nil {
		return failKeep(res, ReasonProtoError, "not a game server: %v", parseErr)
	}
	res.Vote, res.Reason = VoteOK, ReasonOK
	res.Metrics["steam.players"] = float64(got.players)
	res.Metrics["steam.max_players"] = float64(got.max)
	res.Detail = oneLine(fmt.Sprintf("%s, map %s, %d/%d players", truncate(got.name, 60), truncate(got.mapName, 40), got.players, got.max))
	res.Evidence.Decoded = []Field{{"server", oneLine(truncate(got.name, 60))}, {"game", oneLine(truncate(got.game, 60))}}
	_ = binary.BigEndian
	_ = net.IPv4len
	return res
}
