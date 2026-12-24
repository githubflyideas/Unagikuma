package probe

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type sftpFake struct {
	addr        string
	fingerprint string
	// behaviour
	password   string
	refuseSub  bool
	version    func(ch ssh.Channel)
	hostKeySig ssh.Signer
}

// startSFTP runs an SSH server whose "sftp" subsystem answers per f.version.
func startSFTP(t *testing.T, f *sftpFake) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(priv)
	f.hostKeySig = signer
	f.fingerprint = ssh.FingerprintSHA256(signer.PublicKey())
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if string(pw) == f.password {
			return nil, nil
		}
		return nil, errAuth
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { ln.Close() })
	f.addr = ln.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, err := nc.Accept()
					if err != nil {
						return
					}
					go func() {
						for rq := range creqs {
							if rq.Type == "subsystem" && len(rq.Payload) > 4 && string(rq.Payload[4:]) == "sftp" && !f.refuseSub {
								rq.Reply(true, nil)
								f.version(ch)
								ch.Close()
								return
							}
							rq.Reply(false, nil)
						}
					}()
				}
			}()
		}
	}()
}

var errAuth = &net.AddrError{Err: "denied"}

func sftpVersionOK(ch ssh.Channel) {
	buf := make([]byte, 9)
	_, _ = ch.Read(buf) // SSH_FXP_INIT
	ch.Write([]byte{0, 0, 0, 5, 2, 0, 0, 0, 3})
}

func sftpRun(f *sftpFake, o map[string]string) Result {
	opts := map[string]string{"proto": "sftp", "user": "mon", "password": f.password}
	for k, v := range o {
		opts[k] = v
	}
	return Run(context.Background(), Spec{Type: "TCP", Target: f.addr, Timeout: 4 * time.Second, Opts: opts})
}

func TestSFTPCheck(t *testing.T) {
	f := &sftpFake{password: "s3cret", version: sftpVersionOK}
	startSFTP(t, f)
	r := sftpRun(f, nil)
	want(t, r, VoteOK, ReasonOK)
	if !strings.Contains(r.Detail, "not pinned") {
		t.Errorf("no warning that the host key was not checked: %q", r.Detail)
	}
	// Pinned: the right fingerprint passes, a wrong one fails before any password is sent.
	want(t, sftpRun(f, map[string]string{"fingerprint": f.fingerprint}), VoteOK, ReasonOK)
	bad := sftpRun(f, map[string]string{"fingerprint": "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
	want(t, bad, VoteFail, ReasonTLS)
	// Wrong password.
	g := *f
	g.password = "other"
	startSFTP(t, &g)
	h := sftpRun(&g, map[string]string{"password": "wrong"})
	want(t, h, VoteFail, ReasonAuthError)
}

func TestSFTPMisbehaving(t *testing.T) {
	cases := map[string]func(ch ssh.Channel){
		"wrong type": func(ch ssh.Channel) {
			ch.Read(make([]byte, 9))
			ch.Write([]byte{0, 0, 0, 5, 101, 0, 0, 0, 3})
		},
		"huge length": func(ch ssh.Channel) {
			ch.Read(make([]byte, 9))
			b := binary.BigEndian.AppendUint32(nil, 1<<30)
			ch.Write(append(b, 2, 0, 0, 0, 3))
		},
		"closes": func(ch ssh.Channel) {},
		"too short": func(ch ssh.Channel) {
			ch.Read(make([]byte, 9))
			ch.Write([]byte{0, 0, 0, 1, 2})
		},
	}
	for name, v := range cases {
		f := &sftpFake{password: "pw", version: v}
		startSFTP(t, f)
		r := sftpRun(f, nil)
		if r.Vote != VoteFail {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// A server without the sftp subsystem.
	f := &sftpFake{password: "pw", version: sftpVersionOK, refuseSub: true}
	startSFTP(t, f)
	want(t, sftpRun(f, nil), VoteFail, ReasonProtoError)
}

func TestSFTPOptions(t *testing.T) {
	for _, o := range []map[string]string{
		{"proto": "sftp"},              // no user
		{"proto": "sftp", "user": "u"}, // no password or key
		{"proto": "sftp", "user": "u", "password": "p", "key": "k"}, // both
		{"proto": "sftp", "user": "u", "password": "p", "fingerprint": "MD5:aa"},
		{"proto": "redis", "fingerprint": "SHA256:x"},
	} {
		if err := Validate(Spec{Type: "TCP", Target: "h:22", Opts: o}); err == nil {
			t.Errorf("accepted %v", o)
		}
	}
	if err := Validate(Spec{Type: "TCP", Target: "h:22", Opts: map[string]string{"proto": "sftp", "user": "u", "password": "p", "fingerprint": "SHA256:" + strings.Repeat("A", 43)}}); err != nil {
		t.Errorf("a good setting: %v", err)
	}
}

func TestSFTPNoTLS(t *testing.T) {
	err := Validate(Spec{Type: "TCP", Target: "h:22", Opts: map[string]string{"proto": "sftp", "user": "u", "password": "p", "tls": "yes"}})
	if err == nil {
		t.Error("tls=yes accepted for sftp")
	}
}
