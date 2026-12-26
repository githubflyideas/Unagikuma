package notify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/i18n"
)

// What every preset must do, whether or not it has a contract of its own in
// contract_test.go: carry each field the user had to fill in, and keep to
// the limits it declares for the longest message the product sends.

// presetReply is what the preset's service answers when it took the message.
func presetReply(name string) string {
	r := presets[name].Success
	if r.Text != "" {
		return r.Text + " 1"
	}
	if r.Field == "" {
		return "{}"
	}
	first, _, _ := strings.Cut(r.Equals, "|")
	var v any = first
	if n, err := strconv.Atoi(first); err == nil {
		v = n
	} else if b, err := strconv.ParseBool(first); err == nil {
		v = b
	}
	parts := strings.Split(r.Field, ".")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] == "*" {
			v = []any{v}
			continue
		}
		v = map[string]any{parts[i]: v}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// leaves are the texts of a request body: each string of a JSON body, each
// value of a form, or the whole of anything else.
func leaves(ct string, body []byte) []string {
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			out = append(out, x)
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	var j any
	if json.Unmarshal(body, &j) == nil {
		walk(j)
		return out
	}
	if q, err := url.ParseQuery(string(body)); err == nil && strings.Contains(ct, "form") {
		for _, vs := range q {
			out = append(out, vs...)
		}
		return out
	}
	return []string{string(body)}
}

func presetKinds() []KindInfo {
	var out []KindInfo
	for _, k := range matrixKinds() {
		if strings.HasPrefix(k.Kind, "webhook:") {
			out = append(out, k)
		}
	}
	return out
}

// A field the user filled in and the request does not carry is a setting
// that does nothing.
func TestEveryPresetCarriesWhatTheUserFilledIn(t *testing.T) {
	for _, ki := range presetKinds() {
		name := strings.TrimPrefix(ki.Kind, "webhook:")
		ch, _ := matrixChannel(t, ki)
		s := newStandIn(t)
		s.reply = presetReply(name)
		a := s.sender().Send(context.Background(), ch, aProblem("en"))
		if !a.OK {
			t.Errorf("%s: %s", name, a.Error)
			continue
		}
		r := s.last(t)
		whole := r.path + "?" + r.query + "\n" + string(r.body)
		for k, vs := range r.header {
			whole += "\n" + k + ": " + strings.Join(vs, ",")
		}
		if u, p, ok := (&http.Request{Header: r.header}).BasicAuth(); ok {
			whole += "\n" + u + ":" + p
		}
		if u, err := url.QueryUnescape(r.query); err == nil {
			whole += "\n" + u
		}
		if u, err := url.PathUnescape(r.path); err == nil {
			whole += "\n" + u
		}
		var b strings.Builder
		for _, f := range ki.Fields {
			v := ch.Opts[f.Key]
			if v == "" || f.Type == "select" || f.Key == "url" || f.Type == "url" {
				continue
			}
			if f.Key == "to" {
				v = "13800000000" // sent as a list, or without the +86
			}
			enc := base64.StdEncoding.EncodeToString([]byte(v)) // some services take it encoded
			if !strings.Contains(whole, v) && !strings.Contains(whole, enc) && !strings.Contains(whole, url.QueryEscape(enc)) && !strings.Contains(whole, strings.ReplaceAll(v, "/", `\/`)) {
				b.WriteString(" " + f.Key)
			}
		}
		if b.Len() > 0 {
			t.Errorf("%s: filled in but not in the request:%s\n  %s %s?%s", name, b.String(), r.method, r.path, r.query)
		}
	}
}

// What the services document as the longest text, in the unit they count
// and with the page that says so (read on 26 December 2026), held against
// the message of a machine with 500 services. New Relic answers 200 and
// then drops an event with a longer value, so the alert is lost without a
// word; Webex, Threema, Pushy, Squadcast and Teams refuse it, some counting
// bytes, so that a text in Chinese is too long at a third of the characters;
// Flashduty, GitLab, GoAlert and HeyOnCall cut it.
//
// What stands after the list still arrives: since when, what the other
// sites see, and the link to the rest.
func TestDocumentedLimits(t *testing.T) {
	size := func(s string) int { return len(s) }
	units := func(s string) int { return len(utf16.Encode([]rune(s))) }
	for name, d := range map[string]struct {
		max   int
		len   func(string) int
		whole bool // of the whole request, not of one text
		page  string
	}{
		"newrelic":  {4096, size, false, "https://docs.newrelic.com/docs/data-apis/ingest-apis/event-api/introduction-event-api/"},
		"flashduty": {2048, units, false, "https://docs.flashduty.com/zh/on-call/integration/alert-integration/alert-sources/standard-alert"},
		"gitlab":    {1000, units, false, "https://gitlab.com/gitlab-org/gitlab/-/blob/master/app/models/alert_management/alert.rb"},
		"goalert":   {6144, size, false, "https://github.com/target/goalert/blob/master/alert/alert.go"},
		"heii":      {10240, size, true, "https://heyoncall.com/docs"},
		"squadcast": {30000, size, true, "https://support.squadcast.com/integrations/incident-webhook-incident-webhook-api"},
		"teams":     {28000, size, true, "https://learn.microsoft.com/en-us/microsoftteams/platform/webhooks-and-connectors/how-to/add-incoming-webhook"},
		"webex":     {7439, size, false, "https://developer.webex.com/docs/api/v1/messages/create-a-message"},
		"threema":   {3500, size, false, "https://gateway.threema.ch/en/developer/api"},
		"line":      {5000, units, false, "https://developers.line.biz/en/reference/messaging-api/"},
		"kook":      {8000, units, false, "https://developer.kookapp.cn/doc/http/message"},
		"max":       {4000, units, false, "https://dev.max.ru/docs-api/methods/POST/messages"},
		"whatsapp":  {4096, units, false, "https://developers.facebook.com/docs/whatsapp/cloud-api/messages/text-messages"},
		"ntfy":      {4096, size, true, "https://docs.ntfy.sh/publish/"},
		"notifery":  {2048, units, false, "https://docs.notifery.com/api/event"},
		"wxpusher":  {60000, size, false, "https://wxpusher.zjiecode.com/docs/"},
		"pushy":     {4096, size, true, "https://pushy.me/docs/api/send-notifications"},
		// Carried on by Apple and Google in messages of 4 KB.
		"gorush": {4096, size, true, "https://developer.apple.com/documentation/usernotifications/generating-a-remote-notification"},
		"bark":   {4096, size, true, "https://developer.apple.com/documentation/usernotifications/generating-a-remote-notification"},
	} {
		ch, _ := matrixChannel(t, kindByName(t, "webhook:"+name))
		for _, lang := range []string{"zh", "ru", "en"} {
			m := aProblem(lang)
			h := GroupHost{Name: "app-01", Total: 500}
			for i := range 500 {
				h.Down = append(h.Down, GroupItem{Monitor: fmt.Sprintf("svc-%d", i), Title: fmt.Sprintf("🚀 支付网关服务实例编号%d", i), Reason: "conn_refused"})
			}
			m.Group, m.DetailURL = &Group{Hosts: []GroupHost{h}}, "https://console.example/problems"
			s := newStandIn(t)
			s.reply = presetReply(name)
			if a := s.sender().Send(context.Background(), ch, m); !a.OK {
				t.Fatalf("%s: %s", name, a.Error)
			}
			r, said, linked := s.last(t), false, false
			texts := leaves(r.header.Get("Content-Type"), r.body)
			for _, text := range texts {
				said = said || strings.Contains(text, i18n.T(lang, "msg.cut", "n", "")[:8])
				linked = linked || strings.Contains(text, m.DetailURL)
			}
			if d.whole {
				texts = []string{string(r.body)}
			}
			for _, text := range texts {
				if n := d.len(text); n > d.max {
					t.Errorf("%s %s: a text of %d, the service takes %d (%s)", name, lang, n, d.max, d.page)
				}
			}
			if !said {
				t.Errorf("%s %s: nothing says that the list is not complete", name, lang)
			}
			if !linked {
				t.Errorf("%s %s: the link after the list was cut off", name, lang)
			}
		}
	}
}

// A service that names no limit gets a text short enough for the strictest
// of its kind, and is never the one that a long alert is lost on. Mail and
// the automation services, whose limits are megabytes, get the whole.
func TestEveryTextHasALimit(t *testing.T) {
	for _, ki := range presetKinds() {
		name := strings.TrimPrefix(ki.Kind, "webhook:")
		p, all := presets[name], strings.Join(append(values(presets[name].Headers), presets[name].URL, presets[name].Body), " ")
		l := p.Limits
		for text, limited := range map[string]bool{".Title": l.Title > 0, ".Body": l.Body+l.BodyBytes > 0, ".Text": l.Text+l.TextBytes > 0} {
			if strings.Contains(all, text+"}") && !limited && p.Group != "email" {
				t.Errorf("%s: %s has no limit", name, text)
			}
		}
	}
	// The built-in kinds cut the list and keep the end as well.
	s := newStandIn(t)
	m := aProblem("zh")
	h := GroupHost{Name: "app-01", Total: 500}
	for i := range 500 {
		h.Down = append(h.Down, GroupItem{Monitor: fmt.Sprintf("svc-%d", i), Reason: "timeout"})
	}
	m.Group, m.DetailURL = &Group{Hosts: []GroupHost{h}}, "https://console.example/problems"
	if a := s.sender().Send(context.Background(), Channel{Name: "w", Kind: "wecom", Opts: map[string]string{"url": "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=k"}}, m); !a.OK {
		t.Fatal(a.Error)
	}
	if text := jsonField("text", "content")(s.last(t)); len(text) > 2048 || !strings.Contains(text, m.DetailURL) || !strings.Contains(text, "已截断") || len(text) < 1700 {
		t.Fatalf("%d bytes: %s", len(text), text)
	}
	if m.listCap != 0 {
		t.Fatal("the message itself was changed: the next channel would get the short one")
	}
}

// A preset that declares a limit keeps to it for the longest message.
func TestEveryPresetKeepsToItsDeclaredLimits(t *testing.T) {
	declared := 0
	for _, ki := range presetKinds() {
		name := strings.TrimPrefix(ki.Kind, "webhook:")
		l := presets[name].Limits
		textMax, bytesMax := max(l.Text, l.Body), max(l.TextBytes, l.BodyBytes)
		if textMax == 0 && bytesMax == 0 {
			continue
		}
		declared++
		ch, _ := matrixChannel(t, ki)
		for _, lang := range []string{"zh", "en"} {
			for _, m := range []*Message{aProblem(lang), report(lang)} {
				s := newStandIn(t)
				s.reply = presetReply(name)
				a := s.sender().Send(context.Background(), ch, m)
				if !a.OK {
					t.Errorf("%s %s %s: %s", name, lang, m.Kind, a.Error)
					continue
				}
				r := s.last(t)
				if l.BodyBytes > 0 && len(r.body) > l.BodyBytes && strings.HasPrefix(r.header.Get("Content-Type"), "text/plain") {
					t.Errorf("%s %s %s: body is %d bytes, declared limit %d", name, lang, m.Kind, len(r.body), l.BodyBytes)
				}
				for _, text := range leaves(r.header.Get("Content-Type"), r.body) {
					if textMax > 0 && len(utf16.Encode([]rune(text))) > textMax {
						t.Errorf("%s %s %s: a text of %d characters, declared limit %d", name, lang, m.Kind, utf8.RuneCountInString(text), textMax)
						break
					}
					if bytesMax > 0 && len(text) > bytesMax {
						t.Errorf("%s %s %s: a text of %d bytes, declared limit %d", name, lang, m.Kind, len(text), bytesMax)
						break
					}
				}
			}
		}
	}
	if declared < 10 {
		t.Fatalf("only %d presets declare limits", declared)
	}
}

// A short title keeps all the room it has: the mark in front of it counts
// as one, so that the end of the monitor's name is not cut for it.
func TestShortTitleKeepsTheName(t *testing.T) {
	p, m := presets["serverchan"], aProblem("zh")
	m.Kind, m.Monitor = "RECOVERY", ""
	for n := 1; n < 40; n++ {
		m.Title = strings.Repeat("x", n)
		full, _ := textOf(nil, m)
		if utf8.RuneCountInString(full) != p.Limits.Title {
			continue
		}
		if len(utf16.Encode([]rune(full))) <= p.Limits.Title {
			t.Fatalf("no sign that counts twice: %q", full)
		}
		if got := p.fitted(m, map[string]string{}, false)["Title"]; got != full {
			t.Fatalf("got %q, want %q", got, full)
		}
		return
	}
	t.Fatal("no title of the full length")
}
