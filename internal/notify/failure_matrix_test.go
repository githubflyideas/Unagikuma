package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The rules every channel kind must keep when a delivery does not work.
// They run over every kind the product lists, so a channel added later is
// held to them without anyone remembering to:
//
//   - a refusal or an error is never reported as delivered;
//   - a wrong token or a refused message is permanent, a busy or broken
//     service is not, and a rate limit carries its wait;
//   - a service that cannot be reached is not permanent;
//   - the credentials never show in the error or the reply kept.

// matrixChannel fills a kind's options with values that pass validation.
func matrixChannel(t *testing.T, ki KindInfo) (Channel, []string) {
	t.Helper()
	kind, preset := ki.Kind, ""
	if p, ok := strings.CutPrefix(kind, "webhook:"); ok {
		kind, preset = "webhook", p
	}
	o := map[string]string{}
	if preset != "" {
		o["preset"] = preset
	}
	var secrets []string
	for _, f := range ki.Fields {
		switch {
		case f.Type == "select" && len(f.Options) > 0:
			o[f.Key] = f.Options[len(f.Options)-1]
		case f.Type == "email-list":
			o[f.Key] = "ops@example.com"
		case f.Key == "from" && isMailAPIKind(kind):
			o[f.Key] = "mon@example.com"
		case f.Key == "to":
			o[f.Key] = "+8613800000000"
		case f.Type == "url" || f.Key == "url":
			o[f.Key] = "https://svc.example.com/hook/" + strings.ReplaceAll(ki.Kind, ":", "-")
		case f.Required:
			v := "v-" + f.Key
			if isSecretField(kind, f.Key) {
				v = "SECRET-" + f.Key + "-9f3a"
				secrets = append(secrets, v)
			}
			o[f.Key] = v
		}
	}
	return Channel{Name: ki.Kind, Kind: kind, Opts: o}, secrets
}

func matrixKinds() []KindInfo {
	var out []KindInfo
	for _, k := range Kinds() {
		switch k.Kind {
		case "log", "group", "email":
			continue
		}
		out = append(out, k)
	}
	return out
}

func TestEveryKindFailsTheWayItShould(t *testing.T) {
	kinds := matrixKinds()
	if len(kinds) < 100 {
		t.Fatalf("only %d kinds listed", len(kinds))
	}
	cases := []struct {
		name   string
		status int
		header map[string]string
		reply  string
		perm   bool
		wait   time.Duration
	}{
		{"500", 500, nil, `<html>oops</html>`, false, 0},
		{"502", 502, nil, `bad gateway`, false, 0},
		{"503", 503, nil, `{"error":"busy"}`, false, 0},
		{"429 with Retry-After", 429, map[string]string{"Retry-After": "5"}, `slow down`, false, 5 * time.Second},
		{"401", 401, nil, `{"message":"unauthorized"}`, true, 0},
		{"403", 403, nil, `forbidden`, true, 0},
		{"404", 404, nil, `not found`, true, 0},
		{"400", 400, nil, `{"message":"bad request"}`, true, 0},
		{"302 to a login page", 302, map[string]string{"Location": "https://login.example.com/"}, ``, false, 0},
	}
	for _, ki := range kinds {
		ch, _ := matrixChannel(t, ki)
		if err := ValidateChannel(ch.Kind, ch.Opts); err != nil {
			t.Errorf("%s: cannot build a test channel: %v", ki.Kind, err)
			continue
		}
		for _, c := range cases {
			s := newStandIn(t)
			s.status, s.reply, s.header = c.status, c.reply, c.header
			a := s.sender().Send(context.Background(), ch, aProblem("en"))
			if len(s.reqs) == 0 {
				t.Errorf("%s: no request was made", ki.Kind)
				break
			}
			if a.OK {
				t.Errorf("%s: HTTP %s reported as delivered", ki.Kind, c.name)
				continue
			}
			if c.status == 302 {
				continue // how a redirect is classified is the service's; it must not be OK
			}
			if a.Permanent != c.perm {
				t.Errorf("%s: HTTP %s permanent=%v, want %v (%q)", ki.Kind, c.name, a.Permanent, c.perm, a.Error)
			}
			if a.RetryAfter != c.wait {
				t.Errorf("%s: HTTP %s wait=%s, want %s", ki.Kind, c.name, a.RetryAfter, c.wait)
			}
			if a.Error == "" {
				t.Errorf("%s: HTTP %s failed without saying why", ki.Kind, c.name)
			}
		}
	}
}

// A service that is down, or too slow, is not the channel's fault: try again.
func TestEveryKindNotReachedIsNotPermanent(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close() // nothing listens any more
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	for _, ki := range matrixKinds() {
		t.Run(ki.Kind, func(t *testing.T) {
			t.Parallel()
			ch, _ := matrixChannel(t, ki)
			for name, base := range map[string]string{"refused": down.URL, "timeout": slow.URL} {
				cl := &http.Client{Transport: toStandIn{mustURL(t, base)}, CheckRedirect: noRedirect, Timeout: 200 * time.Millisecond}
				a := (&Sender{Client: cl}).Send(context.Background(), ch, aProblem("en"))
				if a.OK || a.Permanent || a.Error == "" {
					t.Errorf("%s: ok=%v permanent=%v error=%q", name, a.OK, a.Permanent, a.Error)
				}
			}
		})
	}
}

// A reply that says nothing, is not JSON, or carries the service's own
// failure code is not "delivered". Nor is a JSON reply without the field the
// service's documentation puts in every success, unless the rule says that
// some versions leave it out.
func TestEveryPresetWithASuccessRuleReadsItsReply(t *testing.T) {
	for _, ki := range matrixKinds() {
		name, ok := strings.CutPrefix(ki.Kind, "webhook:")
		if !ok || presets[name].Success.none() {
			continue
		}
		r := presets[name].Success
		ch, _ := matrixChannel(t, ki)
		replies := []string{" ", "not json"}
		if r.Status != 0 {
			replies = nil
		}
		if r.Field != "" && !r.Optional {
			replies = append(replies, `{"unrelated":1}`)
		}
		if r.Field != "" && r.Equals != "*" {
			var v any = "failed-" + r.Equals
			parts := strings.Split(r.Field, ".")
			for i := len(parts) - 1; i >= 0; i-- {
				if parts[i] == "*" {
					v = []any{v}
				} else {
					v = map[string]any{parts[i]: v}
				}
			}
			wrong, _ := json.Marshal(v)
			replies = append(replies, string(wrong))
		}
		for _, reply := range replies {
			s := newStandIn(t)
			s.reply = reply
			a := s.sender().Send(context.Background(), ch, aProblem("en"))
			if a.OK {
				t.Errorf("%s: reply %q reported as delivered", ki.Kind, reply)
			}
		}
	}
}

// What a service echoes back may hold the credentials it was sent.
func TestEveryKindKeepsCredentialsOutOfErrors(t *testing.T) {
	for _, ki := range matrixKinds() {
		ch, secrets := matrixChannel(t, ki)
		if len(secrets) == 0 {
			continue
		}
		echo := `{"message":"bad ` + strings.Join(secrets, " ") + `","error":"` + strings.Join(secrets, " ") + `"}`
		for _, status := range []int{400, 401, 500} {
			s := newStandIn(t)
			s.status, s.reply = status, echo
			a := s.sender().Send(context.Background(), ch, aProblem("en"))
			for _, sec := range secrets {
				if strings.Contains(a.Error, sec) || strings.Contains(a.Response, sec) {
					t.Errorf("%s HTTP %d: credential %q shows in error=%q response=%q", ki.Kind, status, sec, a.Error, a.Response)
				}
			}
		}
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
