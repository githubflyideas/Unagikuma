package notify

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A delivery is reported as delivered only when the service said so. The
// refusals in testdata/refusals.json are what the real services answered to
// a well-formed message sent with invalid credentials (one request each,
// 24 December 2026): the status and the body as they came, with addresses
// taken out.

type refusal struct {
	Kind   string `json:"kind"`
	Status int    `json:"status"`
	Reply  string `json:"reply"`
}

func recordedRefusals(t *testing.T) []refusal {
	t.Helper()
	b, err := os.ReadFile("testdata/refusals.json")
	if err != nil {
		t.Fatal(err)
	}
	var out []refusal
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) < 80 {
		t.Fatalf("only %d refusals", len(out))
	}
	return out
}

func kindByName(t *testing.T, name string) KindInfo {
	t.Helper()
	for _, k := range Kinds() {
		if k.Kind == name || k.Kind == "webhook:"+name {
			return k
		}
	}
	t.Fatalf("no kind %s", name)
	return KindInfo{}
}

// answered sends one problem to a stand-in that gives this answer.
func answered(t *testing.T, name string, status int, reply string) Attempt {
	t.Helper()
	ch, _ := matrixChannel(t, kindByName(t, name))
	s := newStandIn(t)
	s.status, s.reply = status, reply
	return s.sender().Send(context.Background(), ch, aProblem("en"))
}

func TestRecordedRefusalsAreRefusals(t *testing.T) {
	// Two answers do not say that it is about the key: PromoSMS gives a bare
	// status 400, and ClickUp looks at the workspace before the token.
	silent := map[string]bool{"promosms": true, "clickup": true}
	for _, r := range recordedRefusals(t) {
		a := answered(t, r.Kind, r.Status, r.Reply)
		if a.OK {
			t.Errorf("%s: a refusal is reported as delivered: HTTP %d %s", r.Kind, r.Status, r.Reply)
			continue
		}
		if !a.Permanent {
			t.Errorf("%s: a wrong key is tried again: %s", r.Kind, a.Error)
		}
		if a.Error == "" || strings.Contains(a.Error, "map[") {
			t.Errorf("%s: error %q", r.Kind, a.Error)
		}
		if a.Cause != CauseCredentials && a.Cause != CauseGone && !silent[r.Kind] {
			t.Errorf("%s: cause %q, want credentials or gone: %s", r.Kind, a.Cause, a.Error)
		}
	}
}

// Answers taken from the services' documentation: refusals that come with a
// 2xx status, and the answers to a message that was taken.
var documentedAnswers = []struct {
	kind   string
	status int
	reply  string
	ok     bool
	cause  string
}{
	{"onebot", 200, `{"status":"ok","retcode":0,"data":{"message_id":1}}`, true, ""},
	{"onebot", 200, `{"status":"async","retcode":1,"data":null}`, true, ""},
	{"onebot", 200, `{"status":"failed","retcode":100,"data":null,"wording":"group does not exist"}`, false, CauseRecipient},
	{"milky", 200, `{"status":"ok","retcode":0,"data":{"message_seq":23333,"time":1234567890}}`, true, ""},
	{"milky", 200, `{"status":"failed","retcode":-403,"message":"未处于登录状态"}`, false, CauseService},
	{"milky", 200, `{"status":"failed","retcode":-404,"message":"user_id 对应的好友不存在"}`, false, CauseRecipient},
	{"smseagle", 200, "OK; ID=297", true, ""},
	{"smseagle", 200, "Invalid login or password", false, CauseCredentials},
	{"apprise", 200, `{"error":null}`, true, ""},
	{"apprise", 204, "", false, CauseGone},
	{"gorush", 200, `{"counts":1,"logs":[],"success":"ok"}`, true, ""},
	{"gorush", 200, `{"counts":1,"logs":[{"type":"failed-push","platform":"android","token":"x","message":"","error":"invalid registration token"}],"success":"ok"}`, false, CauseRecipient},
	{"dooray", 200, `{"header":{"isSuccessful":true,"resultCode":0,"resultMessage":""}}`, true, ""},
	{"dooray", 200, `{"header":{"isSuccessful":false,"resultCode":-1,"resultMessage":"invalid token"}}`, false, CauseCredentials},
	{"infobip", 200, `{"bulkId":"1","messages":[{"to":"1","status":{"groupId":1,"groupName":"PENDING","id":26,"name":"PENDING_ACCEPTED"}}]}`, true, ""},
	{"infobip", 200, `{"messages":[{"to":"1","status":{"groupId":5,"groupName":"REJECTED","id":12,"name":"REJECTED_NOT_ENOUGH_CREDITS","description":"Not enough credits"}}]}`, false, CauseQuota},
	{"unifonic", 200, `{"success":true,"message":"","errorCode":"ER-00","data":{"MessageID":1}}`, true, ""},
	{"unifonic", 200, `{"success":false,"message":"Insufficient balance","errorCode":"ER-07"}`, false, CauseQuota},
	{"bearsms", 200, `{"data":[{"status":"OK","error":"0","smslog_id":"1","to":"1"}],"error_string":null}`, true, ""},
	{"bearsms", 200, `{"status":"ERR","error":"100","error_string":"authentication failed"}`, false, CauseCredentials},
	{"splunk", 200, `{"result":"success","entity_id":"x"}`, true, ""},
	{"splunk", 200, `{"result":"failure","messages":"Invalid routing key"}`, false, CauseCredentials},
	{"callmebot", 200, "Message queued. You will receive it in a few seconds.", true, ""},
	{"callmebot", 203, "APIKey is invalid", false, CauseCredentials},
	{"cellsynt", 200, "OK: 2f9b0e1a,8d3c", true, ""},
	{"egosms", 200, "OK", true, ""},
	{"serwersms", 200, `{"success":true,"queued":1,"unsent":0}`, true, ""},
	{"sevenio", 200, `{"success":"100","total_price":0.075,"messages":[{"id":"1","success":true,"error":null}]}`, true, ""},
	{"sevenio", 200, "100", true, ""},
	{"sevenio", 200, `{"success":"500","messages":null}`, false, CauseQuota},
	{"smsc", 200, `{"id":1,"cnt":1}`, true, ""},
	{"smsc", 200, `{"error":"no money","error_code":3}`, false, CauseQuota},
	{"smsmanager", 200, "OK|12345|420777000000", true, ""},
	{"smsplanet", 200, `{"messageId":"191919"}`, true, ""},
	{"stackfield", 200, `{"Result":"1","ErrorText":""}`, true, ""},
	{"vk", 200, `{"response":5}`, true, ""},
	{"vk", 200, `{"error":{"error_code":901,"error_msg":"Can't send messages for users without permission"}}`, false, CauseRecipient},
	{"vk", 200, `{"error":{"error_code":6,"error_msg":"Too many requests per second"}}`, false, CauseRate},
	{"vonage", 200, `{"message-count":"1","messages":[{"to":"1","status":"0"}]}`, true, ""},
	{"vonage", 200, `{"message-count":"1","messages":[{"status":"9","error-text":"Quota Exceeded - rejected"}]}`, false, CauseQuota},
	{"yzj", 200, `{"data":"x","error":null,"errorCode":0,"success":true}`, true, ""},
	{"signalgrid", 200, `{"ruuid":"2","text":"OK","code":"200","node":"n","time":"9ms"}`, true, ""},
	{"pushplus", 200, `{"code":200,"msg":"请求成功","data":"x"}`, true, ""},
	{"pushplus", 200, `{"code":888,"msg":"积分不足，需要充值"}`, false, CauseQuota},
	{"slack", 200, "ok", true, ""},
	{"gotify", 200, `{"id":25,"appid":5,"message":"x"}`, true, ""},
	{"matrix", 200, `{"event_id":"$x"}`, true, ""},
	{"telnyx", 200, `{"data":{"id":"1","errors":[],"record_type":"message"}}`, true, ""},
	{"46elks", 200, `{"status":"created","id":"s1","to":"+46700000000"}`, true, ""},
	{"line", 200, `{"sentMessages":[{"id":"1"}]}`, true, ""},
	{"jsm", 202, `{"result":"Request will be processed","took":0.1,"requestId":"r"}`, true, ""},
	{"evolution", 201, `{"key":{"id":"x"},"status":"PENDING"}`, true, ""},
	{"whatsapp", 200, `{"messaging_product":"whatsapp","messages":[{"id":"wamid.x"}]}`, true, ""},
	{"octopush", 201, `{"sms_ticket":"sms_1","number_of_contacts":1,"residual_credit":10}`, true, ""},
	{"plivo", 202, `{"api_id":"x","message":"message(s) queued","message_uuid":["y"]}`, true, ""},
	{"splunk", 200, ``, true, ""},
	// Services with no rule of their own: an answer that says in so many
	// words that it failed is believed; one that says nothing about it is
	// taken as the 2xx it came with.
	{"whapi", 200, `{"sent":true,"message":{"id":"x"}}`, true, ""},
	{"zapi", 200, `{"error":"Instance not connected"}`, false, CauseRefused},
	{"techulus", 200, `{"success":false,"message":"Too many requests"}`, false, CauseRate},
	{"360messenger", 201, `{"success":true,"statusCode":201,"errors":[]}`, true, ""},
	{"signal", 201, `{"timestamp":"1"}`, true, ""},
	{"n8n", 200, `{"error":"whatever the workflow answers"}`, true, ""},
}

func TestDocumentedAnswersAreReadRight(t *testing.T) {
	for _, c := range documentedAnswers {
		a := answered(t, c.kind, c.status, c.reply)
		if a.OK != c.ok {
			t.Errorf("%s: %d %s: delivered=%v, want %v (%s)", c.kind, c.status, c.reply, a.OK, c.ok, a.Error)
			continue
		}
		if a.Cause != c.cause {
			t.Errorf("%s: %s: cause %q, want %q (%s)", c.kind, c.reply, a.Cause, c.cause, a.Error)
		}
	}
}

// direct sends every request to one address, past any proxy of the
// environment.
type direct struct{ to string }

// directTransport answers for two hosts by itself: no-such-host.invalid, so
// the test needs no name server, and closed-port.invalid, as a port that was
// free a moment ago may be another test server's now.
var directTransport = &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
	switch host, _, _ := net.SplitHostPort(addr); host {
	case "no-such-host.invalid":
		return nil, &net.OpError{Op: "dial", Net: network, Err: &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}}
	case "closed-port.invalid":
		return nil, &net.OpError{Op: "dial", Net: network, Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	}
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}}

func (d direct) RoundTrip(req *http.Request) (*http.Response, error) {
	u, _ := url.Parse(d.to)
	c := req.Clone(req.Context())
	c.URL.Scheme, c.URL.Host = u.Scheme, u.Host
	return directTransport.RoundTrip(c)
}

// Every kind names the cause of a failure that is not about what was sent.
func TestEveryKindNamesTheCause(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // or the server does not see the client leave
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	selfSigned := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(selfSigned.Close)
	for _, ki := range matrixKinds() {
		ch, _ := matrixChannel(t, ki)
		for _, c := range []struct {
			status int
			reply  string
			header map[string]string
			cause  string
		}{
			{429, "slow down", nil, CauseRate},
			{503, "busy", nil, CauseService},
			{500, `{"message":"invalid token cache"}`, nil, CauseService},
			{302, "", map[string]string{"Location": "https://elsewhere.example.com/"}, CauseRedirect},
			{407, "", nil, CauseProxy},
		} {
			s := newStandIn(t)
			s.status, s.reply, s.header = c.status, c.reply, c.header
			cl := *s.sender()
			cl.Client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			if a := cl.Send(context.Background(), ch, aProblem("en")); a.OK || a.Cause != c.cause {
				t.Errorf("%s: HTTP %d: cause %q, want %q (%s)", ki.Kind, c.status, a.Cause, c.cause, a.Error)
			}
		}
		for _, c := range []struct{ to, cause string }{
			{"http://closed-port.invalid", CauseConnect}, {slow.URL, CauseTimeout}, {selfSigned.URL, CauseCertificate}, {"https://no-such-host.invalid", CauseName},
		} {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if c.cause == CauseTimeout {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 30*time.Millisecond)
			}
			a := (&Sender{Client: &http.Client{Transport: direct{c.to}}}).Send(ctx, ch, aProblem("en"))
			cancel()
			if a.OK || a.Permanent || a.Cause != c.cause {
				t.Errorf("%s: %s: cause %q permanent %v, want %q (%s)", ki.Kind, c.to, a.Cause, a.Permanent, c.cause, a.Error)
			}
		}
	}
}

// Three recipients in a channel's list: every one of them is addressed, in
// one request where the service takes a list and in one request each where
// it does not.
func TestEveryRecipientIsAddressed(t *testing.T) {
	// Services whose documentation takes one comma-separated value.
	commas := map[string]bool{"smseagle": true, "smsmanager": true, "smsc": true, "smspartner": true, "smsplanet": true, "cellsynt": true,
		"bearsms": true, "serwersms": true, "turbosmtp": true}
	three := []string{"8613800000001", "8613800000002", "8613800000003"}
	for _, ki := range presetKinds() {
		name := strings.TrimPrefix(ki.Kind, "webhook:")
		has, mail := false, presets[name].Group == "email"
		for _, f := range ki.Fields {
			has = has || f.Key == "to"
		}
		if !has {
			continue
		}
		ch, _ := matrixChannel(t, ki)
		want := three
		if mail {
			want = []string{"a1@example.com", "a2@example.com", "a3@example.com"}
		}
		ch.Opts["to"] = strings.Join(want, ", ")
		if name == "callmebot" {
			if err := ValidateChannel(ch.Kind, ch.Opts); !OnlyWarns(err) || !strings.Contains(err.Error(), "one") {
				t.Errorf("callmebot: its key belongs to one number, a list is accepted: %v", err)
			}
			continue
		}
		s := newStandIn(t)
		s.reply = presetReply(name)
		a := s.sender().Send(context.Background(), ch, aProblem("en"))
		if !a.OK {
			t.Errorf("%s: %s", name, a.Error)
			continue
		}
		for _, r := range want {
			seen := 0
			for _, q := range s.reqs {
				whole := q.path + "?" + q.query + "\n" + string(q.body)
				if strings.Contains(whole, r) {
					seen++
					others := 0
					for _, o := range want {
						if strings.Contains(whole, o) {
							others++
						}
					}
					if others > 1 && !commas[name] && strings.Contains(unescaped(whole), strings.Join(want, ",")) {
						t.Errorf("%s: three recipients are sent as one: %s", name, whole)
					}
					if strings.Contains(unescaped(whole), ", "+r) {
						t.Errorf("%s: a blank is part of a recipient: %s", name, whole)
					}
				}
			}
			if seen != 1 {
				t.Errorf("%s: recipient %s is addressed %d times in %d requests", name, r, seen, len(s.reqs))
			}
		}
	}
}

func unescaped(s string) string {
	return strings.NewReplacer("%2C", ",", "%2c", ",", "%2B", "+", "%40", "@", "%20", " ", "+", " ").Replace(s)
}

// One recipient the service refuses does not keep the others from getting
// the message, and the refusal shows; a wrong key is not tried once per
// recipient; the list has a limit.
func TestRecipientsOneByOne(t *testing.T) {
	ch := Channel{Name: "wa", Kind: "webhook", Opts: map[string]string{"preset": "whapi", "token": "k", "to": "111,222,333"}}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n++; n == 2 {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"recipient not found"}`))
			return
		}
		w.Write([]byte(`{"sent":true}`))
	}))
	defer srv.Close()
	s := &Sender{Client: &http.Client{Transport: rewrite{srv.URL}}}
	a := s.Send(context.Background(), ch, aProblem("en"))
	if !a.OK || n != 3 || !strings.HasPrefix(a.Partial, "1 of 3") || !strings.Contains(a.Partial, "222") || !strings.Contains(a.Partial, "recipient not found") {
		t.Errorf("ok=%v requests=%d partial=%q", a.OK, n, a.Partial)
	}

	bad := newStandIn(t)
	bad.status, bad.reply = 401, `{"message":"invalid token"}`
	a = bad.sender().Send(context.Background(), ch, aProblem("en"))
	if a.OK || !a.Permanent || a.Cause != CauseCredentials || len(bad.reqs) != 1 {
		t.Errorf("wrong key: ok=%v permanent=%v cause=%q requests=%d", a.OK, a.Permanent, a.Cause, len(bad.reqs))
	}

	many := make([]string, maxRecipients+1)
	for i := range many {
		many[i] = "8613800000000"
	}
	ch.Opts["to"] = strings.Join(many, ",")
	if err := ValidateChannel(ch.Kind, ch.Opts); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("%d recipients: %v", len(many), err)
	}
	ch.Opts["to"] = strings.Join(many[1:], ",")
	if err := ValidateChannel(ch.Kind, ch.Opts); err != nil {
		t.Errorf("%d recipients: %v", len(many)-1, err)
	}
}

// Two incidents never share a key at the service that keeps them, or the
// second would be taken for the first; and a recovery carries the key of
// the problem it ends.
func TestIncidentKeys(t *testing.T) {
	// These have no key of their own: each message is an entry by itself, or
	// the address stands for one incident at a time (HeyOnCall's trigger).
	without := map[string]string{"github": "issue", "gitea": "issue", "newrelic": "event", "datadog": "event", "heii": "trigger", "alertnow": "", "halopsa": "", "flowtriq": "the monitor's name"}
	for _, ki := range presetKinds() {
		name := strings.TrimPrefix(ki.Kind, "webhook:")
		if presets[name].Group != "incident" {
			continue
		}
		if _, ok := without[name]; ok && !strings.Contains(presets[name].URL+presets[name].Body, "GlobalIncidentID") {
			continue
		}
		send := func(id, kind string) string {
			ch, _ := matrixChannel(t, ki)
			s := newStandIn(t)
			s.reply = presetReply(name)
			m := aProblem("en")
			m.GlobalIncidentID, m.Kind = id, kind
			if a := s.sender().Send(context.Background(), ch, m); !a.OK {
				t.Fatalf("%s: %s", name, a.Error)
			}
			r := s.last(t)
			return unescaped(strings.ReplaceAll(r.path+"?"+r.query+"\n"+string(r.body), "%3A", ":"))
		}
		for _, id := range []string{"hq:e1:7", "hq:e1:8"} {
			key := "unagikuma-" + id
			for _, kind := range []string{"PROBLEM", "RECOVERY"} {
				if got := send(id, kind); !strings.Contains(got, key) {
					t.Errorf("%s: %s of %s does not carry its key: %s", name, kind, id, got)
				}
			}
		}
	}
}

// VK drops a message whose random_id it saw in the last hour. Two alerts of
// one second must differ in it, and a second try of one alert must not.
func TestVKMessagesOfOneSecond(t *testing.T) {
	send := func(delivery string) string {
		ch, _ := matrixChannel(t, kindByName(t, "vk"))
		s := newStandIn(t)
		s.reply = `{"response":5}`
		m := aProblem("en")
		m.DeliveryID = delivery
		if a := s.sender().Send(context.Background(), ch, m); !a.OK {
			t.Fatal(a.Error)
		}
		_, rest, _ := strings.Cut(string(s.last(t).body), "random_id=")
		id, _, _ := strings.Cut(rest, "&")
		return id
	}
	a, b, again := send("0123456789abcdef"), send("0123456789abcdee"), send("0123456789abcdef")
	if a == b || a != again || a == "" || a == "0" || len(a) > 10 {
		t.Errorf("random_id: %s, %s, again %s", a, b, again)
	}
}

// success-match= is an extra condition on a preset's answer as it is on a
// plain webhook's.
func TestSuccessMatchOnAPreset(t *testing.T) {
	ch := Channel{Name: "g", Kind: "webhook", Opts: map[string]string{"preset": "gotify", "server": "https://g.example.com", "token": "t", "success-match": `"appid"`}}
	s := newStandIn(t)
	s.reply = `{"id":1}`
	if a := s.sender().Send(context.Background(), ch, aProblem("en")); a.OK || a.Cause != CauseReply {
		t.Errorf("ok=%v cause=%q", a.OK, a.Cause)
	}
	s.reply = `{"id":1,"appid":2}`
	if a := s.sender().Send(context.Background(), ch, aProblem("en")); !a.OK {
		t.Error(a.Error)
	}
}

// Failures the providers with an API of their own answered to invalid
// credentials (24 December 2026).
func TestCausesOfRecordedErrors(t *testing.T) {
	for text, want := range map[string]string{
		"access token: HTTP 400: invalid_request AADSTS900023: Specified tenant identifier 'v-tenant' is neither a valid DNS name, nor a valid external domain.": CauseCredentials,
		"access token: HTTP 401: invalid_client The OAuth client was not found.":                                                                                 CauseCredentials,
		"aliyun: InvalidAccessKeyId.NotFound Specified access key is not found.":                                                                                 CauseCredentials,
		"tencent cloud: AuthFailure.SecretIdNotFound The SecretId is not found, please ensure that your SecretId is correct.":                                    CauseCredentials,
		"HTTP 401: Authentication Error - invalid username":                                                                                                      CauseCredentials,
		"aliyun: isv.BUSINESS_LIMIT_CONTROL 触发小时级流控Permits:5":                                                                                                    CauseRate,
		"aliyun: isv.AMOUNT_NOT_ENOUGH 账户余额不足":                                                                                                                   CauseQuota,
		"aliyun: isv.MOBILE_NUMBER_ILLEGAL 非法手机号":                                                                                                                CauseRecipient,
		"aliyun: isv.SMS_SIGNATURE_ILLEGAL 短信签名不合法":                                                                                                              CauseRefused,
		"535 5.7.8 Username and Password not accepted":                                                                                                           CauseCredentials,
	} {
		if got := causeOf(0, text); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

// A service that stops answering in the middle of a list ends the delivery
// in the channel's own time, and the rest of the list is accounted for.
func TestRecipientsOfASilentService(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if n++; n > 1 {
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	ch := Channel{Name: "wa", Kind: "webhook", Opts: map[string]string{"preset": "waha", "server": srv.URL, "to": "1,2,3,4,5"}}
	a := (&Sender{}).Send(ctx, ch, aProblem("en"))
	if !a.OK || !strings.HasPrefix(a.Partial, "4 of 5 ") || !strings.Contains(a.Partial, "3 more were not tried") || time.Since(start) > 2*time.Second {
		t.Errorf("ok=%v partial=%q after %s", a.OK, a.Partial, time.Since(start))
	}
}

// Whatever a service answers, reading it ends, does not panic, and a
// refusal always says something.
func FuzzReply(f *testing.F) {
	for _, c := range documentedAnswers {
		f.Add(c.status, c.reply)
	}
	f.Add(200, strings.Repeat("[", 20000))
	f.Add(200, strings.Repeat(`{"error":`, 9000)+"1"+strings.Repeat("}", 9000))
	f.Add(200, `{"messages":[`+strings.Repeat(`{"status":{"groupId":null}},`, 500)+`0]}`)
	f.Fuzz(func(t *testing.T, status int, reply string) {
		if len(reply) > respCap {
			reply = reply[:respCap]
		}
		for _, p := range presets {
			err := p.Success.check(p.Name, p.Group != "automation", "")(status, http.Header{}, []byte(reply))
			if err == nil {
				if status < 200 || status > 299 {
					t.Fatalf("%s: HTTP %d is a success", p.Name, status)
				}
				continue
			}
			a := Attempt{Status: status}
			classify(&a, err)
			if a.Error == "" || a.Cause == "" || len(a.Error) > 2000 {
				t.Fatalf("%s: error %q cause %q", p.Name, a.Error, a.Cause)
			}
		}
	})
}
