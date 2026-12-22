package notify

import (
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"
)

func TestScrubText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"https://admin:S3cr3t@pay.example.com/health", "https://***@pay.example.com/health"},
		{"https://TOKEN123456@api.example.com/v1", "https://***@api.example.com/v1"},
		{"https://h.example.com/p?token=ABC123&x=1", "https://h.example.com/p?token=***&x=1"},
		{"https://h.example.com/p?a=1&api_key=K9&b=2", "https://h.example.com/p?a=1&api_key=***&b=2"},
		{"https://h.example.com/cb#access_token=ZZZ&state=s", "https://h.example.com/cb#access_token=***&state=s"},
		{"postgres://app:pw@db.internal:5432/main?sslmode=require", "postgres://***@db.internal:5432/main?sslmode=require"},
		{"redis://:pw@cache:6379/0", "redis://***@cache:6379/0"},
		{"GET https://u:p@h.example.com/x failed: refused.", "GET https://***@h.example.com/x failed: refused."},
		{"(https://h.example.com/?secret=abc)", "(https://h.example.com/?secret=***)"},
		{"host=db user=app password=hunter2 dbname=x", "host=db user=app password=*** dbname=x"},
		{`Authorization: Bearer abcdefghijkl12345`, `Authorization: Bearer ***`},
		{"/bot123456:ABCdef_ghi-JKL/sendMessage", "/bot***/sendMessage"},
		// nothing to hide: unchanged
		{"https://pay.example.com/health?page=2&keyword=cat", "https://pay.example.com/health?page=2&keyword=cat"},
		{"db.example.com:5432", "db.example.com:5432"},
		{"ssl: handshake failed, token expired", "ssl: handshake failed, token expired"},
		{"", ""},
	} {
		if got := ScrubText(c.in); got != c.want {
			t.Errorf("ScrubText(%q)\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

// The message the caller holds keeps what it had.
func TestScrubMessageLeavesTheOriginal(t *testing.T) {
	m := aProblem("en")
	m.Target = "https://u:pw@h.example.com/"
	if c := scrubMessage(m); strings.Contains(c.Target, "pw") || m.Target != "https://u:pw@h.example.com/" {
		t.Fatalf("copy %q original %q", c.Target, m.Target)
	}
}

const (
	leakPassword = "S3cr3tPw-9f3a"
	leakToken    = "TOKEN-ABC123-zz"
	leakBearer   = "BearerSecret0123456789"
)

func leakyMessage(lang string) *Message {
	m := aProblem(lang)
	m.Target = "https://admin:" + leakPassword + "@pay.example.com/health?token=" + leakToken + "&x=1"
	m.Detail = "GET https://admin:" + leakPassword + "@pay.example.com/health?token=" + leakToken + " failed; Authorization: Bearer " + leakBearer + "; password=" + leakPassword
	m.Body = "pay: " + m.Target
	return m
}

func leaked(s string) []string {
	var out []string
	for _, w := range []string{leakPassword, leakToken, leakBearer} {
		if strings.Contains(s, w) {
			out = append(out, w)
		}
	}
	return out
}

// Whatever a monitor's address or a failed check holds, no channel puts a
// password or token of it into the request it sends.
func TestNoKindSendsACredentialOfTheMonitor(t *testing.T) {
	for _, ki := range matrixKinds() {
		ch, _ := matrixChannel(t, ki)
		for _, lang := range []string{"zh", "en"} {
			s := newStandIn(t)
			s.reply = ""
			if name, ok := strings.CutPrefix(ki.Kind, "webhook:"); ok {
				s.reply = presetReply(name)
			}
			s.sender().Send(context.Background(), ch, leakyMessage(lang))
			s.mu.Lock()
			for _, r := range s.reqs {
				all := r.path + "?" + r.query + "\n" + string(r.body)
				if got := leaked(all); len(got) > 0 {
					t.Errorf("%s %s: %v in the request: %.300s", ki.Kind, lang, got, all)
				}
			}
			s.mu.Unlock()
		}
	}
}

func TestEmailAndLogCarryNoCredentialOfTheMonitor(t *testing.T) {
	addr, got := fakeSMTP(t)
	host, port, _ := net.SplitHostPort(addr)
	opts := map[string]string{"host": host, "port": port, "tls": "none", "from": "mon@example.com", "to": "ops@example.com"}
	if a := send(t, "email", opts, leakyMessage("en")); !a.OK {
		t.Fatalf("%+v", a)
	}
	msg := <-got
	_, bodyPart, _ := strings.Cut(msg, "\r\n\r\n")
	dec, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.ReplaceAll(bodyPart, "\r\n", ""), "\n", ""))
	if g := leaked(msg + string(dec)); len(g) > 0 {
		t.Fatalf("%v in the mail:\n%s\n%s", g, msg, dec)
	}
	if !strings.Contains(string(dec), "pay.example.com/health") {
		t.Fatalf("the address is gone too:\n%s", dec)
	}
}
