package notify

import (
	"net/url"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/i18n"
)

// limit is the longest text a service accepts, in characters or in bytes
// (0 = not limited in that unit). Characters are counted as UTF-16 does, a
// sign such as 🚀 as two: many services count so, and for one that does not
// the text is a few signs shorter than it could be. A title has no room to
// give away, 32 characters with some, and its signs are counted as one each.
// Bytes that limit a whole request are counted as the text travels: escaped
// in JSON (in "json"), or in an address (in "query"), where a Chinese
// character takes nine.
type limit struct {
	chars, bytes, signs int
	in                  string
}

// size is how many bytes s takes.
func (l limit) size(s string) int {
	switch l.in {
	case "json":
		return len(jsonEscape(s))
	case "query":
		return len(url.QueryEscape(s))
	}
	return len(s)
}

// What a service gets that names no limit in its documentation: the
// strictest that others of its kind name for a message.
const (
	undocumentedTitle = 250
	undocumentedText  = 4000
)

// textLimits are the documented message limits of the chat services, with
// some room left where the limit is on the whole request.
var textLimits = map[string]limit{
	"wecom":      {bytes: 2048},              // text message content
	"telegram":   {chars: 4096},              // sendMessage text
	"discord":    {chars: 2000},              // webhook content
	"dingtalk":   {bytes: 18000, in: "json"}, // 20000 bytes for the whole message
	"feishu":     {bytes: 18000, in: "json"}, // 20 KB for the whole request
	"slack":      {chars: 39000},             // 40000 characters of text
	"twilio-sms": {chars: 1600},              // concatenated message body
}

func (l limit) none() bool { return l.chars+l.bytes+l.signs == 0 }

func (l limit) fits(s string) bool {
	if l.bytes > 0 && l.size(s) > l.bytes {
		return false
	}
	if l.signs > 0 && utf8.RuneCountInString(s) > l.signs {
		return false
	}
	return l.chars == 0 || len(s) <= l.chars || len(utf16.Encode([]rune(s))) <= l.chars
}

// shorter is m with fewer of its services listed when its text is too long,
// so that what stands after the list still arrives: since when, what the
// other sites see, and the link. m itself, when it fits or has no list, or
// when even a short list does not fit (fit then cuts from the end).
func shorter(m *Message, fits func(*Message) bool) *Message {
	if m.Group == nil || fits(m) {
		return m
	}
	c := *m
	lo, hi := 0, groupListCap
	for hi-lo > 40 {
		if c.listCap = (lo + hi) / 2; fits(&c) {
			lo = c.listCap
		} else {
			hi = c.listCap
		}
	}
	if c.listCap = lo; lo == 0 {
		return m
	}
	return &c
}

// fit shortens s to the limit. Whole lines are dropped from the end and a
// last line says how many, so a long report still arrives and says that
// it is not complete; a single line that is too long is cut.
func fit(s string, l limit, lang string) string {
	if l.none() || l.fits(s) {
		return s
	}
	lines := strings.Split(s, "\n")
	for n := len(lines) - 1; n >= 1; n-- {
		c := strings.Join(lines[:n], "\n") + "\n" + i18n.T(lang, "msg.cut", "n", len(lines)-n)
		if l.fits(c) {
			return c
		}
	}
	return cut(s, l)
}

// cut keeps the longest beginning of s that fits, ending in "…".
func cut(s string, l limit) string {
	if l.none() || l.fits(s) {
		return s
	}
	r := []rune(s)
	lo, hi := 0, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if l.fits(string(r[:mid]) + "…") {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(r[:lo]) + "…"
}
