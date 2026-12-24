package probe

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Text protocols: SMTP, SSH and WebSocket.

// ---- SMTP (RFC 5321) ----

// smtpReply reads one (possibly multi-line) reply: its code and lines.
func smtpReply(br *bufio.Reader) (int, []string, error) {
	var lines []string
	for n := 0; n < 100; n++ {
		l, err := readLine(br, lineCap)
		if err != nil {
			return 0, lines, err
		}
		l = strings.TrimRight(l, "\r\n")
		if len(l) < 3 {
			return 0, lines, fmt.Errorf("not an SMTP reply: %q", l)
		}
		code, err := strconv.Atoi(l[:3])
		if err != nil {
			return 0, lines, fmt.Errorf("not an SMTP reply: %q", oneLine(l))
		}
		lines = append(lines, l)
		if len(l) == 3 || l[3] == ' ' {
			return code, lines, nil
		}
		if l[3] != '-' {
			return 0, lines, fmt.Errorf("not an SMTP reply: %q", oneLine(l))
		}
	}
	return 0, lines, fmt.Errorf("SMTP reply is too long")
}

func smtpCheck(conn net.Conn, o opts, r Result) Result {
	br := bufio.NewReader(conn)
	code, lines, err := smtpReply(br)
	if err != nil {
		return protoFail(r, "greeting", err)
	}
	if code != 220 {
		return failKeep(r, ReasonProtoError, "SMTP greeting is %s, expected 220", oneLine(lines[len(lines)-1]))
	}
	greeting := strings.TrimSpace(strings.TrimPrefix(lines[0], "220"))
	greeting = strings.TrimLeft(greeting, "- ")
	if _, err := conn.Write([]byte("EHLO unagikuma.invalid\r\n")); err != nil {
		return protoFail(r, "EHLO", err)
	}
	code, lines, err = smtpReply(br)
	if err != nil {
		return protoFail(r, "EHLO", err)
	}
	if code != 250 {
		return failKeep(r, ReasonProtoError, "SMTP EHLO answered %s", oneLine(lines[len(lines)-1]))
	}
	r.Detail = "SMTP " + oneLine(greeting)
	if o.has("user") || o.has("password") {
		cred := base64.StdEncoding.EncodeToString([]byte("\x00" + o.str("user", "") + "\x00" + o.str("password", "")))
		if _, err := conn.Write([]byte("AUTH PLAIN " + cred + "\r\n")); err != nil {
			return protoFail(r, "AUTH", err)
		}
		code, lines, err = smtpReply(br)
		if err != nil {
			return protoFail(r, "AUTH", err)
		}
		if code != 235 {
			return failKeep(r, ReasonAuthError, "SMTP refused the login: %s", oneLine(lines[len(lines)-1]))
		}
		r.Detail += ", login accepted"
	}
	_, _ = conn.Write([]byte("QUIT\r\n"))
	return r
}

// ---- SSH (RFC 4253 §4.2) ----

func sshCheck(conn net.Conn, r Result) Result {
	br := bufio.NewReaderSize(conn, 512)
	// The server may send text lines before its identification string.
	for n := 0; n < 20; n++ {
		l, err := readLine(br, lineCap)
		if err != nil {
			return protoFail(r, "SSH banner", err)
		}
		if len(l) > 255 {
			return failKeep(r, ReasonProtoError, "not an SSH server: banner line is too long")
		}
		l = strings.TrimRight(l, "\r\n")
		if !strings.HasPrefix(l, "SSH-") {
			if n == 0 && strings.HasPrefix(l, "HTTP/") {
				return failKeep(r, ReasonProtoError, "not an SSH server: it answers HTTP")
			}
			continue
		}
		ver, _, _ := strings.Cut(strings.TrimPrefix(l, "SSH-"), "-")
		if ver != "2.0" && ver != "1.99" {
			return failKeep(r, ReasonProtoError, "SSH protocol version %q is not supported (need 2.0)", oneLine(ver))
		}
		r.Detail = "SSH " + oneLine(strings.TrimPrefix(l, "SSH-"))
		// Answer with our own identification and leave politely.
		_, _ = conn.Write([]byte("SSH-2.0-unagikuma\r\n"))
		return r
	}
	return failKeep(r, ReasonProtoError, "not an SSH server: no identification line")
}

// ---- WebSocket (RFC 6455) ----

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// wsAccept is the Sec-WebSocket-Accept value for a key (RFC 6455 §4.2.2).
func wsAccept(key string) string {
	sum := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func websocketCheck(conn net.Conn, host string, o opts, r Result) Result {
	path := o.str("path", "/")
	hostHdr := host
	if a, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		hostHdr = net.JoinHostPort(host, strconv.Itoa(a.Port))
	}
	key := base64.StdEncoding.EncodeToString(randBytes(16))
	req := "GET " + path + " HTTP/1.1\r\nHost: " + hostHdr + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\nSec-WebSocket-Version: 13\r\nUser-Agent: unagikuma\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		return protoFail(r, "upgrade request", err)
	}
	br := bufio.NewReader(conn)
	status, err := readLine(br, lineCap)
	if err != nil {
		return protoFail(r, "upgrade request", err)
	}
	status = strings.TrimRight(status, "\r\n")
	f := strings.Fields(status)
	if len(f) < 2 || !strings.HasPrefix(f[0], "HTTP/1.") {
		return failKeep(r, ReasonProtoError, "not a WebSocket server: %q", oneLine(status))
	}
	hdr := map[string]string{}
	for n := 0; n < 100; n++ {
		l, err := readLine(br, lineCap)
		if err != nil {
			return protoFail(r, "upgrade reply", err)
		}
		l = strings.TrimRight(l, "\r\n")
		if l == "" {
			break
		}
		if k, v, ok := strings.Cut(l, ":"); ok {
			hdr[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	if f[1] != "101" {
		return failKeep(r, ReasonProtoError, "WebSocket upgrade refused: %s", oneLine(status))
	}
	if hdr["sec-websocket-accept"] != wsAccept(key) || !strings.EqualFold(hdr["upgrade"], "websocket") {
		return failKeep(r, ReasonProtoError, "WebSocket upgrade reply has a wrong Sec-WebSocket-Accept")
	}
	// A masked close frame (code 1000): clients must mask.
	mask := randBytes(4)
	fr := []byte{0x88, 0x82, mask[0], mask[1], mask[2], mask[3], 0x03 ^ mask[0], 0xe8 ^ mask[1]}
	_, _ = conn.Write(fr)
	r.Detail = "WebSocket upgrade accepted on " + oneLine(path)
	return r
}

// lineCap is the longest line any protocol check reads from a peer. Every
// protocol it speaks answers in short lines; a peer sending more is not
// speaking it, and reading on would let it fill the monitor's memory.
const lineCap = 8 << 10

var errLineTooLong = errors.New("line too long: not this protocol")

// readLine is br.ReadString('\n') that gives up once a line passes max bytes.
func readLine(br *bufio.Reader, max int) (string, error) {
	var buf []byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(buf)+len(frag) > max {
			return "", errLineTooLong
		}
		buf = append(buf, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return string(buf), err
	}
}
