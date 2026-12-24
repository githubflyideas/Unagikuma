package probe

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
)

// Game servers: Minecraft's Server List Ping over TCP, and (udp_steam.go)
// the Source engine's A2S_INFO over UDP.

// mcMaxFrame bounds the status reply: a real one is a few hundred bytes of
// JSON, up to some tens of KiB with a server icon.
const mcMaxFrame = 128 << 10

// mcReadVarint reads a Minecraft VarInt (at most 5 bytes).
func mcReadVarint(r io.Reader) (int, error) {
	var v uint32
	var b [1]byte
	for i := 0; i < 5; i++ {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, err
		}
		v |= uint32(b[0]&0x7f) << (7 * i)
		if b[0]&0x80 == 0 {
			return int(int32(v)), nil
		}
	}
	return 0, errors.New("a VarInt longer than 5 bytes")
}

func mcAppendVarint(b []byte, n int) []byte {
	u := uint32(int32(n))
	for {
		if u&^0x7f == 0 {
			return append(b, byte(u))
		}
		b = append(b, byte(u&0x7f|0x80))
		u >>= 7
	}
}

func minecraftCheck(conn net.Conn, host, port string, o opts, r Result) Result {
	p, _ := strconv.Atoi(port)
	// Handshake: protocol -1 asks for the status without joining; the next
	// state 1 is "status". Then the empty status request.
	hs := []byte{0x00}
	hs = mcAppendVarint(hs, -1)
	hs = mcAppendVarint(hs, len(host))
	hs = append(hs, host...)
	hs = binary.BigEndian.AppendUint16(hs, uint16(p))
	hs = mcAppendVarint(hs, 1)
	req := mcAppendVarint(nil, len(hs))
	req = append(req, hs...)
	req = append(req, 0x01, 0x00)
	if _, err := conn.Write(req); err != nil {
		return protoFail(r, "Minecraft handshake", err)
	}
	n, err := mcReadVarint(conn)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return failKeep(r, ReasonProtoError, "not a Minecraft server: it closed the connection")
		}
		var ne net.Error
		if errors.As(err, &ne) {
			return protoFail(r, "Minecraft status", err)
		}
		return failKeep(r, ReasonProtoError, "not a Minecraft server: %v", err)
	}
	if n < 3 || n > mcMaxFrame {
		return failKeep(r, ReasonProtoError, "not a Minecraft server: the reply announces %d bytes", n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(conn, body); err != nil {
		return protoFail(r, "Minecraft status", err)
	}
	rd := &sliceReader{b: body}
	id, err := mcReadVarint(rd)
	if err != nil || id != 0 {
		return failKeep(r, ReasonProtoError, "not a Minecraft server: the reply is not a status packet")
	}
	jl, err := mcReadVarint(rd)
	if err != nil || jl <= 0 || jl > len(rd.b)-rd.i {
		return failKeep(r, ReasonProtoError, "Minecraft status: the JSON length does not fit the packet")
	}
	var st struct {
		Version *struct {
			Name string `json:"name"`
		} `json:"version"`
		Players *struct {
			Online *int `json:"online"`
			Max    *int `json:"max"`
		} `json:"players"`
	}
	if err := json.Unmarshal(rd.b[rd.i:rd.i+jl], &st); err != nil || (st.Version == nil && st.Players == nil) {
		return failKeep(r, ReasonProtoError, "Minecraft status: the reply is not a server status")
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	detail := "Minecraft"
	if st.Version != nil && st.Version.Name != "" {
		detail += " " + oneLine(truncate(st.Version.Name, 40))
	}
	if st.Players != nil && st.Players.Online != nil {
		r.Metrics["minecraft.players"] = float64(*st.Players.Online)
		detail += fmt.Sprintf(", %d", *st.Players.Online)
		if st.Players.Max != nil {
			r.Metrics["minecraft.max_players"] = float64(*st.Players.Max)
			detail += fmt.Sprintf("/%d", *st.Players.Max)
		}
		detail += " players"
	}
	r.Detail = detail
	return r
}

// sliceReader reads a byte slice (io.Reader with the position visible).
type sliceReader struct {
	b []byte
	i int
}

func (s *sliceReader) Read(p []byte) (int, error) {
	if s.i >= len(s.b) {
		return 0, io.EOF
	}
	n := copy(p, s.b[s.i:])
	s.i += n
	return n, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
