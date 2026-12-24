package notify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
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

// A preset that declares a limit keeps to it for the longest message.
func TestEveryPresetKeepsToItsDeclaredLimits(t *testing.T) {
	declared := 0
	for _, ki := range presetKinds() {
		name := strings.TrimPrefix(ki.Kind, "webhook:")
		l := presets[name].Limits
		textMax := max(l.Text, l.Body)
		if textMax == 0 && l.BodyBytes == 0 {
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
					if l.BodyBytes > 0 && len(text) > l.BodyBytes {
						t.Errorf("%s %s %s: a text of %d bytes, declared limit %d", name, lang, m.Kind, len(text), l.BodyBytes)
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
