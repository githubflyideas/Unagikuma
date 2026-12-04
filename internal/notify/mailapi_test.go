package notify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// mailAPI stands in for a provider's token address and mail address.
type mailAPI struct {
	mu       sync.Mutex
	tokens   int // token requests
	sends    int // mail requests
	tokenReq url.Values
	sendReq  []byte
	sendAuth string
	sendPath string

	tokenStatus int
	tokenReply  string
	sendStatus  func(n int) int // by the number of the mail request, from 1
	sendReply   string
	sendHeader  map[string]string
	srv         *httptest.Server
}

func newMailAPI(t *testing.T) *mailAPI {
	a := &mailAPI{tokenStatus: 200, tokenReply: `{"access_token":"AT-1","expires_in":3600,"token_type":"Bearer"}`, sendStatus: func(int) int { return 200 }}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		defer a.mu.Unlock()
		if strings.Contains(r.URL.Path, "token") {
			a.tokens++
			a.tokenReq, _ = url.ParseQuery(string(b))
			w.WriteHeader(a.tokenStatus)
			io.WriteString(w, a.tokenReply)
			return
		}
		a.sends++
		a.sendReq, a.sendAuth, a.sendPath = b, r.Header.Get("Authorization"), r.URL.EscapedPath()
		for k, v := range a.sendHeader {
			w.Header().Set(k, v)
		}
		w.WriteHeader(a.sendStatus(a.sends))
		io.WriteString(w, a.sendReply)
	}))
	t.Cleanup(a.srv.Close)
	return a
}

func (a *mailAPI) send(ch Channel) Attempt {
	u, _ := url.Parse(a.srv.URL)
	cl := &http.Client{Transport: toStandIn{u}, CheckRedirect: noRedirect, Timeout: 5 * time.Second}
	return (&Sender{Client: cl}).Send(context.Background(), ch, aProblem("en"))
}

func gmailChannel(id string) Channel {
	return Channel{Name: "g", Kind: "gmail-api", Opts: map[string]string{"client-id": id, "client-secret": "CS-secret", "refresh-token": "RT-secret",
		"from": "alerts@gmail.example.com", "to": "ops@example.com, oncall@example.com", "token-url": "https://oauth2.googleapis.com/token"}}
}

func graphChannel(id string) Channel {
	return Channel{Name: "m", Kind: "msgraph-mail", Opts: map[string]string{"tenant": "contoso.onmicrosoft.com", "client-id": id, "client-secret": "CS-secret",
		"from": "alerts@contoso.example.com", "to": "ops@example.com"}}
}

func TestGmailAPIRequest(t *testing.T) {
	a := newMailAPI(t)
	if r := a.send(gmailChannel("gmail-request")); !r.OK {
		t.Fatalf("%+v", r)
	}
	if a.tokenReq.Get("grant_type") != "refresh_token" || a.tokenReq.Get("refresh_token") != "RT-secret" || a.tokenReq.Get("client_id") != "gmail-request" || a.tokenReq.Get("client_secret") != "CS-secret" {
		t.Fatalf("token request %v", a.tokenReq)
	}
	if a.sendAuth != "Bearer AT-1" || a.sendPath != "/gmail/v1/users/me/messages/send" {
		t.Fatalf("mail request %s %s", a.sendAuth, a.sendPath)
	}
	var body struct{ Raw string }
	if err := json.Unmarshal(a.sendReq, &body); err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(body.Raw)
	if err != nil {
		t.Fatalf("raw is not base64url: %v", err)
	}
	for _, want := range []string{"From: <alerts@gmail.example.com>", "To: <ops@example.com>, <oncall@example.com>", "Subject: =?utf-8?q?", "X-Unagikuma-Delivery-Id: 0123456789abcdef0123456789abcdef"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("message lacks %q:\n%s", want, raw)
		}
	}
}

func TestGraphMailRequest(t *testing.T) {
	a := newMailAPI(t)
	a.sendStatus = func(int) int { return 202 }
	if r := a.send(graphChannel("graph-request")); !r.OK {
		t.Fatalf("%+v", r)
	}
	if a.tokenReq.Get("grant_type") != "client_credentials" || a.tokenReq.Get("scope") != "https://graph.microsoft.com/.default" || a.tokenReq.Get("client_secret") != "CS-secret" {
		t.Fatalf("token request %v", a.tokenReq)
	}
	if a.sendAuth != "Bearer AT-1" || a.sendPath != "/v1.0/users/alerts@contoso.example.com/sendMail" && a.sendPath != "/v1.0/users/alerts%40contoso.example.com/sendMail" {
		t.Fatalf("mail request %s %s", a.sendAuth, a.sendPath)
	}
	var body struct {
		Message struct {
			Subject      string
			Body         struct{ ContentType, Content string }
			ToRecipients []struct{ EmailAddress struct{ Address string } }
		}
		SaveToSentItems bool
	}
	if err := json.Unmarshal(a.sendReq, &body); err != nil {
		t.Fatalf("%v: %s", err, a.sendReq)
	}
	if body.Message.Subject == "" || body.Message.Body.ContentType != "Text" || !strings.Contains(body.Message.Body.Content, "pay") ||
		len(body.Message.ToRecipients) != 1 || body.Message.ToRecipients[0].EmailAddress.Address != "ops@example.com" || body.SaveToSentItems {
		t.Fatalf("%s", a.sendReq)
	}
}

// The access token is asked for once and kept, not once per alert.
func TestMailAPIKeepsTheAccessToken(t *testing.T) {
	a := newMailAPI(t)
	ch := gmailChannel("gmail-cache")
	for i := 0; i < 3; i++ {
		if r := a.send(ch); !r.OK {
			t.Fatalf("%+v", r)
		}
	}
	if a.tokens != 1 || a.sends != 3 {
		t.Fatalf("%d token requests and %d mails, want 1 and 3", a.tokens, a.sends)
	}
	// Other credentials do not share it.
	if r := a.send(gmailChannel("gmail-cache-2")); !r.OK || a.tokens != 2 {
		t.Fatalf("tokens=%d %+v", a.tokens, r)
	}
}

// A token the service refuses (ended early, revoked) is replaced once; a
// second refusal is the account's.
func TestMailAPIReplacesARefusedToken(t *testing.T) {
	a := newMailAPI(t)
	a.sendStatus = func(n int) int {
		if n == 1 {
			return 401
		}
		return 200
	}
	if r := a.send(gmailChannel("gmail-401")); !r.OK || a.tokens != 2 || a.sends != 2 {
		t.Fatalf("tokens=%d sends=%d %+v", a.tokens, a.sends, r)
	}
	b := newMailAPI(t)
	b.sendStatus = func(int) int { return 401 }
	r := b.send(gmailChannel("gmail-401-always"))
	if r.OK || !r.Permanent || b.tokens != 2 || b.sends != 2 {
		t.Fatalf("tokens=%d sends=%d %+v", b.tokens, b.sends, r)
	}
}

func TestMailAPIFailuresAreUnderstood(t *testing.T) {
	for _, c := range []struct {
		name        string
		ch          Channel
		tokenStatus int
		tokenReply  string
		sendStatus  int
		sendReply   string
		header      map[string]string
		perm        bool
		wait        time.Duration
		says        string
	}{
		{"gmail refresh token revoked", gmailChannel("f1"), 400, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`, 0, "", nil, true, 0, "refresh token was revoked or has expired"},
		{"gmail wrong client", gmailChannel("f2"), 401, `{"error":"invalid_client","error_description":"The OAuth client was not found."}`, 0, "", nil, true, 0, "invalid_client"},
		{"gmail token service down", gmailChannel("f3"), 503, `<html>`, 0, "", nil, false, 0, "HTTP 503"},
		{"gmail not allowed", gmailChannel("f4"), 200, "", 403, `{"error":{"code":403,"message":"Insufficient Permission","errors":[{"reason":"insufficientPermissions"}]}}`, nil, true, 0, "Insufficient Permission"},
		{"gmail sending limit", gmailChannel("f5"), 200, "", 403, `{"error":{"code":403,"message":"User-rate limit exceeded","errors":[{"reason":"userRateLimitExceeded"}]}}`, nil, false, 0, "HTTP 403"},
		{"gmail rate limited", gmailChannel("f6"), 200, "", 429, `{"error":{"code":429,"message":"Too many requests"}}`, map[string]string{"Retry-After": "9"}, false, 9 * time.Second, "HTTP 429"},
		{"gmail busy", gmailChannel("f7"), 200, "", 500, `{"error":{"code":500}}`, nil, false, 0, "HTTP 500"},
		{"graph wrong secret", graphChannel("f8"), 401, `{"error":"invalid_client","error_description":"AADSTS7000215: Invalid client secret provided.\r\nTrace ID: x"}`, 0, "", nil, true, 0, "AADSTS7000215"},
		{"graph no Mail.Send permission", graphChannel("f9"), 200, "", 403, `{"error":{"code":"ErrorAccessDenied","message":"Access is denied. Check credentials and try again."}}`, nil, true, 0, "Access is denied"},
		{"graph no such mailbox", graphChannel("f10"), 200, "", 404, `{"error":{"code":"ErrorInvalidUser","message":"The requested user is invalid."}}`, nil, true, 0, "requested user is invalid"},
		{"graph throttled", graphChannel("f11"), 200, "", 429, `{"error":{"code":"TooManyRequests","message":"slow down"}}`, map[string]string{"Retry-After": "30"}, false, 30 * time.Second, "slow down"},
		{"graph unavailable", graphChannel("f12"), 200, "", 503, `{"error":{"code":"ServiceNotAvailable","message":"try later"}}`, nil, false, 0, "try later"},
	} {
		a := newMailAPI(t)
		if c.tokenStatus != 200 {
			a.tokenStatus, a.tokenReply = c.tokenStatus, c.tokenReply
		}
		a.sendStatus = func(int) int { return c.sendStatus }
		a.sendReply, a.sendHeader = c.sendReply, c.header
		r := a.send(c.ch)
		if r.OK || r.Permanent != c.perm || r.RetryAfter != c.wait || !strings.Contains(r.Error, c.says) {
			t.Errorf("%s: ok=%v permanent=%v wait=%s error=%q; want permanent=%v wait=%s and %q", c.name, r.OK, r.Permanent, r.RetryAfter, r.Error, c.perm, c.wait, c.says)
		}
		if strings.Contains(r.Error, "CS-secret") || strings.Contains(r.Error, "RT-secret") || strings.Contains(r.Error, "AT-1") {
			t.Errorf("%s: a credential shows in %q", c.name, r.Error)
		}
	}
}

func TestMailAPIChecksAddressesWhenSaved(t *testing.T) {
	for _, c := range []struct{ kind, key, val string }{{"gmail-api", "from", "not an address"}, {"gmail-api", "to", "x"}, {"msgraph-mail", "from", "nobody"}} {
		ch := gmailChannel("v")
		if c.kind == "msgraph-mail" {
			ch = graphChannel("v")
		}
		ch.Opts[c.key] = c.val
		if err := ValidateChannel(c.kind, ch.Opts); err == nil {
			t.Errorf("%s %s=%q was accepted", c.kind, c.key, c.val)
		}
	}
	for _, ch := range []Channel{gmailChannel("v"), graphChannel("v")} {
		if err := ValidateChannel(ch.Kind, ch.Opts); err != nil {
			t.Errorf("%s: %v", ch.Kind, err)
		}
		delete(ch.Opts, "client-secret")
		if err := ValidateChannel(ch.Kind, ch.Opts); err == nil {
			t.Errorf("%s without client-secret was accepted", ch.Kind)
		}
	}
}
