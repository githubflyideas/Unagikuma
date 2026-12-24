package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// successRule says how a service's answer reads when it took the message.
// Many answer 200 to everything and put the refusal in the body; a rule
// that only looked for a wrong value would call an answer it does not
// understand a success, so what a rule names must be there.
type successRule struct {
	// Status is the only status that means success (0: any 2xx).
	Status int `json:"status,omitempty"`
	// Field is a field of the JSON answer, "messages.*.status" for each
	// item of a list; Equals is what it says: "a|b" is either, "*"
	// anything but empty. With a list, one item is enough: the message
	// reached someone.
	Field  string `json:"field,omitempty"`
	Equals string `json:"equals,omitempty"`
	// Optional: some versions of the service leave the field out.
	Optional bool `json:"optional,omitempty"`
	// Absent is a field that is there, and not empty, only in a refusal.
	Absent string `json:"absent,omitempty"`
	// Text is how a plain-text answer begins.
	Text string `json:"text,omitempty"`
	// Code is where a refusal's code is, if not in Field.
	Code string `json:"code,omitempty"`
}

func (r successRule) none() bool {
	return r.Status == 0 && r.Field == "" && r.Absent == "" && r.Text == ""
}

// check reads an answer by the rule. Without a rule an answer that says
// itself that it failed is believed (strict); one that says nothing about
// it is as good as its status.
func (r successRule) check(kind string, strict bool, match string) checkFunc {
	return func(status int, h http.Header, body []byte) error {
		if err := status2xx(status, h, body); err != nil {
			// What the status alone means at this service.
			var f *failure
			if rule, ok := serviceCodes[kind]["HTTP "+strconv.Itoa(status)]; ok && errors.As(err, &f) {
				f.cause = rule.cause
			}
			return err
		}
		if err := r.read(kind, strict, status, body); err != nil {
			return err
		}
		return matches(match, body)
	}
}

func (r successRule) read(kind string, strict bool, status int, body []byte) error {
	if r.Status != 0 && status != r.Status {
		return refused(kind, "HTTP ", strconv.Itoa(status), body)
	}
	text := strings.TrimSpace(string(body))
	if r.Text != "" && !strings.HasPrefix(text, r.Text) {
		return refused(kind, "", "", body)
	}
	var v any
	isJSON := json.Unmarshal(body, &v) == nil
	if r.none() {
		if m, ok := v.(map[string]any); ok && strict && saysFailed(m) {
			return refused(kind, "", "", body)
		}
		return nil
	}
	if r.Field == "" && r.Absent == "" {
		return nil
	}
	if !isJSON {
		return &failure{msg: withReason("unexpected response (not JSON)", body), cause: CauseReply}
	}
	// Some answer the bare code instead of the object they document.
	switch v.(type) {
	case float64, string:
		if r.Field != "" && r.equal(codeText(v)) {
			return nil
		}
		return refused(kind, r.Field+"=", codeText(v), nil)
	}
	name, code := "", ""
	if r.Code != "" {
		if c, ok := jsonPath(v, r.Code); ok {
			name, code = r.Code+"=", codeText(c)
		}
	}
	if r.Absent != "" {
		if x, ok := jsonPath(v, r.Absent); ok && !isEmpty(x) {
			return refused(kind, name, code, body)
		}
	}
	if r.Field == "" {
		return nil
	}
	found := jsonAll(v, strings.Split(r.Field, "."))
	for _, x := range found {
		if r.equal(codeText(x)) {
			return nil
		}
	}
	if len(found) == 0 && r.Optional {
		return nil
	}
	if len(found) > 0 && code == "" {
		name, code = r.Field+"=", codeText(found[0])
	}
	if len(found) == 0 && code == "" && replyReason(body) == "" {
		return &failure{msg: "the answer does not say that the message was accepted (no " + r.Field + ")", cause: CauseReply}
	}
	return refused(kind, name, code, body)
}

func (r successRule) equal(v string) bool {
	if r.Equals == "*" {
		return v != "" && v != "<nil>"
	}
	return slices.Contains(strings.Split(r.Equals, "|"), v)
}

// refused is the failure of a message the service answered with a 2xx
// status and a refusal: its code (written after the name it goes by)
// decides where it is known, its words otherwise.
func refused(kind, name, code string, body []byte) *failure {
	rule, known := serviceCodes[kind][code]
	why := replyReason(body)
	f := &failure{permanent: rule.permanent, retryAfter: rule.wait, cause: rule.cause}
	switch {
	case code != "":
		f.msg = strings.TrimSpace(name + sanitize(code, 40) + " " + why)
	case why != "":
		f.msg = "refused: " + why
	default:
		f.msg = "the service answered that the message was not accepted"
	}
	if f.cause == "" {
		f.cause = causeOf(0, code+" "+why)
	}
	if !known {
		// What a second try cannot change.
		switch f.cause {
		case CauseCredentials, CauseGone, CauseSecurity, CauseQuota:
			f.permanent = true
		}
	}
	return f
}

func withReason(msg string, body []byte) string {
	if why := replyReason(body); why != "" {
		return msg + ": " + why
	}
	return msg
}

// saysFailed reports an answer that says in so many words that it is a
// refusal, whatever the service.
func saysFailed(m map[string]any) bool {
	for _, k := range []string{"success", "ok"} {
		if b, ok := m[k].(bool); ok && !b {
			return true
		}
	}
	for _, k := range []string{"error", "errors"} {
		if x, ok := m[k]; ok && !isEmpty(x) {
			return true
		}
	}
	if s, ok := m["status"].(string); ok {
		switch strings.ToLower(s) {
		case "error", "fail", "failed", "failure":
			return true
		}
	}
	return false
}

// isEmpty reports a value services put where there is nothing to say.
func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case float64:
		return x == 0
	case string:
		return x == "" || x == "0" || strings.EqualFold(x, "none") || strings.EqualFold(x, "null")
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// jsonAll finds the values at a path in which * stands for every item of a
// list (the first hundred).
func jsonAll(v any, path []string) []any {
	if len(path) == 0 {
		return []any{v}
	}
	if path[0] != "*" {
		x, ok := jsonPath(v, path[0])
		if !ok {
			return nil
		}
		return jsonAll(x, path[1:])
	}
	var out []any
	if l, ok := v.([]any); ok {
		for _, x := range l[:min(len(l), 100)] {
			out = append(out, jsonAll(x, path[1:])...)
		}
	}
	return out
}

// maxRecipients bounds the requests one message causes on a channel whose
// service takes one recipient per request.
const maxRecipients = 50

// recipientsOf splits a list of recipients.
func recipientsOf(v string) []string {
	var out []string
	for _, r := range strings.Split(v, ",") {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// checkRecipients refuses a list a preset cannot send to.
func (p *Preset) checkRecipients(opts map[string]string) error {
	if p.Each == "" {
		return nil
	}
	n := len(recipientsOf(opts[p.Each]))
	if p.One && n > 1 {
		return oneRecipientError{p.Each}
	}
	if n > maxRecipients {
		return fmt.Errorf("%s has %d recipients, at most %d", p.Each, n, maxRecipients)
	}
	return nil
}
