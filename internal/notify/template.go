package notify

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/url"
	"strings"
	"text/template"
	"time"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/observation"
)

// monitorKinds are the messages about one monitor. template= rewrites
// these; summaries, reports and system notices keep their own text.
var monitorKinds = map[string]bool{"PROBLEM": true, "REPEAT": true, "REOPEN": true, "ESCALATE": true, "RECOVERY": true}

// messageData exposes the message (capitalised names) and the channel's
// options (lower case, dashes kept: use index for those) to templates.
// Title and Body are the built-in text, so a template can add to it.
func messageData(m *Message, o map[string]string) map[string]any {
	title, body := Render(m)
	reason := ""
	if m.Reason != "" {
		reason = i18n.T(m.Lang, "reason."+m.Reason)
	}
	started := ""
	if !m.Time.IsZero() {
		started = m.Time.Add(-m.Duration).Format("2006-01-02 15:04:05")
	}
	obsText := ""
	if m.Observations != nil {
		obsText = ObservationText(m.Lang, m.Observations, m.Site)
	}
	d := map[string]any{
		"Title": title, "Body": body, "Text": strings.TrimRight(title+"\n"+body, "\n"), "Kind": m.Kind, "Priority": m.Priority,
		"Monitor": m.Monitor, "Name": m.Title, "Type": m.Type, "Target": m.Target, "Depth": m.Depth,
		"Status": m.Status, "Reason": m.Reason, "Detail": sanitize(m.Detail, detailCap),
		"Count": m.Count, "Max": m.Max, "IncidentID": m.IncidentID, "GlobalIncidentID": m.GlobalIncidentID, "Duration": m.Duration, "DetailURL": m.DetailURL,
		"Tags": m.Tags, "Time": m.Time, "Delayed": m.Delayed, "DryRun": m.DryRun,
		"Instance": m.Instance, "Site": m.Site, "DeliveryID": m.DeliveryID, "Class": m.Class, "Lang": m.Lang,
		// The same values in words, in the message language.
		"StatusText": statusText(m), "KindText": i18n.T(m.Lang, "msg.kind."+m.Kind), "ReasonText": reason,
		"DurationText": i18n.Duration(m.Duration, m.Lang), "Started": started, "Icon": kindIcon(m),
		"Observations": m.Observations, "ObservationsText": obsText, "GroupText": "",
	}
	if m.Group != nil {
		d["Monitor"], d["GroupText"] = m.Target, GroupList(m)
	}
	// Uptime Kuma's names, for templates pasted from Kuma.
	for k, v := range kumaData(m, d["Text"].(string)) {
		d[k] = v
	}
	for k, v := range o {
		if _, taken := d[k]; !taken {
			d[k] = v
		}
	}
	return d
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// templateData is messageData with the channel's own text (template=)
// as Title, Body and Text. With escapeJSON, string values are escaped for
// use inside JSON string literals; {{raw .X}} undoes it.
func templateData(m *Message, o map[string]string, escapeJSON bool) map[string]any {
	d := messageData(m, o)
	title, body := textOf(o, m)
	d["Title"], d["Body"], d["Text"] = title, body, strings.TrimRight(title+"\n"+body, "\n")
	if escapeJSON {
		escapeForJSON(d)
	}
	return d
}

// escapeForJSON escapes every string for use inside a JSON string literal.
func escapeForJSON(d map[string]any) {
	for k, v := range d {
		switch x := v.(type) {
		case string:
			d[k] = jsonEscape(x)
		case []string:
			// {{.Tags}} prints the list; each value is escaped all the same.
			esc := make([]string, len(x))
			for i, v := range x {
				esc[i] = jsonEscape(v)
			}
			d[k] = esc
		case map[string]any:
			escapeForJSON(x)
		case kumaObject: // Kuma's monitorJSON and heartbeatJSON
			raw := x.String()
			escapeForJSON(map[string]any(x))
			x[kumaRaw] = raw
		}
	}
}

// templateDataForm is templateData with every string value URL-query
// escaped, for a body template sent as application/x-www-form-urlencoded:
// a substituted value is one field's value, so an & or = inside it must
// not split fields. {{raw .X}} undoes the escaping (see renderTemplateForm).
func templateDataForm(m *Message, o map[string]string) map[string]any {
	d := templateData(m, o, false)
	escapeForForm(d)
	return d
}

// escapeForForm URL-query-escapes every string, the form counterpart of
// escapeForJSON.
func escapeForForm(d map[string]any) {
	for k, v := range d {
		switch x := v.(type) {
		case string:
			d[k] = url.QueryEscape(x)
		case []string:
			esc := make([]string, len(x))
			for i, v := range x {
				esc[i] = url.QueryEscape(v)
			}
			d[k] = esc
		case map[string]any:
			escapeForForm(x)
		case kumaObject: // Kuma's monitorJSON and heartbeatJSON
			raw := x.String()
			escapeForForm(map[string]any(x))
			x[kumaRaw] = raw
		}
	}
}

// textOf is the title and body a channel sends for m: the built-in text,
// or what the channel's template= makes of a message about a monitor.
// The first line of a template's result is the title. A template that
// fails or renders nothing never costs the alert: the built-in text goes
// out instead.
func textOf(o map[string]string, m *Message) (title, body string) {
	title, body = channelText(o, m)
	// prefix= puts a fixed mark such as "[Beijing host1]" in front, so a
	// text message says which site sent it.
	if p := strings.TrimSpace(o["prefix"]); p != "" {
		title = p + " " + title
	}
	return title, body
}

func channelText(o map[string]string, m *Message) (title, body string) {
	title, body = Render(m)
	tpl := templateLines(o["template"])
	if tpl == "" {
		return title, body
	}
	switch {
	case monitorKinds[m.Kind]:
		if out, err := renderTemplate(tpl, messageData(m, o)); err == nil && strings.TrimSpace(out) != "" {
			title, body, _ = strings.Cut(strings.TrimSpace(out), "\n")
			// Every alert names every site's state, template or not:
			// a template that never mentions the observations still
			// carries the line, once.
			if m.Observations != nil && len(m.Observations.Rows) > 1 {
				obs := ObservationText(m.Lang, m.Observations, m.Site)
				if obs != "" && !strings.Contains(out, obs) {
					body = strings.TrimSpace(body + "\n" + i18n.T(m.Lang, "msg.observations", "table", obs))
				}
			}
			if m.Group != nil {
				// Nor does a template lose the services it stands for.
				if list := GroupList(m); !strings.Contains(out, list) {
					body = strings.TrimSpace(body + "\n" + list)
				}
			}
			return sanitize(title, 300), sanitize(body, 8000)
		}
	case m.Kind == "TEST":
		// A test shows what an alert through this channel will look like.
		if out, err := renderTemplate(tpl, messageData(sampleMessage(m), o)); err == nil && strings.TrimSpace(out) != "" {
			return title, sanitize(strings.TrimSpace(out), 8000)
		}
	}
	return title, body
}

// observationsLine is the "every site's state" line an alert carries in
// a cluster, or "" on a single machine.
func observationsLine(m *Message) string {
	if m.Observations == nil || len(m.Observations.Rows) < 2 {
		return ""
	}
	obs := ObservationText(m.Lang, m.Observations, m.Site)
	if obs == "" {
		return ""
	}
	return i18n.T(m.Lang, "msg.observations", "table", obs)
}

// templateLines turns the two characters \n into a line break, outside
// {{ }}: a configuration value is one line, a message has several.
func templateLines(src string) string {
	if !strings.Contains(src, `\n`) {
		return src
	}
	var b strings.Builder
	inAction := false
	for i := 0; i < len(src); i++ {
		switch {
		case strings.HasPrefix(src[i:], "{{"):
			inAction = true
		case strings.HasPrefix(src[i:], "}}"):
			inAction = false
		case !inAction && strings.HasPrefix(src[i:], `\n`):
			b.WriteByte('\n')
			i++
			continue
		}
		b.WriteByte(src[i])
	}
	return b.String()
}

// sampleMessage is a made-up problem used to try templates: when a
// channel is saved and when it is tested.
func sampleMessage(m *Message) *Message {
	s := Message{Kind: "PROBLEM", Priority: "high", Monitor: "example", Title: "Example service", Type: "HTTP",
		Target: "https://example.com/health", Depth: "L3", Status: "critical", Reason: "http_status", Detail: "HTTP 503, expected 200-399",
		Count: 1, Max: 3, IncidentID: 1, GlobalIncidentID: "example", Duration: 90 * time.Second, DetailURL: "https://monitor.example.com/#/monitors/example",
		Tags: []string{"env:prod"}, Time: time.Now(), Instance: "unagikuma", DeliveryID: "0123456789abcdef", Lang: "en", Class: "business",
		Observations: &observation.Snapshot{Rows: []observation.Row{
			{NodeID: "chiba", Status: "up"}, {NodeID: "osa", Status: "down"}, {NodeID: "unagikuma", Status: "up"},
		}}}
	if m != nil {
		s.Lang, s.Instance, s.Site, s.Brand, s.Time = firstOf(m.Lang, "en"), firstOf(m.Instance, s.Instance), m.Site, m.Brand, m.Time
		if s.Time.IsZero() {
			s.Time = time.Now()
		}
	}
	return &s
}

// slackText escapes the characters Slack reads as control sequences
// (<!channel>, <@user>, <url|label>).
var slackText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// feishuText keeps a value from writing Feishu's <at> tag: the tag opens
// with "<", which becomes a full-width one.
var feishuText = strings.NewReplacer("<", "＜")

// spelling is how a body writes a value: as it is in plain text, escaped
// in a JSON string or in a field of a form. A template is given its values
// already escaped, so that {{.Title}} alone is right.
type spelling struct {
	escape   func(string) string
	unescape func(string) (string, error)
}

var (
	plainText = spelling{func(s string) string { return s }, func(s string) (string, error) { return s, nil }}
	jsonText  = spelling{jsonEscape, func(s string) (u string, err error) {
		err = json.Unmarshal([]byte(`"`+s+`"`), &u)
		return u, err
	}}
	formText = spelling{url.QueryEscape, url.QueryUnescape}
)

// value undoes the escaping of s; ok is false for a text that is not
// escaped: one written in the template, or what {{raw}} returned.
func (sp spelling) value(s string) (v string, ok bool) {
	v, err := sp.unescape(s)
	return v, err == nil && sp.escape(v) == s
}

// on makes a function of a text work on the value and not on its
// escaping, so that it never cuts a "\n" or a "%E6" in half.
func (sp spelling) on(f func(string) string) func(string) string {
	return func(s string) string {
		if v, ok := sp.value(s); ok {
			return sp.escape(f(v))
		}
		return f(s)
	}
}

var (
	funcs     = plainText.funcs()
	jsonFuncs = jsonText.funcs()
	formFuncs = withNoOp(formText.funcs(), "urlquery")
)

func (sp spelling) funcs() template.FuncMap {
	f := template.FuncMap{
		// feishu keeps a value from pinging people in a Feishu message body.
		"feishu": func(s any) string { return sp.on(feishuText.Replace)(fmt.Sprint(s)) },
		// slack keeps a value plain text in a Slack message body.
		"slack": func(s any) string { return sp.on(slackText.Replace)(fmt.Sprint(s)) },
		// raw is the value as it is, for a place that is not escaped.
		"raw": func(s any) string {
			str := fmt.Sprint(s)
			if v, ok := sp.value(str); ok {
				return v
			}
			return str
		},
		"json": func(v any) string { return string(jsonBody(v)) },
		// idnumber turns a delivery's id into a number of 31 bits: the same
		// for a second try, another for another message (0 without one).
		"idnumber": func(id string) uint32 {
			if id == "" {
				return 0
			}
			h := fnv.New32a()
			_, _ = io.WriteString(h, id)
			return max(h.Sum32()&0x7fffffff, 1)
		},
		"urlquery":   sp.on(url.QueryEscape),
		"pathescape": sp.on(url.PathEscape),
		// serverchanURL routes a ServerChan sendkey to its generation's
		// endpoint: Turbo keys (SCT…) go to sctapi.ftqq.com, ServerChan³
		// keys (sctp<uid>t…) to <uid>.push.ft07.com, Max keys
		// (scx-<uid>-…) to <uid>.max.ft07.com. A key that claims a newer
		// generation but does not parse is an error, never a silent
		// fallback to the Turbo endpoint.
		"serverchanURL": func(key string) (string, error) {
			key = strings.TrimSpace(key)
			esc := url.PathEscape(key)
			switch {
			case strings.HasPrefix(key, "sctp"):
				rest := key[len("sctp"):]
				uid, _, ok := strings.Cut(rest, "t")
				if !ok || uid == "" || strings.Trim(uid, "0123456789") != "" {
					return "", fmt.Errorf("serverchan sendkey %q is not a valid ServerChan³ key (sctp<uid>t…)", key)
				}
				return "https://" + uid + ".push.ft07.com/send/" + esc + ".send", nil
			case strings.HasPrefix(key, "scx-"):
				uid, _, ok := strings.Cut(key[len("scx-"):], "-")
				if !ok || uid == "" {
					return "", fmt.Errorf("serverchan sendkey %q is not a valid ServerChan Max key (scx-<uid>-…)", key)
				}
				return "https://" + uid + ".max.ft07.com/" + esc + ".send", nil
			default:
				return "https://sctapi.ftqq.com/" + esc + ".send", nil
			}
		},
		// trunc is at most n signs of a text, the last one "…" when more
		// were cut; first is its first n and nothing else, for a value whose
		// signs are checked.
		"trunc": func(n int, s string) string { return sp.on(func(s string) string { return truncated(s, n) })(s) },
		"first": func(n int, s string) string {
			return sp.on(func(s string) string { return string([]rune(s)[:min(max(n, 0), utf8.RuneCountInString(s))]) })(s)
		},
		"seconds": func(d time.Duration) int { return int(d.Seconds()) },
		"rfc3339": func(t time.Time) string { return t.UTC().Format(time.RFC3339) },
		"upper":   sp.on(strings.ToUpper),
		"lower":   sp.on(strings.ToLower),
		"join": func(sep string, list []string) string {
			if _, ok := sp.value(sep); !ok {
				sep = sp.escape(sep)
			}
			return strings.Join(list, sep)
		},
		// split cuts a list such as "a, b" into its items, without the blanks.
		"split": func(sep, s string) []string {
			v, escaped := sp.value(s)
			if !escaped {
				v = s
			}
			var out []string
			for _, x := range strings.Split(v, sep) {
				if x = strings.TrimSpace(x); x == "" {
					continue
				}
				if escaped {
					x = sp.escape(x)
				}
				out = append(out, x)
			}
			return out
		},
		"b64": sp.on(func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }),
		// digits keeps the digits of an id such as a QQ group number, so it
		// can stand unquoted as a JSON number; an id without digits becomes 0.
		"digits": func(s string) string {
			var b strings.Builder
			for _, r := range s {
				if r >= '0' && r <= '9' {
					b.WriteRune(r)
				} else if b.Len() > 0 && (r == ',' || r == ' ') {
					break
				}
			}
			if b.Len() == 0 {
				return "0"
			}
			return b.String()
		},
	}
	return f
}

// withNoOp is f with a function that returns its text unchanged.
func withNoOp(f template.FuncMap, name string) template.FuncMap {
	f[name] = func(s string) string { return s }
	return f
}

// truncated is at most n signs of s, the last one "…" when more were cut.
func truncated(s string, n int) string {
	r := []rune(s)
	switch {
	case len(r) <= n:
		return s
	case n <= 0:
		return ""
	}
	return string(r[:n-1]) + "…"
}

// jsonEscape is s as it stands inside a JSON string literal.
func jsonEscape(s string) string {
	b := jsonBody(s)
	return string(b[1 : len(b)-1])
}

// renderTemplate renders a template into plain text, renderTemplateJSON and
// renderTemplateForm one whose data is escaped for the body (escapeForJSON,
// templateDataForm).
func renderTemplate(src string, data map[string]any) (string, error) {
	return renderTemplateFuncs(src, data, funcs)
}

func renderTemplateJSON(src string, data map[string]any) (string, error) {
	return renderTemplateFuncs(src, data, jsonFuncs)
}

// In a form {{urlquery .X}} does nothing: the value it would escape is
// escaped already, so templates written with an explicit urlquery (the
// preset idiom) do not escape twice.
func renderTemplateForm(src string, data map[string]any) (string, error) {
	return renderTemplateFuncs(src, data, formFuncs)
}

func renderTemplateFuncs(src string, data map[string]any, f template.FuncMap) (string, error) {
	t, err := template.New("t").Funcs(f).Option("missingkey=zero").Parse(kumaToGo(src))
	if err != nil {
		return "", fmt.Errorf("template: %v", err)
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "", fmt.Errorf("template: %v", err)
	}
	// A name the data does not have prints as "<no value>": nothing is
	// better in an alert.
	return strings.ReplaceAll(b.String(), "<no value>", ""), nil
}

// ValidateTemplate parses a body template (for configuration checks).
func ValidateTemplate(src string) error {
	_, err := template.New("t").Funcs(funcs).Parse(kumaToGo(src))
	return err
}

// checkTemplate tries a template an operator wrote on a made-up message,
// with the channel's options: it must parse, and every name it uses must
// exist. extra adds names (StatusText for SMS parameters is always there).
func checkTemplate(what, src string, o map[string]string) error {
	if src == "" || strings.Contains(src, "${") {
		return nil // references are resolved later
	}
	t, err := template.New("t").Funcs(funcs).Option("missingkey=error").Parse(kumaToGo(src))
	if err != nil {
		return fmt.Errorf("%s: %s", what, templateError(err))
	}
	var b strings.Builder
	if err := t.Execute(&b, messageData(sampleMessage(nil), o)); err != nil {
		return fmt.Errorf("%s: %s", what, templateError(err))
	}
	return nil
}

// templateError shortens text/template's error to what went wrong.
func templateError(err error) string {
	s := err.Error()
	if i := strings.Index(s, "map has no entry for key "); i >= 0 {
		return "unknown name " + strings.Trim(s[i+len("map has no entry for key "):], `"`) + " (see the list of names in the manual)"
	}
	s = strings.TrimPrefix(s, "template: ")
	if _, rest, ok := strings.Cut(s, ": "); ok && strings.HasPrefix(s, "t:") {
		s = rest
	}
	return s
}

// PreviewTemplate is what a channel with this template= sends for an
// example problem, for the form that edits it: the title and the body, or
// why the template does not work. An empty template shows the built-in
// text.
func PreviewTemplate(tpl, lang, instance string) (title, body string, err error) {
	m := sampleMessage(&Message{Lang: lang, Instance: instance})
	if strings.TrimSpace(tpl) == "" {
		title, body = Render(m)
		return title, body, nil
	}
	o := map[string]string{"template": tpl}
	if err := checkTemplate("template", templateLines(tpl), o); err != nil {
		return "", "", err
	}
	title, body = textOf(o, m)
	return title, body, nil
}
