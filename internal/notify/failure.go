package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// failure is a delivery that did not work, with what the service said
// about trying again.
type failure struct {
	msg string
	// permanent: the same request fails the same way every time (a wrong
	// token, a message the service refuses), so retrying is pointless.
	permanent bool
	// retryAfter: the service asked to wait this long (rate limit).
	retryAfter time.Duration
	// unauthorized: the access token was refused, not the account.
	unauthorized bool
	// cause is one of the Cause… words; empty when only the text tells.
	cause string
}

func (f *failure) Error() string { return f.msg }

// classify fills the attempt from a delivery error.
func classify(a *Attempt, err error) {
	a.Error = err.Error()
	var f *failure
	if errors.As(err, &f) {
		a.Permanent, a.RetryAfter, a.Cause = f.permanent, f.retryAfter, f.cause
	}
	if a.Cause == "" {
		a.Cause = causeOf(a.Status, a.Error)
	}
}

// codeRule says what one of a service's own error codes means.
type codeRule struct {
	permanent bool
	wait      time.Duration
	cause     string // when the service's words do not say it
}

var (
	permanentCode = codeRule{permanent: true}
	// The chat robots of DingTalk and WeCom take 20 messages a minute; a
	// robot that goes on sending is blocked for longer.
	minuteLimit = codeRule{wait: time.Minute, cause: CauseRate}
	badKey      = codeRule{permanent: true, cause: CauseCredentials}
	robotRule   = codeRule{permanent: true, cause: CauseSecurity}
)

// Error codes the services answer with (often under HTTP 200). Codes not
// listed are taken as temporary.
var serviceCodes = map[string]map[string]codeRule{
	"feishu": {
		"19001": badKey,        // webhook token invalid
		"19002": permanentCode, // message format
		"19021": robotRule,     // signature or timestamp
		"19022": robotRule,     // caller's IP not allowed
		"19024": robotRule,     // keyword not in the message
		"11232": {wait: 10 * time.Second, cause: CauseRate},
	},
	"dingtalk": {
		"300001": badKey, "300005": badKey, // token
		"310000": robotRule,                             // keyword, signature or IP check
		"400013": permanentCode, "40035": permanentCode, // message format
		"460101": permanentCode, // message too long
		"130101": minuteLimit,
	},
	"wecom": {
		"93000": badKey,                                                        // webhook key invalid
		"40008": permanentCode, "44004": permanentCode, "40058": permanentCode, // message format or length
		"45009": minuteLimit,
	},
	// Presets, by name.
	"apprise":    {"204": {permanent: true, cause: CauseGone}}, // no configuration under this key
	"pushplus":   {"903": badKey, "905": permanentCode, "888": {permanent: true, cause: CauseQuota}, "900": {permanent: true, cause: CauseRate}},
	"pushdeer":   {"80501": badKey},
	"spug":       {"404": {permanent: true, cause: CauseGone}},
	"wpush":      {"401": badKey},
	"wxpusher":   {"1001": badKey},
	"yzj":        {"1001013": badKey},
	"sevenio":    {"900": badKey, "902": badKey, "903": robotRule, "500": {permanent: true, cause: CauseQuota}, "501": {permanent: true, cause: CauseQuota}, "202": {permanent: true, cause: CauseRecipient}, "201": permanentCode, "305": permanentCode},
	"vonage":     {"4": badKey, "8": badKey, "2": permanentCode, "3": permanentCode, "9": {permanent: true, cause: CauseQuota}, "1": {wait: time.Second, cause: CauseRate}},
	"smsc":       {"2": badKey, "3": {permanent: true, cause: CauseQuota}, "4": {wait: time.Minute, cause: CauseSecurity}, "6": permanentCode, "7": {permanent: true, cause: CauseRecipient}, "8": {permanent: true, cause: CauseRecipient}, "9": minuteLimit},
	"smsplanet":  {"101": badKey, "201": badKey},
	"smsmanager": {"103": badKey},
	"vk":         {"5": badKey, "6": {wait: time.Second, cause: CauseRate}, "7": badKey, "900": {permanent: true, cause: CauseRecipient}, "902": {permanent: true, cause: CauseRecipient}, "901": {permanent: true, cause: CauseRecipient}, "917": {permanent: true, cause: CauseRecipient}},
	"stackfield": {"4034": {permanent: true, cause: CauseGone}},
	"signalgrid": {"400": permanentCode, "401": badKey},
	"promosms":   {"400": {permanent: true, cause: CauseRefused}},
	"whapi":      {"HTTP 404": {cause: CauseGone}}, // "Channel not found": the token's own channel
	"onebot":     {"1400": permanentCode, "1401": badKey, "1403": badKey},
	"milky":      {"-403": {cause: CauseService}, "-400": permanentCode},
}

// statusFailure classifies an HTTP status that is not a success.
func statusFailure(status int, h http.Header, body []byte) *failure {
	f := &failure{msg: fmt.Sprintf("HTTP %d", status)}
	if why := replyReason(body); why != "" {
		f.msg += ": " + why
	}
	switch status {
	case 400, 401, 403, 404, 405, 410, 413, 422:
		f.permanent = true
	case 429:
		f.retryAfter = retryAfter(h, body)
	}
	f.cause = causeOf(status, f.msg)
	return f
}

// retryAfter reads how long a rate-limited service asks to wait: the
// Retry-After header (seconds or a date), or the field Telegram and
// Discord put in the body.
func retryAfter(h http.Header, body []byte) time.Duration {
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
			return time.Duration(n * float64(time.Second))
		}
		if t, err := http.ParseTime(v); err == nil {
			if d := time.Until(t); d > 0 {
				return d
			}
		}
	}
	var j struct {
		RetryAfter float64 `json:"retry_after"`
		Parameters struct {
			RetryAfter float64 `json:"retry_after"`
		} `json:"parameters"`
	}
	if json.Unmarshal(body, &j) == nil {
		if n := max(j.RetryAfter, j.Parameters.RetryAfter); n > 0 {
			return time.Duration(n * float64(time.Second))
		}
	}
	return 0
}

// reasonKeys are where services put their words, the plainest first.
var reasonKeys = []string{"description", "message", "errmsg", "errorMsg", "error_msg", "error-text", "error_text", "error_string", "ErrorText", "error_message",
	"msg", "detail", "details", "error", "errors", "err", "messages", "title", "text", "Message", "response_msg", "resultMessage", "wording", "reason", "info"}

// replyReason is the service's own words for a refusal: from the usual
// fields of a JSON reply, the nearest to its top first, or a short plain
// one.
func replyReason(body []byte) string {
	short := func(s string) string { return sanitize(strings.Join(strings.Fields(s), " "), 160) }
	var v any
	if json.Unmarshal(body, &v) == nil {
		if _, isNumber := v.(float64); !isNumber {
			level := []any{v}
			for depth := 0; depth < 5 && len(level) > 0; depth++ {
				var next []any
				for _, x := range level {
					switch x := x.(type) {
					case map[string]any:
						for _, k := range reasonKeys {
							if s, ok := x[k].(string); ok && strings.TrimSpace(s) != "" {
								return short(s)
							}
						}
						for _, k := range sortedKeys(x) {
							next = append(next, x[k])
						}
					case []any:
						for i, e := range x {
							if s, ok := e.(string); ok && i == 0 && depth > 0 {
								return short(s)
							}
							if i < 3 {
								next = append(next, e)
							}
						}
					}
				}
				level = next
			}
			return ""
		}
	}
	s := string(body)
	if strings.HasPrefix(strings.TrimSpace(s), "<") {
		// An error page says nothing useful; a line in markup does.
		if strings.Contains(strings.ToLower(s[:min(len(s), 200)]), "<!doctype") || strings.Contains(strings.ToLower(s[:min(len(s), 200)]), "<html") {
			return ""
		}
		s = markupRe.ReplaceAllString(s, " ")
		if len(s) > 400 {
			return ""
		}
	}
	return short(markupRe.ReplaceAllString(s, " "))
}

var markupRe = regexp.MustCompile(`<[^<>]{1,200}>`)

// sortedKeys puts what names an error first.
func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := strings.HasPrefix(out[i], "error"), strings.HasPrefix(out[j], "error"); a != b {
			return a
		}
		return out[i] < out[j]
	})
	return out
}
