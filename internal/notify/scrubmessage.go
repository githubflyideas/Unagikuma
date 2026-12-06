package notify

import (
	"regexp"
	"strings"
)

// A monitor's address and the text a failed check leaves can carry a
// password or a token (https://user:pass@host/?token=…, a database address,
// password=… in a connection string). They go to chat services, mail and
// SMS, so every message is cleaned of them before any channel sees it.

var (
	anyURL   = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.\-]*://[^\s"'<>]+`)
	credPair = regexp.MustCompile(`(?i)\b(pass(?:word|wd)?|pwd|secret|token|api[_-]?key|access[_-]?key|auth)=("[^"]*"|'[^']*'|[^\s&;,"']+)`)
	// A driver's connection string (user:password@tcp(host)/db) and a JSON reply carrying a credential.
	dsnPair  = regexp.MustCompile(`[A-Za-z0-9_.\-]+:[^\s@/]+@((?:tcp|udp|unix)\()`)
	jsonPair = regexp.MustCompile(`(?i)"(pass(?:word|wd)?|pwd|secret|token|api[_-]?key|access[_-]?key|auth)"(\s*:\s*)"[^"]*"`)
	bearer   = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=\-]{8,}`)
)

// ScrubText removes credentials from a text: the user and password of an
// address, the values of query parameters that carry one, name=value pairs
// of a connection string, and Bearer or Basic credentials.
func ScrubText(s string) string {
	if s == "" {
		return s
	}
	s = anyURL.ReplaceAllStringFunc(s, scrubURL)
	s = credPair.ReplaceAllStringFunc(s, func(m string) string {
		k, v, _ := strings.Cut(m, "=")
		if strings.HasPrefix(v, "${") {
			return m
		}
		// A closing bracket or full stop after the value is the text's, not the secret's.
		keep := v[len(strings.TrimRight(v, ".,;:)]}>")):]
		return k + "=***" + keep
	})
	s = dsnPair.ReplaceAllString(s, "***@$1")
	s = jsonPair.ReplaceAllString(s, `"$1"$2"***"`)
	s = bearer.ReplaceAllString(s, "$1 ***")
	return botToken.ReplaceAllString(s, "bot***")
}

func scrubURL(raw string) string {
	trail := ""
	for raw != "" && strings.ContainsRune(".,;:)]}>", rune(raw[len(raw)-1])) {
		trail = raw[len(raw)-1:] + trail
		raw = raw[:len(raw)-1]
	}
	if i := strings.Index(raw, "://"); i >= 0 {
		rest := raw[i+3:]
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		if at := strings.LastIndex(rest[:end], "@"); at >= 0 {
			raw = raw[:i+3] + "***@" + rest[at+1:]
		}
	}
	base, frag, hasFrag := strings.Cut(raw, "#")
	base, query, hasQuery := strings.Cut(base, "?")
	out := base
	if hasQuery {
		out += "?" + scrubPairs(query)
	}
	if hasFrag {
		if strings.Contains(frag, "=") {
			frag = scrubPairs(frag)
		}
		out += "#" + frag
	}
	return out + trail
}

func scrubPairs(q string) string {
	parts := strings.Split(q, "&")
	for i, p := range parts {
		if k, _, ok := strings.Cut(p, "="); ok && secretName(k) {
			parts[i] = k + "=***"
		}
	}
	return strings.Join(parts, "&")
}

// secretName: a parameter whose value is a credential.
func secretName(k string) bool {
	k = strings.ToLower(k)
	switch k {
	case "sig":
		return true
	case "keyword", "keywords":
		return false
	}
	for _, w := range []string{"token", "key", "secret", "pass", "pwd", "auth", "signature", "credential", "session", "cookie", "jwt"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// scrubMessage is m with its free texts cleaned; m itself is not changed.
func scrubMessage(m *Message) *Message {
	c := *m
	c.Target = ScrubText(m.Target)
	c.Detail = ScrubText(m.Detail)
	c.Body = ScrubText(m.Body)
	if m.Observations != nil {
		o := *m.Observations
		o.Rows = append(o.Rows[:0:0], m.Observations.Rows...)
		for i := range o.Rows {
			o.Rows[i].Error = ScrubText(o.Rows[i].Error)
		}
		c.Observations = &o
	}
	return &c
}
