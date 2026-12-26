package notify

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/observation"
)

// longMessages are alerts at their longest, in signs that grow on the way:
// a quote takes two bytes in JSON, "&" three in an address, a Chinese
// character nine.
func longMessages(lang string) map[string]*Message {
	name := func(i int) string { return fmt.Sprintf("支付 \"网关\" & <gw> 100%% 实例%d", i) }
	group := aProblem(lang)
	h := GroupHost{Name: "app-01", Total: 500}
	for i := range 500 {
		h.Down = append(h.Down, GroupItem{Monitor: fmt.Sprintf("svc-%d", i), Title: name(i), Reason: "conn_refused"})
	}
	group.Group, group.DetailURL = &Group{Hosts: []GroupHost{h}}, "https://console.example/problems"
	detail := aProblem(lang)
	detail.Detail = strings.Repeat("\"\\&<>\t'%{}`*_[]🚀支付\n", 300)
	sites := aProblem(lang)
	sites.Observations = &observation.Snapshot{}
	for i := range 40 {
		sites.Observations.Rows = append(sites.Observations.Rows, observation.Row{NodeID: fmt.Sprintf("shanghai-dc-node-%02d", i), Status: "down"})
	}
	out := map[string]*Message{"group": group, "detail": detail, "sites": sites, "report": report(lang)}
	// The end of a title falls on every place of a quote, a line break and
	// an escape: 64 signs are the most a monitor's title has.
	for i := range 8 {
		m := aProblem(lang)
		m.Title = string([]rune(strings.Repeat("x", i) + strings.Repeat("\"\\<&\u2028🚀", 12))[:64])
		out[fmt.Sprintf("title%d", i)] = m
	}
	return out
}

// Whatever is cut to fit, what is sent is still a request the service can
// read: JSON that parses, an address no longer than the 8000 octets every
// server is asked to take (RFC 9110, 4.1), and a whole within the limit
// the service names for it, counted as it travels.
func TestACutMessageIsStillAValidRequest(t *testing.T) {
	whole := map[string]int{
		"dingtalk": 20000, "feishu": 20 << 10, "webhook:bark": 4096, "webhook:pushy": 4096, "webhook:gorush": 4096, "webhook:ntfy": 4096,
		"webhook:heii": 10240, "webhook:squadcast": 30000, "webhook:teams": 28000,
	}
	// VK Teams names 60 KB for the query (https://myteam.mail.ru/botapi/).
	address := map[string]int{"webhook:vkteams": 60000}
	for _, ki := range Kinds() {
		switch ki.Kind {
		case "log", "group", "email", "webhook", "msgraph-mail", "gmail-api", "custom-sms", "custom-voice":
			continue
		}
		ch, _ := matrixChannel(t, ki)
		for name, m := range longMessages("zh") {
			s := newStandIn(t)
			if p, ok := strings.CutPrefix(ki.Kind, "webhook:"); ok {
				s.reply = presetReply(p)
			}
			s.sender().Send(t.Context(), ch, m)
			r := s.last(t)
			if n, most := len(r.path)+1+len(r.query), max(address[ki.Kind], 8000); n > most {
				t.Errorf("%s %s: an address of %d bytes, at most %d", ki.Kind, name, n, most)
			}
			if strings.Contains(r.header.Get("Content-Type"), "json") && !json.Valid(r.body) {
				t.Errorf("%s %s: not JSON: %.300q", ki.Kind, name, r.body)
			}
			if most := whole[ki.Kind]; most > 0 && len(r.body) > most {
				t.Errorf("%s %s: a request of %d bytes, the service takes %d", ki.Kind, name, len(r.body), most)
			}
			if !utf8.Valid(r.body) {
				t.Errorf("%s %s: not UTF-8", ki.Kind, name)
			}
			if ki.Kind == "webhook:jsm" {
				// https://support.atlassian.com/opsgenie: "message" has 130 characters.
				var d struct{ Message string }
				if _ = json.Unmarshal(r.body, &d); utf8.RuneCountInString(d.Message) > 130 {
					t.Errorf("jsm %s: a message of %d characters", name, utf8.RuneCountInString(d.Message))
				}
			}
		}
	}
}

// The form says how long a message of a channel can be: what the service
// takes, or the cautious length where it names none, never "nothing".
func TestEveryKindNamesTheLengthOfAMessage(t *testing.T) {
	want := map[string][2]int{"wecom": {0, 2048}, "telegram": {4096, 0}, "discord": {2000, 0}, "webhook:clicksend": {600, 0},
		"webhook:webex": {0, presets["webex"].Limits.TextBytes}, "webhook": {0, 0}}
	for _, ki := range Kinds() {
		if w, ok := want[ki.Kind]; ok && w != [2]int{ki.MaxChars, ki.MaxBytes} {
			t.Errorf("%s: %d characters, %d bytes, want %v", ki.Kind, ki.MaxChars, ki.MaxBytes, w)
		}
		if ki.Preset && ki.Group != "email" && ki.MaxChars+ki.MaxBytes == 0 {
			t.Errorf("%s: no length", ki.Kind)
		}
	}
}

// A service that is sent the title only gets the sites in it, and both
// together keep to its limit; the name of the monitor is not what goes.
func TestTitleWithSitesKeepsToTheLimit(t *testing.T) {
	n := 0
	for _, ki := range presetKinds() {
		name := strings.TrimPrefix(ki.Kind, "webhook:")
		p := presets[name]
		if strings.Contains(p.URL+p.Body, ".Body") || strings.Contains(p.URL+p.Body, ".Text") || p.Limits.Title == 0 {
			continue
		}
		n++
		ch, _ := matrixChannel(t, ki)
		m := longMessages("en")["sites"]
		m.Title = "checkout"
		s := newStandIn(t)
		s.reply = presetReply(name)
		s.sender().Send(t.Context(), ch, m)
		r := s.last(t)
		found := false
		texts := leaves(r.header.Get("Content-Type"), r.body)
		q, _ := url.ParseQuery(r.query)
		for _, v := range q {
			texts = append(texts, v...)
		}
		for _, text := range texts {
			found = found || strings.Contains(text, "checkout") && strings.Contains(text, "shanghai-dc-node-00")
			if c := utf8.RuneCountInString(text); c > p.Limits.Title {
				t.Errorf("%s: a text of %d characters, at most %d", name, c, p.Limits.Title)
			}
		}
		if !found {
			t.Errorf("%s: no text names the monitor and the sites: %q", name, texts)
		}
	}
	if n < 10 {
		t.Fatalf("only %d services that take a title", n)
	}
}

// {{trunc n .X}} is at most n signs, the "…" included, in the body's own
// escaping: never half of a "\n" or of a "%E6". The other text functions
// change the value and not its escaping.
func TestTemplateFunctionsWorkOnTheValue(t *testing.T) {
	m := aProblem("zh")
	m.Title = "a\"b\\c\n支付&<gw>+1%"
	for n := range 25 {
		tpl := fmt.Sprintf(`{{trunc %d .Name}}`, n)
		want := string([]rune(m.Title)[:min(n, utf8.RuneCountInString(m.Title))])
		if n < utf8.RuneCountInString(m.Title) && n > 0 {
			want = string([]rune(m.Title)[:n-1]) + "…"
		}
		if n == 0 {
			want = ""
		}
		js, form := webhookBody(t, "json", `{"x":"`+tpl+`"}`, m), webhookBody(t, "form", "x="+tpl+"&y=1", m)
		var d struct{ X string }
		if err := json.Unmarshal([]byte(js), &d); err != nil || d.X != want {
			t.Errorf("trunc %d in JSON: %s (%v), want %q", n, js, err, want)
		}
		if q, err := url.ParseQuery(form); err != nil || q.Get("x") != want || q.Get("y") != "1" {
			t.Errorf("trunc %d in a form: %s (%v), want %q", n, form, err, want)
		}
		if text := webhookBody(t, "text", tpl, m); text != want {
			t.Errorf("trunc %d in text: %q, want %q", n, text, want)
		}
	}
	for tpl, want := range map[string]string{
		`{{upper .Name}}`:             strings.ToUpper(m.Title),
		`{{lower .Name}}`:             strings.ToLower(m.Title),
		`{{trunc 4 (upper .Name)}}`:   "A\"B…",
		`{{b64 "k"}}`:                 "aw==",
		`{{join "\", \"" .Tags}}`:     "env:prod\", \"x&y",
		`{{first 3 .Name}}`:           "a\"b",
		`{{trunc 30 "C:\\new\\tmp"}}`: `C:\new\tmp`,
	} {
		m.Tags = []string{"env:prod", "x&y"}
		var d struct{ X string }
		js := webhookBody(t, "json", `{"x":"`+tpl+`"}`, m)
		if err := json.Unmarshal([]byte(js), &d); err != nil || d.X != want && !strings.Contains(tpl, "C:") {
			t.Errorf("%s in JSON: %s (%v), want %q", tpl, js, err, want)
		}
		if q, err := url.ParseQuery(webhookBody(t, "form", "x="+tpl, m)); err != nil || q.Get("x") != want {
			t.Errorf("%s in a form: %q (%v), want %q", tpl, q.Get("x"), err, want)
		}
	}
	// base64 is of the value, not of its escaping.
	if got := webhookBody(t, "json", `{"x":"{{b64 .Name}}"}`, m); !strings.Contains(got, `"YSJiXGMK`) {
		t.Errorf("b64 in JSON: %s", got)
	}
}

func webhookBody(t *testing.T, ct, tpl string, m *Message) string {
	t.Helper()
	s := newStandIn(t)
	if a := s.sender().Send(t.Context(), Channel{Name: "w", Kind: "webhook", Opts: map[string]string{"url": "https://hook.example.com/x", "content-type": ct, "body": tpl}}, m); !a.OK {
		t.Fatalf("%s: %s", tpl, a.Error)
	}
	return string(s.last(t).body)
}

// Alibaba Cloud refuses a text message whose variable is empty or longer
// than 35 characters (isv.PARAM_LENGTH_LIMIT), holds a link or an address
// (isv.PARAM_NOT_SUPPORT_URL) or an emoji (isv.UNSUPPORTED_CONTENT); so
// does Tencent Cloud a link. A monitor named after its address, which
// most are, still reaches the phone.
// https://help.aliyun.com/zh/sms/user-guide/notification-template-specifications
// https://cloud.tencent.com/document/product/382/59177
func TestSMSVariablesAreOnesTheServiceTakes(t *testing.T) {
	link := regexp.MustCompile(`://|\d+\.\d+\.\d+\.\d+|[a-z0-9]\.[a-z]{2,}`)
	for title, want := range map[string]string{
		"支付网关":                               "支付网关",
		"www.example.com":                    "www-example-com",
		"https://pay.example.com/health?x=1": "pay-example-com/health?x=1",
		"db 10.0.0.5:3306":                   "db 10-0-0-5:3306",
		"🚀 checkout\n【api】":                  "checkout api",
		"release v2.1 ok":                    "release v2.1 ok",
		strings.Repeat("很长的监控名称", 9):         strings.Repeat("很长的监控名称", 5),
		"🚀": "-",
		"":  "-",
	} {
		for _, params := range []string{"{{.Name}}|{{.StatusText}}|{{.Target}}", ""} {
			m := aProblem("zh")
			m.Title = title
			o := map[string]string{}
			if params != "" {
				o["params"] = params
			}
			vals, err := smsParams(o, m)
			if err != nil {
				t.Fatal(err)
			}
			if params != "" && vals[0] != want {
				t.Errorf("%q becomes %q, want %q", title, vals[0], want)
			}
			for _, v := range vals {
				if n := utf8.RuneCountInString(v); n < 1 || n > 35 || link.MatchString(v) || strings.IndexFunc(v, func(r rune) bool { return unicode.Is(unicode.So, r) || unicode.IsControl(r) }) >= 0 {
					t.Errorf("%q: the variable %q is refused", title, v)
				}
			}
			if params == "" && utf8.RuneCountInString(vals[0]) > 20 {
				t.Errorf("%q: %q is longer than the 20 of a nickname variable", title, vals[0])
			}
		}
	}
}
