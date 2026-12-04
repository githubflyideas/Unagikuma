package notify

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func verifyWith(srvURL string, ch Channel) (bool, error) {
	u, _ := url.Parse(srvURL)
	cl := &http.Client{Transport: toStandIn{u}, CheckRedirect: noRedirect, Timeout: 5 * time.Second}
	return (&Sender{Client: cl}).Verify(context.Background(), ch)
}

// Whatever the kind, asking whether a channel works sends nobody a message.
func TestVerifyNeverSendsAMessage(t *testing.T) {
	asked := 0
	for _, ki := range matrixKinds() {
		ch, _ := matrixChannel(t, ki)
		s := newStandIn(t)
		s.reply = ""
		if name, ok := strings.CutPrefix(ki.Kind, "webhook:"); ok {
			s.reply = presetReply(name)
		}
		checked, _ := verifyWith(s.srv.URL, ch)
		s.mu.Lock()
		n := len(s.reqs)
		for _, r := range s.reqs {
			if all := r.method + r.path + r.query + string(r.body); strings.Contains(all, "支付网关") || strings.Contains(all, "unagikuma test") || r.method == http.MethodPut {
				t.Errorf("%s: Verify sent %s %s", ki.Kind, r.method, r.path)
			}
			if r.method == http.MethodPost && !isMailAPIKind(ki.Kind) {
				t.Errorf("%s: Verify made a POST to %s", ki.Kind, r.path)
			}
		}
		s.mu.Unlock()
		if !checked && n != 0 {
			t.Errorf("%s: not checkable, yet %d requests were made", ki.Kind, n)
		}
		if checked {
			asked++
		}
	}
	if asked < 5 {
		t.Fatalf("only %d kinds can be checked", asked)
	}
}

func TestVerifyMailAPIAsksTheProviderEachTime(t *testing.T) {
	a := newMailAPI(t)
	ch := gmailChannel("verify-gmail")
	for i := 0; i < 2; i++ {
		if ok, err := verifyWith(a.srv.URL, ch); !ok || err != nil {
			t.Fatalf("%v %v", ok, err)
		}
	}
	if a.tokens != 2 || a.sends != 0 {
		t.Fatalf("%d token requests and %d mails, want 2 and 0", a.tokens, a.sends)
	}
	a.tokenStatus, a.tokenReply = 400, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`
	ok, err := verifyWith(a.srv.URL, ch)
	if !ok || err == nil || !strings.Contains(err.Error(), "refresh token was revoked") {
		t.Fatalf("%v %v", ok, err)
	}
	if strings.Contains(err.Error(), "RT-secret") || strings.Contains(err.Error(), "CS-secret") {
		t.Fatalf("a credential shows: %v", err)
	}
	// Microsoft 365 the same.
	g := newMailAPI(t)
	g.tokenStatus, g.tokenReply = 401, `{"error":"invalid_client","error_description":"AADSTS7000215: Invalid client secret provided."}`
	if _, err := verifyWith(g.srv.URL, graphChannel("verify-graph")); err == nil || !strings.Contains(err.Error(), "AADSTS7000215") {
		t.Fatalf("%v", err)
	}
}

func TestVerifyBotsAndWebhooks(t *testing.T) {
	for _, c := range []struct {
		name   string
		ch     Channel
		status int
		reply  string
		ok     bool
		says   string
	}{
		{"telegram ok", Channel{Name: "c", Kind: "telegram", Opts: map[string]string{"token": "1:SECRETTOKEN", "chat": "1"}}, 200, `{"ok":true,"result":{"id":1,"is_bot":true}}`, true, ""},
		{"telegram token revoked", Channel{Name: "c", Kind: "telegram", Opts: map[string]string{"token": "1:SECRETTOKEN", "chat": "1"}}, 401, `{"ok":false,"error_code":401,"description":"Unauthorized"}`, false, "Unauthorized"},
		{"discord ok", Channel{Name: "c", Kind: "discord", Opts: map[string]string{"url": "https://discord.com/api/webhooks/1/SECRETHOOK"}}, 200, `{"id":"1","type":1,"name":"alerts"}`, true, ""},
		{"discord webhook deleted", Channel{Name: "c", Kind: "discord", Opts: map[string]string{"url": "https://discord.com/api/webhooks/1/SECRETHOOK"}}, 404, `{"message":"Unknown Webhook","code":10015}`, false, "Unknown Webhook"},
		{"twilio ok", Channel{Name: "c", Kind: "twilio-sms", Opts: map[string]string{"account-sid": "AC1", "auth-token": "SECRETTW", "from": "+1555", "phones": "+1556"}}, 200, `{"sid":"AC1","status":"active"}`, true, ""},
		{"twilio token changed", Channel{Name: "c", Kind: "twilio-sms", Opts: map[string]string{"account-sid": "AC1", "auth-token": "SECRETTW", "from": "+1555", "phones": "+1556"}}, 401, `{"code":20003,"message":"Authenticate","status":401}`, false, "Authenticate"},
		{"twilio suspended", Channel{Name: "c", Kind: "twilio-sms", Opts: map[string]string{"account-sid": "AC1", "auth-token": "SECRETTW", "from": "+1555", "phones": "+1556"}}, 200, `{"sid":"AC1","status":"suspended"}`, false, "suspended"},
	} {
		s := newStandIn(t)
		s.status, s.reply = c.status, c.reply
		checked, err := verifyWith(s.srv.URL, c.ch)
		if !checked || (err == nil) != c.ok || (err != nil && !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: checked=%v err=%v", c.name, checked, err)
		}
		if err != nil && (strings.Contains(err.Error(), "SECRET")) {
			t.Errorf("%s: a credential shows in %q", c.name, err)
		}
	}
}

func TestVerifyEmailSignsInWithoutSending(t *testing.T) {
	addr, got := fakeSMTP(t)
	host, port, _ := net.SplitHostPort(addr)
	ch := Channel{Name: "m", Kind: "email", Opts: map[string]string{"host": host, "port": port, "tls": "none", "from": "mon@example.com", "to": "ops@example.com"}}
	if ok, err := (&Sender{}).Verify(context.Background(), ch); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	select {
	case m := <-got:
		t.Fatalf("a message was sent:\n%s", m)
	case <-time.After(200 * time.Millisecond):
	}
	// A server that is gone.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := l.Addr().String()
	l.Close()
	h2, p2, _ := net.SplitHostPort(dead)
	ch.Opts["host"], ch.Opts["port"] = h2, p2
	if ok, err := (&Sender{}).Verify(context.Background(), ch); !ok || err == nil {
		t.Fatalf("%v %v", ok, err)
	}
	// sendmail: nothing to ask.
	if ok, err := (&Sender{}).Verify(context.Background(), Channel{Name: "m", Kind: "email", Opts: map[string]string{"via": "sendmail", "to": "ops@example.com"}}); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
}
