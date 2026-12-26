package notify

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"
)

// Preset is a webhook template for a popular service: a form, a request
// template and a success rule — no code per service.
type Preset struct {
	Name        string            `json:"name"`
	Label       string            `json:"label"`
	Group       string            `json:"group"` // menu section in the channel form
	Docs        string            `json:"docs"`  // the service's API documentation
	Fields      []Field           `json:"fields"`
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
	Body        string            `json:"body"`
	ContentType string            `json:"content_type"` // json | form | text
	Success     successRule       `json:"success"`
	// Each names the field that holds the recipients, for a service that
	// takes one per request: a list is sent as one request each.
	Each string `json:"each"`
	// AcceptsAny: the service answers success to a key or address that does
	// not exist, so a test that passes proves nothing about it.
	AcceptsAny bool `json:"accepts_any"`
	// One: the service's key belongs to a single recipient, so a list
	// cannot work and is refused.
	One bool `json:"one"`
	// Limits are the longest title, body and whole text the service
	// takes, in characters or in bytes, as the service counts them. Left
	// out where its documentation names none; it then gets a cautious one
	// (see withLimits). A body of several megabytes is written out.
	Limits struct {
		Title     int `json:"title"`
		Body      int `json:"body"`
		BodyBytes int `json:"body_bytes"`
		Text      int `json:"text"`
		TextBytes int `json:"text_bytes"`
	} `json:"limits"`
}

// fitted is the message data with the texts shortened to the service's
// limits.
func (p *Preset) fitted(m *Message, o map[string]string, escapeJSON bool) map[string]any {
	l := p.Limits
	in := ""
	if p.ContentType == "json" {
		in = "json"
	} else if p.Body == "" {
		in = "query"
	}
	inBody, inText := limit{chars: l.Body, bytes: l.BodyBytes, in: in}, limit{chars: l.Text, bytes: l.TextBytes, in: in}
	m = shorter(m, func(m *Message) bool {
		d := templateData(m, o, false)
		return inBody.fits(d["Body"].(string)) && inText.fits(d["Text"].(string))
	})
	d := templateData(m, o, false)
	title, body := cut(d["Title"].(string), limit{signs: l.Title}), fit(d["Body"].(string), inBody, m.Lang)
	d["Title"], d["Body"] = title, body
	d["Text"] = fit(strings.TrimRight(title+"\n"+body, "\n"), inText, m.Lang)
	if escapeJSON {
		escapeForJSON(d)
	}
	return d
}

// sends reports whether a value of the message (Title, Body, Text) is in
// the request.
func (p *Preset) sends(value string) bool {
	for _, src := range append(values(p.Headers), p.URL, p.Body) {
		for rest := src; ; {
			_, after, ok := strings.Cut(rest, "."+value)
			if !ok {
				break
			}
			if after == "" || !unicode.IsLetter(rune(after[0])) {
				return true
			}
			rest = after
		}
	}
	return false
}

// longest is how long the text of a message is at most: the body, or the
// title for a service that is sent nothing else.
func (p *Preset) longest() (chars, bytes int) {
	l := p.Limits
	switch {
	case p.sends("Text"):
		return l.Text, l.TextBytes
	case p.sends("Body"):
		return l.Body, l.BodyBytes
	}
	return l.Title, 0
}

// withLimits gives the texts that p sends and that its service names no
// limit for a cautious one: a long alert that is cut arrives, one that is
// refused does not. Mail has none that an alert could reach.
func (p *Preset) withLimits() {
	if p.Group == "email" {
		return
	}
	l := &p.Limits
	if p.sends("Title") && l.Title == 0 {
		l.Title = undocumentedTitle
	}
	if p.sends("Body") && l.Body+l.BodyBytes == 0 {
		l.Body = undocumentedText
	}
	if p.sends("Text") && l.Text+l.TextBytes == 0 {
		l.Text = undocumentedText
	}
}

//go:embed presets.json
var presetsJSON []byte

var presets = map[string]*Preset{}

// loadErr is the first problem found in the embedded presets; the program
// refuses to start with it (see LoadError) and the tests check it.
var loadErr error

// LoadError reports whether the embedded channel presets are broken.
func LoadError() error { return loadErr }

func init() {
	var list []*Preset
	if err := json.Unmarshal(presetsJSON, &list); err != nil {
		loadErr = fmt.Errorf("notify: presets.json: %w", err)
		return
	}
presetLoop:
	for _, p := range list {
		for _, src := range append([]string{p.URL, p.Body}, values(p.Headers)...) {
			if err := ValidateTemplate(src); err != nil {
				if loadErr == nil {
					loadErr = fmt.Errorf("notify: preset %s: %w", p.Name, err)
				}
				continue presetLoop
			}
		}
		// Text messages carry a site mark in front when one is set.
		if p.Group == "sms" || p.Group == "whatsapp" {
			p.Fields = append(p.Fields, prefixField)
		}
		p.withLimits()
		presets[p.Name] = p
	}
}

func values(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func (s *Sender) buildPreset(ctx context.Context, p *Preset, opts map[string]string, m *Message) (*http.Request, checkFunc, error) {
	o := map[string]string{}
	for _, f := range p.Fields {
		if f.Default != "" {
			o[f.Key] = f.Default
		}
	}
	for k, v := range opts {
		o[k] = v
	}
	for _, f := range p.Fields {
		if f.Type == "url" && o[f.Key] != "" {
			o[f.Key] = strings.TrimRight(o[f.Key], "/")
		}
	}
	// "a, b" is written with a blank by many; it is no part of a number.
	if strings.Contains(o["to"], ",") {
		o["to"] = strings.Join(recipientsOf(o["to"]), ",")
	}
	// A preset whose body carries only the title (the SMS services)
	// would drop the other sites' states: name them in the title, so a
	// cluster alert still says who sees what. Presets carrying the body
	// or text already include the line.
	titleWithSites := ""
	if line := observationsLine(m); line != "" && !p.sends("Body") && !p.sends("Text") && !strings.Contains(p.Body, "Observations") {
		suffix := " (" + ObservationText(m.Lang, m.Observations, m.Site) + ")"
		// Too long together, the list of the sites is what gives way.
		title, _ := textOf(o, m)
		titleWithSites = cut(title+suffix, limit{signs: p.Limits.Title})
	}
	fitted := func(escapeJSON bool) map[string]any {
		d := p.fitted(m, o, escapeJSON)
		if titleWithSites != "" {
			d["Title"] = titleWithSites
			if escapeJSON {
				d["Title"] = jsonEscape(titleWithSites)
			}
		}
		return d
	}
	plain := fitted(false)
	u, err := renderTemplate(p.URL, plain)
	if err != nil {
		return nil, nil, err
	}
	render := renderTemplate
	if p.ContentType == "json" {
		render = renderTemplateJSON
	}
	body, err := render(p.Body, fitted(p.ContentType == "json"))
	if err != nil {
		return nil, nil, err
	}
	ct := map[string]string{"json": ctJSON, "form": "application/x-www-form-urlencoded", "text": "text/plain; charset=utf-8"}[p.ContentType]
	req, err := s.newRequest(ctx, p.Method, u, ct, []byte(body), m)
	if err != nil {
		return nil, nil, err
	}
	for name, tpl := range p.Headers {
		v, err := renderTemplate(tpl, plain)
		if err != nil {
			return nil, nil, err
		}
		// Header values must be single-line: drop newlines from titles.
		if v = strings.Join(strings.Fields(v), " "); v != "" {
			req.Header.Set(name, v)
		}
	}
	return req, p.Success.check(p.Name, p.Group != "automation", o["success-match"]), nil
}
