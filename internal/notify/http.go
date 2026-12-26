package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// checkFunc decides success from the HTTP status and body (many bot APIs
// answer 200 with an error code in the body).
type checkFunc func(status int, h http.Header, body []byte) error

func status2xx(status int, h http.Header, body []byte) error {
	if status < 200 || status > 299 {
		return statusFailure(status, h, body)
	}
	return nil
}

// jsonCode fails when any of the fields is present and not equal to ok.
// kind names the service whose error codes are known (serviceCodes).
func jsonCode(kind, ok string, fields ...string) checkFunc {
	return func(status int, h http.Header, body []byte) error {
		if err := status2xx(status, h, body); err != nil {
			return err
		}
		var m map[string]any
		if json.Unmarshal(body, &m) != nil {
			return fmt.Errorf("unexpected response (not JSON)")
		}
		for _, f := range fields {
			if v, has := jsonPath(m, f); has && codeText(v) != ok {
				var msg any = replyReason(body)
				rule := serviceCodes[kind][codeText(v)]
				return &failure{msg: fmt.Sprintf("%s=%s %v", f, codeText(v), msg), permanent: rule.permanent, retryAfter: rule.wait, cause: rule.cause}
			}
		}
		return nil
	}
}

// jsonPath finds a field of a reply; "data.messages.0.status" goes into
// objects and lists.
func jsonPath(v any, path string) (any, bool) {
	for _, k := range strings.Split(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			var ok bool
			if v, ok = x[k]; !ok {
				return nil, false
			}
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			v = x[i]
		default:
			return nil, false
		}
	}
	return v, true
}

// codeText prints a JSON number the way the service wrote it (300005, not
// 300005.0 or 3.00005e+05).
func codeText(v any) string {
	if f, ok := v.(float64); ok && f == float64(int64(f)) {
		return strconv.FormatInt(int64(f), 10)
	}
	return fmt.Sprint(v)
}

func (s *Sender) newRequest(ctx context.Context, method, rawURL, contentType string, body []byte, m *Message) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("invalid URL")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	ua := "unagikuma"
	if s.Instance != "" {
		ua += "/" + s.Instance
	}
	req.Header.Set("User-Agent", ua)
	if m.DeliveryID != "" {
		req.Header.Set("X-Unagikuma-Delivery-Id", m.DeliveryID)
	}
	return req, nil
}

// jsonBody is v in JSON. "&", "<" and ">" stay as they are: spelled \u0026
// they take six bytes each of a request whose size the service limits.
func jsonBody(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

var slackEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

const ctJSON = "application/json; charset=utf-8"

func (s *Sender) build(ctx context.Context, ch Channel, m *Message) (*http.Request, checkFunc, error) {
	o := ch.Opts
	whole := func(m *Message) string {
		title, body := textOf(o, m)
		text := strings.TrimRight(title+"\n"+body, "\n")
		if ch.Kind == "feishu" {
			// Feishu reads <at user_id="all"></at> in text; the text carries
			// what monitored services answer, so a "<" in it becomes a
			// full-width one and only the channel's own at= writes the tag.
			text = feishuText.Replace(text)
		}
		return text
	}
	at := mentions(o["at"], m)
	tags := ""
	if ch.Kind == "feishu" {
		for _, id := range at {
			// The words inside the tag are shown when the id is unknown.
			tags += map[bool]string{true: `<at user_id="all"></at>`, false: `<at user_id="` + id + `"></at>`}[id == "all"]
		}
	}
	most := textLimits[ch.Kind]
	if most.bytes > 0 {
		// They are what the message is for, so the text makes room for them.
		most.bytes = max(most.bytes-most.size(tags), most.bytes/2)
	}
	m = shorter(m, func(m *Message) bool { return most.fits(whole(m)) })
	full := fit(whole(m), most, m.Lang)
	switch ch.Kind {
	case "feishu":
		full += tags
		payload := map[string]any{"msg_type": "text", "content": map[string]string{"text": full}}
		if sec := o["secret"]; sec != "" {
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			payload["timestamp"], payload["sign"] = ts, feishuSign(ts, sec)
		}
		req, err := s.newRequest(ctx, http.MethodPost, o["url"], ctJSON, jsonBody(payload), m)
		return req, jsonCode("feishu", "0", "code", "StatusCode"), err
	case "dingtalk":
		u := o["url"]
		if sec := o["secret"]; sec != "" {
			ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
			sep := "&"
			if !strings.Contains(u, "?") {
				sep = "?"
			}
			u += sep + "timestamp=" + ts + "&sign=" + url.QueryEscape(dingtalkSign(ts, sec))
		}
		payload := map[string]any{"msgtype": "text", "text": map[string]string{"content": full}}
		if len(at) > 0 {
			if at[0] == "all" {
				payload["at"] = map[string]any{"isAtAll": true}
			} else {
				payload["at"] = map[string]any{"atMobiles": at}
			}
		}
		req, err := s.newRequest(ctx, http.MethodPost, u, ctJSON, jsonBody(payload), m)
		return req, jsonCode("dingtalk", "0", "errcode"), err
	case "wecom":
		text := map[string]any{"content": full}
		if len(at) > 0 {
			list := at
			if at[0] == "all" {
				list = []string{"@all"}
			}
			text["mentioned_mobile_list"] = list
		}
		req, err := s.newRequest(ctx, http.MethodPost, o["url"], ctJSON, jsonBody(map[string]any{"msgtype": "text", "text": text}), m)
		return req, jsonCode("wecom", "0", "errcode"), err
	case "slack":
		// Slack reads <!channel>, <@user> and <url|label> in text; the
		// text carries what monitored services answer, so it is escaped.
		req, err := s.newRequest(ctx, http.MethodPost, o["url"], ctJSON, jsonBody(map[string]string{"text": slackEscape.Replace(full)}), m)
		return req, status2xx, err
	case "discord":
		// @everyone, @here and <@id> in the text mention nobody.
		req, err := s.newRequest(ctx, http.MethodPost, o["url"], ctJSON,
			jsonBody(map[string]any{"content": full, "allowed_mentions": map[string]any{"parse": []string{}}}), m)
		return req, status2xx, err
	case "telegram":
		api := strings.TrimRight(o["api"], "/")
		if api == "" {
			api = "https://api.telegram.org"
		}
		req, err := s.newRequest(ctx, http.MethodPost, api+"/bot"+o["token"]+"/sendMessage", ctJSON,
			jsonBody(map[string]any{"chat_id": o["chat"], "text": full, "disable_web_page_preview": true}), m)
		return req, jsonCode("telegram", "true", "ok"), err
	case "webhook":
		if p := o["preset"]; p != "" {
			return s.buildPreset(ctx, presets[p], o, m)
		}
		return s.buildWebhook(ctx, o, m)
	}
	return nil, nil, fmt.Errorf("unknown channel kind %q", ch.Kind)
}

// mentions lists who at= names for this message: "all", or phone numbers
// (DingTalk, WeCom) or user ids (Feishu). Recoveries, reports and change
// notices mention nobody: they need no one's attention.
func mentions(at string, m *Message) []string {
	switch m.Kind {
	case "RECOVERY", "REPORT", "CHANGE", "STATUS":
		return nil
	}
	var out []string
	for _, x := range strings.Split(at, ",") {
		if x = strings.TrimSpace(x); strings.EqualFold(x, "all") {
			return []string{"all"}
		} else if x != "" {
			out = append(out, x)
		}
	}
	return out
}

// feishuSign: HMAC-SHA256 keyed by "timestamp\nsecret" over an empty
// message, base64 (Feishu custom bot signature).
func feishuSign(ts, secret string) string {
	h := hmac.New(sha256.New, []byte(ts+"\n"+secret))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// dingtalkSign: HMAC-SHA256 keyed by the secret over "timestamp\nsecret".
func dingtalkSign(ts, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(ts + "\n" + secret))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// buildWebhook sends the message as JSON, or renders the configured body
// template.
func (s *Sender) buildWebhook(ctx context.Context, o map[string]string, m *Message) (*http.Request, checkFunc, error) {
	method := strings.ToUpper(o["method"])
	if method == "" {
		method = http.MethodPost
	}
	ct := o["content-type"]
	if ct == "" {
		ct = "json"
	}
	var body []byte
	tpl := o["body"]
	if tpl != "" && isKumaTemplate(tpl) && !monitorKinds[m.Kind] && m.Kind != "TEST" {
		if ct == "json" {
			if out, ok := systemKumaBody(tpl, m, o); ok {
				body, tpl = []byte(out), ""
			}
		} else if ct == "text" {
			title, text := textOf(o, m)
			body, tpl = []byte(strings.TrimRight(title+"\n"+text, "\n")), ""
		}
	}
	if body != nil {
		// a message about no monitor, through a Kuma template: done above
	} else if tpl != "" {
		var out string
		var err error
		if ct == "form" {
			// Form values are escaped like JSON ones, so a value holding
			// &, = or % arrives as one field's value.
			out, err = renderTemplateForm(tpl, templateDataForm(m, o))
		} else {
			if ct == "json" {
				out, err = renderTemplateJSON(tpl, templateData(m, o, true))
			} else {
				out, err = renderTemplate(tpl, templateData(m, o, false))
			}
		}
		if err != nil {
			return nil, nil, err
		}
		body = []byte(ensureWebhookFacts(out, ct, m))
	} else {
		title, text := textOf(o, m)
		payload := map[string]any{
			"title": title, "text": text, "kind": m.Kind, "priority": m.Priority, "monitor": m.Monitor,
			"display_name": m.Title, "type": m.Type, "target": m.Target, "depth": m.Depth, "status": m.Status,
			"reason": m.Reason, "class": m.Class, "detail": sanitize(m.Detail, detailCap), "count": m.Count, "max": m.Max,
			"incident_id": m.IncidentID, "incident_global_id": m.GlobalIncidentID, "observations": m.Observations, "duration_s": int(m.Duration.Seconds()), "detail_url": m.DetailURL,
			"tags": append([]string{}, m.Tags...), "time": m.Time, "delayed_s": int(m.Delayed.Seconds()), "drill": m.DryRun,
			"instance": m.Instance, "site": m.Site, "delivery_id": m.DeliveryID,
		}
		if m.Group != nil {
			payload["group"] = m.Group
		}
		body = jsonBody(payload)
		ct = "json"
	}
	contentType := map[string]string{"json": ctJSON, "form": "application/x-www-form-urlencoded", "text": "text/plain; charset=utf-8"}[ct]
	u := o["url"]
	if strings.Contains(u, "{{") {
		// Names in the URL: a GET hook has nowhere else to put them.
		out, err := renderTemplate(u, messageData(m, o))
		if err != nil {
			return nil, nil, err
		}
		u = out
	}
	if method == http.MethodGet {
		body = nil
	}
	req, err := s.newRequest(ctx, method, u, contentType, body, m)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range o {
		if name, ok := strings.CutPrefix(k, "header."); ok {
			req.Header.Set(name, v)
		}
	}
	match := o["success-match"]
	return req, func(status int, h http.Header, b []byte) error {
		if err := status2xx(status, h, b); err != nil {
			return err
		}
		return matches(match, b)
	}, nil
}

// ensureWebhookFacts keeps two promises on a webhook with a custom body
// template: a body that never mentions the sites' states or the services a
// message stands for (no {{.Body}}, {{.Text}}, {{.ObservationsText}} or
// {{.GroupText}}) still carries them — as fields on a JSON object or form,
// as last lines on plain text. A body that already names them is left
// exactly as written.
func ensureWebhookFacts(out, ct string, m *Message) string {
	if line := observationsLine(m); line != "" && !strings.Contains(out, ObservationText(m.Lang, m.Observations, m.Site)) {
		out = addFact(out, ct, "observations", line, m.Observations)
	}
	if m.Group != nil {
		out = addFact(out, ct, "group", GroupList(m), m.Group)
	}
	return out
}

// addFact adds a fact to a body that does not hold it yet.
func addFact(out, ct, name, text string, value any) string {
	switch ct {
	case "form":
		if strings.Contains(out, url.QueryEscape(text)) {
			return out
		}
		sep := "&"
		if strings.TrimSpace(out) == "" {
			sep = ""
		}
		return out + sep + name + "_text=" + url.QueryEscape(text)
	case "text":
		if strings.Contains(out, text) {
			return out
		}
		return strings.TrimRight(out, "\n") + "\n" + text
	default: // json
		quoted, _ := json.Marshal(text)
		var obj map[string]json.RawMessage
		if strings.Contains(out, string(quoted[1:len(quoted)-1])) || json.Unmarshal([]byte(out), &obj) != nil || obj == nil {
			return out // it is there, or not a JSON object: never break the receiver's shape
		}
		if _, ok := obj[name]; ok {
			return out
		}
		obj[name], _ = json.Marshal(value)
		obj[name+"_text"] = quoted
		b, err := json.Marshal(obj)
		if err != nil {
			return out
		}
		return string(b)
	}
}

// matches checks success-match=: the answer must contain the text.
func matches(match string, body []byte) error {
	if match != "" && !strings.Contains(string(body), match) {
		return &failure{msg: fmt.Sprintf("response does not contain %q", match), cause: CauseReply}
	}
	return nil
}

// respCap bounds how much of a response is read.
const respCap = 64 << 10

func (s *Sender) do(req *http.Request, check checkFunc, a Attempt) Attempt {
	resp, err := s.client().Do(req)
	if err != nil {
		classify(&a, unreached(err))
		return a
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, respCap))
	a.Status = resp.StatusCode
	a.Response = string(body)
	if err := check(resp.StatusCode, resp.Header, body); err != nil {
		classify(&a, err)
		return a
	}
	a.OK = true
	return a
}

// isStatusText reports the bare words of an HTTP error status.
func isStatusText(s string) bool {
	for c := 400; c < 600; c++ {
		if s != "" && s == http.StatusText(c) {
			return true
		}
	}
	return false
}

func shortNetError(err error) string {
	var ue *url.Error
	if e, ok := err.(*url.Error); ok {
		ue = e
	}
	switch {
	case ue != nil && ue.Timeout():
		return "timeout"
	case ue != nil:
		if msg := ue.Err.Error(); isStatusText(msg) {
			// What Go makes of a proxy that does not open the tunnel: the
			// words of its status and nothing else.
			return "the proxy answered: " + msg
		}
		return ue.Err.Error()
	}
	return err.Error()
}
