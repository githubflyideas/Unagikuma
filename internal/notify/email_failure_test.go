package notify

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// scriptSMTP is an SMTP server that answers as told: replies maps a command
// (EHLO, MAIL, RCPT, DATA, END for the end of the message) to its answer.
// "hang" stays silent; "drop" closes the connection.
func scriptSMTP(t *testing.T, replies map[string]string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				say := func(key, def string) bool {
					a, ok := replies[key]
					if !ok {
						a = def
					}
					switch a {
					case "drop":
						return false
					case "hang":
						_, _ = io.Copy(io.Discard, r) // until the client gives up
						return false
					}
					io.WriteString(c, a+"\r\n")
					return true
				}
				if !say("GREET", "220 script ESMTP") {
					return
				}
				inData := false
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if inData {
						if line == ".\r\n" {
							inData = false
							if !say("END", "250 queued") {
								return
							}
						}
						continue
					}
					cmd := strings.ToUpper(strings.TrimSpace(line))
					ok := true
					switch {
					case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
						ok = say("EHLO", "250 script")
					case strings.HasPrefix(cmd, "MAIL"):
						ok = say("MAIL", "250 ok")
					case strings.HasPrefix(cmd, "RCPT"):
						ok = say("RCPT", "250 ok")
					case strings.HasPrefix(cmd, "DATA"):
						inData = true
						ok = say("DATA", "354 go ahead")
					case strings.HasPrefix(cmd, "QUIT"):
						say("QUIT", "221 bye")
						return
					default:
						ok = say("OTHER", "250 ok")
					}
					if !ok {
						return
					}
				}
			}()
		}
	}()
	return l.Addr().String()
}

func sendMail(t *testing.T, addr string, timeout time.Duration) Attempt {
	t.Helper()
	host, port, _ := net.SplitHostPort(addr)
	ch := Channel{Name: "mail", Kind: "email", Opts: map[string]string{"host": host, "port": port, "tls": "none", "from": "mon@example.com", "to": "ops@example.com"}}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return (&Sender{}).Send(ctx, ch, aProblem("en"))
}

// What a mail server says at each step, and what it means for the next one:
// a busy or unreachable server is tried again; a refusal that will repeat
// (relay denied, the message refused) is not.
func TestEmailFailuresAreUnderstood(t *testing.T) {
	for _, c := range []struct {
		name    string
		replies map[string]string
		ok      bool
		perm    bool
	}{
		{"delivered", nil, true, false},
		{"busy at the greeting", map[string]string{"GREET": "421 4.3.2 service shutting down"}, false, false},
		{"silent after the greeting", map[string]string{"EHLO": "hang"}, false, false},
		{"drops after the greeting", map[string]string{"EHLO": "drop"}, false, false},
		{"sender temporarily refused", map[string]string{"MAIL": "451 4.3.0 try later"}, false, false},
		{"relay denied", map[string]string{"RCPT": "554 5.7.1 Relay access denied"}, false, true},
		{"mailbox full", map[string]string{"RCPT": "452 4.2.2 mailbox full"}, false, false},
		{"DATA refused for now", map[string]string{"DATA": "451 4.3.0 try later"}, false, false},
		{"message refused", map[string]string{"END": "554 5.7.1 rejected as spam"}, false, true},
		{"message deferred at the end", map[string]string{"END": "451 4.7.1 greylisted"}, false, false},
		{"drops at the end", map[string]string{"END": "drop"}, false, false},
		{"silent at the end", map[string]string{"END": "hang"}, false, false},
	} {
		start := time.Now()
		a := sendMail(t, scriptSMTP(t, c.replies), 800*time.Millisecond)
		if time.Since(start) > 3*time.Second {
			t.Errorf("%s: took %s, the deadline is 800ms", c.name, time.Since(start))
		}
		if a.OK != c.ok || (!c.ok && (a.Permanent != c.perm || a.Error == "")) {
			t.Errorf("%s: ok=%v permanent=%v error=%q; want ok=%v permanent=%v", c.name, a.OK, a.Permanent, a.Error, c.ok, c.perm)
		}
	}
}

// A server that is not there is not the channel's fault.
func TestEmailServerDown(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	a := sendMail(t, addr, time.Second)
	if a.OK || a.Permanent || a.Error == "" {
		t.Fatalf("%+v", a)
	}
}

// The password never shows, whatever the server says.
func TestEmailPasswordStaysOutOfErrors(t *testing.T) {
	addr := scriptSMTP(t, nil)
	host, port, _ := net.SplitHostPort(addr)
	ch := Channel{Name: "mail", Kind: "email", Opts: map[string]string{"host": host, "port": port, "tls": "none", "from": "mon@example.com", "to": "ops@example.com",
		"username": "u", "password": "SECRET-pw-9f3a"}}
	a := (&Sender{}).Send(context.Background(), ch, aProblem("en"))
	if a.OK || strings.Contains(a.Error, "SECRET-pw-9f3a") || strings.Contains(a.Response, "SECRET-pw-9f3a") {
		t.Fatalf("%+v", a)
	}
}
