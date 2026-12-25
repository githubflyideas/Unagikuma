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

// What the services document as the longest text, in the unit they count,
// held against the message of a machine with 500 services. New Relic
// answers 200 and then drops an event with a longer value, so the alert is
// lost without a word; Webex, Threema and Pushy refuse it, counting bytes,
// so that a text in Chinese or Russian is too long at a third or half of
// the characters; Flashduty and GitLab cut it, and with it the line that
// says how many are missing.
func TestDocumentedLimits(t *testing.T) {
	size := func(s string) int { return len(s) }
	units := func(s string) int { return len(utf16.Encode([]rune(s))) }
	for name, d := range map[string]struct {
		max   int
		len   func(string) int
		whole bool // of the whole request, not of one text
	}{
		"newrelic": {4096, size, false}, "flashduty": {2048, utf8.RuneCountInString, false}, "gitlab": {1000, utf8.RuneCountInString, false},
		"webex": {7439, size, false}, "threema": {3500, size, false}, "line": {5000, units, false},
		// Carried on by Apple and Google in messages of 4 KB.
		"pushy": {4096, size, true}, "gorush": {4096, size, true}, "bark": {4096, size, true},
	} {
		ch, _ := matrixChannel(t, kindByName(t, "webhook:"+name))
		for _, lang := range []string{"zh", "ru", "en"} {
			m := aProblem(lang)
			h := GroupHost{Name: "app-01", Total: 500}
			for i := range 500 {
				h.Down = append(h.Down, GroupItem{Monitor: fmt.Sprintf("svc-%d", i), Title: fmt.Sprintf("🚀 支付网关服务实例编号%d", i), Reason: "conn_refused"})
			}
			m.Group = &Group{Hosts: []GroupHost{h}}
			s := newStandIn(t)
			s.reply = presetReply(name)
			if a := s.sender().Send(context.Background(), ch, m); !a.OK {
				t.Fatalf("%s: %s", name, a.Error)
			}
			r, said := s.last(t), false
			texts := leaves(r.header.Get("Content-Type"), r.body)
			for _, text := range texts {
				said = said || strings.Contains(text, i18n.T(lang, "msg.cut", "n", "")[:8])
			}
			if d.whole {
				texts = []string{string(r.body)}
			}
			for _, text := range texts {
				if n := d.len(text); n > d.max {
					t.Errorf("%s %s: a text of %d, the service takes %d", name, lang, n, d.max)
				}
			}
			if !said {
				t.Errorf("%s %s: nothing says that the list is not complete", name, lang)
			}
		}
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
				if l.BodyBytes > 0 && len(r.body) > l.BodyBytes && !strings.Contains(r.header.Get("Content-Type"), "json") {
					t.Errorf("%s %s %s: body is %d bytes, declared limit %d", name, lang, m.Kind, len(r.body), l.BodyBytes)
				}
				for _, text := range leaves(r.header.Get("Content-Type"), r.body) {
					if textMax > 0 && utf8.RuneCountInString(text) > textMax {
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
