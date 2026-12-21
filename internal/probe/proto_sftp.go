package probe

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

// sftpMaxReply caps the SFTP VERSION reply: type, version and a few extensions.
const sftpMaxReply = 64 << 10

var sftpFingerprint = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)

// errSFTPHostKey marks a host key that is not the pinned one.
var errSFTPHostKey = errors.New("host key does not match fingerprint=")

// sftpCheck logs in over SSH, opens the sftp subsystem and reads the
// server's VERSION reply. A pinned host key is checked before any password
// or signature is sent.
func sftpCheck(conn net.Conn, host string, o opts, r Result) Result {
	pin := o.str("fingerprint", "")
	cfg := &ssh.ClientConfig{User: o.str("user", ""), ClientVersion: "SSH-2.0-unagikuma"}
	var seen string
	cfg.HostKeyCallback = func(_ string, _ net.Addr, k ssh.PublicKey) error {
		seen = ssh.FingerprintSHA256(k)
		if pin != "" && subtle.ConstantTimeCompare([]byte(seen), []byte(pin)) != 1 {
			return errSFTPHostKey
		}
		return nil
	}
	if o.has("key") {
		pem := strings.ReplaceAll(o.str("key", ""), `\n`, "\n")
		s, err := ssh.ParsePrivateKey([]byte(pem))
		if err != nil {
			return failKeep(r, ReasonConfig, "key is not a usable private key (unencrypted PEM or OpenSSH)")
		}
		cfg.Auth = []ssh.AuthMethod{ssh.PublicKeys(s)}
	} else {
		cfg.Auth = []ssh.AuthMethod{ssh.Password(o.str("password", ""))}
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, net.JoinHostPort(host, "22"), cfg)
	if err != nil {
		switch {
		case errors.Is(err, errSFTPHostKey) || strings.Contains(err.Error(), errSFTPHostKey.Error()):
			return failKeep(r, ReasonTLS, "SSH host key %s is not the pinned one", oneLine(seen))
		case strings.Contains(err.Error(), "unable to authenticate"):
			return failKeep(r, ReasonAuthError, "SSH login refused for this user")
		}
		return protoFail(r, "SSH login", err)
	}
	defer c.Close()
	client := ssh.NewClient(c, chans, reqs)
	sess, err := client.NewSession()
	if err != nil {
		return protoFail(r, "SSH session", err)
	}
	defer sess.Close()
	if err := sess.RequestSubsystem("sftp"); err != nil {
		return failKeep(r, ReasonProtoError, "the server has no sftp subsystem")
	}
	in, err := sess.StdinPipe()
	if err != nil {
		return protoFail(r, "SFTP", err)
	}
	out, err := sess.StdoutPipe()
	if err != nil {
		return protoFail(r, "SFTP", err)
	}
	// SSH_FXP_INIT, version 3.
	if _, err := in.Write([]byte{0, 0, 0, 5, 1, 0, 0, 0, 3}); err != nil {
		return protoFail(r, "SFTP init", err)
	}
	var hdr [5]byte
	if _, err := io.ReadFull(out, hdr[:]); err != nil {
		return protoFail(r, "SFTP version", err)
	}
	n := binary.BigEndian.Uint32(hdr[:4])
	if n < 5 || n > sftpMaxReply {
		return failKeep(r, ReasonProtoError, "SFTP reply has an impossible length (%d)", n)
	}
	if hdr[4] != 2 {
		return failKeep(r, ReasonProtoError, "SFTP answered type %d, not VERSION", hdr[4])
	}
	var ver [4]byte
	if _, err := io.ReadFull(out, ver[:]); err != nil {
		return protoFail(r, "SFTP version", err)
	}
	r.Detail = "SFTP version " + strconv.FormatUint(uint64(binary.BigEndian.Uint32(ver[:])), 10)
	if pin == "" {
		r.Detail += "; host key not pinned (" + seen + ")"
	}
	return r
}
