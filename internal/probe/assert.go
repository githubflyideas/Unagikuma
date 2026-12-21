package probe

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Flat multi-condition response assertions stored as assert-match=all|any
// plus assert.1 .. assert.6. Existing single-value keys (keyword=, absent=,
// keyword-regex=, json-path=, expect=, expect-hex=, expect-regex=, expect-num=)
// remain 100% supported and participate in the same all/any evaluation.

const (
	assertPrefix  = "assert."
	maxAssertions = 6
)

type assertKind uint8

const (
	assertHTTP assertKind = iota
	assertRaw
	assertSNMP
)

type assertion struct {
	key    string
	isJSON bool
	path   string
	op     string // exists | eq | ne | contains | not-contains | hex | regex | num
	arg    string
	raw    []byte
	re     *regexp.Regexp
	num    numExpect
}

type assertEntry struct {
	idx int
	key string
	val string
}

func hasAssertOpts(o opts) bool {
	if o.has("assert-match") {
		return true
	}
	for k := range o {
		if strings.HasPrefix(k, assertPrefix) {
			return true
		}
	}
	return false
}

func hasAssertRules(o opts) bool {
	for k := range o {
		if strings.HasPrefix(k, assertPrefix) {
			return true
		}
	}
	return false
}

func assertMatchAny(o opts) (bool, error) {
	v := strings.ToLower(strings.TrimSpace(o.str("assert-match", "")))
	switch v {
	case "", "all":
		return false, nil
	case "any":
		return true, nil
	default:
		return false, fmt.Errorf("assert-match must be all or any, got %q", o.str("assert-match", ""))
	}
}

func sortedAssertEntries(o opts) ([]assertEntry, error) {
	var out []assertEntry
	for k, v := range o {
		suf, ok := strings.CutPrefix(k, assertPrefix)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(suf)
		if err != nil || n < 1 || n > maxAssertions || strconv.Itoa(n) != suf {
			return nil, fmt.Errorf("unknown option %s (use assert.1 through assert.%d)", k, maxAssertions)
		}
		out = append(out, assertEntry{idx: n, key: k, val: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].idx < out[j].idx })
	return out, nil
}

// splitJSONPath cuts the JSONPath token at the first ASCII space or tab
// outside [...] brackets so quoted keys containing spaces stay intact.
func splitJSONPath(s string) (path, rest string, ok bool) {
	s = strings.TrimLeft(s, " \t")
	if s == "" {
		return "", "", false
	}
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			if depth > 0 {
				quote = c
			}
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ' ', '\t':
			if depth == 0 {
				return s[:i], strings.TrimLeft(s[i+1:], " \t"), true
			}
		}
	}
	return s, "", false
}

func cutOpArg(s string) (op, arg string, hasArg bool) {
	s = strings.TrimLeft(s, " \t")
	i := strings.IndexAny(s, " \t")
	if i < 0 {
		return strings.ToLower(s), "", false
	}
	return strings.ToLower(s[:i]), s[i+1:], true
}

func parseAssertion(kind assertKind, key, val string) (assertion, error) {
	op, arg, hasArg := cutOpArg(val)
	if op == "" {
		return assertion{}, fmt.Errorf("%s: empty assertion", key)
	}
	a := assertion{key: key, op: op, arg: arg}
	if kind == assertHTTP && op == "json" {
		path, tail, ok := splitJSONPath(arg)
		if !ok || path == "" {
			return assertion{}, fmt.Errorf("%s: want \"json <path> <op> [value]\"", key)
		}
		if _, err := parseJSONPath(path); err != nil {
			return assertion{}, fmt.Errorf("%s: %w", key, err)
		}
		jop, jarg, jhas := cutOpArg(tail)
		a.isJSON, a.path, a.op, a.arg = true, path, jop, jarg
		if jop == "exists" {
			if strings.TrimSpace(jarg) != "" {
				return assertion{}, fmt.Errorf("%s: exists takes no value", key)
			}
			return a, nil
		}
		if !jhas || jarg == "" {
			return assertion{}, fmt.Errorf("%s: %s needs a value", key, jop)
		}
		switch jop {
		case "eq", "ne", "contains", "not-contains":
			return a, nil
		case "regex":
			re, err := regexp.Compile(jarg)
			if err != nil {
				return assertion{}, fmt.Errorf("%s: %v", key, err)
			}
			a.re = re
			return a, nil
		case "num":
			ne, err := parseNumExpect(jarg)
			if err != nil {
				return assertion{}, fmt.Errorf("%s: %v", key, err)
			}
			a.num = ne
			return a, nil
		default:
			return assertion{}, fmt.Errorf("%s: unknown JSON operator %q (use exists, eq, ne, contains, not-contains, regex or num)", key, jop)
		}
	}
	if !hasArg || arg == "" {
		return assertion{}, fmt.Errorf("%s: %s needs a value", key, op)
	}
	switch kind {
	case assertHTTP:
		switch op {
		case "contains", "not-contains":
			return a, nil
		case "regex":
			re, err := regexp.Compile(arg)
			if err != nil {
				return assertion{}, fmt.Errorf("%s: %v", key, err)
			}
			a.re = re
			return a, nil
		default:
			return assertion{}, fmt.Errorf("%s: unknown operator %q (use contains, not-contains, regex or json)", key, op)
		}
	case assertRaw:
		switch op {
		case "contains", "not-contains":
			a.raw = unescape(arg)
			return a, nil
		case "hex":
			b, err := decodeHex(arg)
			if err != nil {
				return assertion{}, fmt.Errorf("%s: %v", key, err)
			}
			a.raw = b
			return a, nil
		case "regex":
			re, err := regexp.Compile(arg)
			if err != nil {
				return assertion{}, fmt.Errorf("%s: %v", key, err)
			}
			a.re = re
			return a, nil
		default:
			return assertion{}, fmt.Errorf("%s: unknown operator %q (use contains, not-contains, hex or regex)", key, op)
		}
	case assertSNMP:
		switch op {
		case "eq", "ne", "contains", "not-contains":
			return a, nil
		case "regex":
			re, err := regexp.Compile(arg)
			if err != nil {
				return assertion{}, fmt.Errorf("%s: %v", key, err)
			}
			a.re = re
			return a, nil
		case "num":
			ne, err := parseNumExpect(arg)
			if err != nil {
				return assertion{}, fmt.Errorf("%s: %v", key, err)
			}
			a.num = ne
			return a, nil
		default:
			return assertion{}, fmt.Errorf("%s: unknown operator %q (use eq, ne, contains, not-contains, regex or num)", key, op)
		}
	}
	return assertion{}, fmt.Errorf("%s: assertions are not supported on this check", key)
}

func parseAssertions(kind assertKind, o opts) ([]assertion, bool, error) {
	anyMatch, err := assertMatchAny(o)
	if err != nil {
		return nil, false, err
	}
	entries, err := sortedAssertEntries(o)
	if err != nil {
		return nil, false, err
	}
	out := make([]assertion, 0, len(entries))
	for _, e := range entries {
		a, err := parseAssertion(kind, e.key, e.val)
		if err != nil {
			return nil, false, err
		}
		out = append(out, a)
	}
	if o.has("assert-match") && len(out) == 0 && !hasLegacyAssertion(kind, o) {
		return nil, false, errors.New("assert-match applies to content assertions, and none are set")
	}
	return out, anyMatch, nil
}

func hasLegacyAssertion(kind assertKind, o opts) bool {
	switch kind {
	case assertHTTP:
		return o.str("keyword", "") != "" || o.str("absent", "") != "" || o.str("keyword-regex", "") != "" || o.str("json-path", "") != ""
	case assertRaw:
		e := o.str("expect", "")
		return (e != "" && e != "any" && e != "none") || o.str("expect-hex", "") != "" || o.str("expect-regex", "") != ""
	case assertSNMP:
		return o.str("expect", "") != "" || o.str("expect-num", "") != ""
	}
	return false
}

// primaryJSONPath returns json-path= when set, otherwise the path of the
// first JSON rule in assert.* so HTTP value rules can judge it cleanly.
func primaryJSONPath(o opts) string {
	if p := o.str("json-path", ""); p != "" {
		return p
	}
	list, _, err := parseAssertions(assertHTTP, o)
	if err != nil {
		return ""
	}
	for _, a := range list {
		if a.isJSON {
			return a.path
		}
	}
	return ""
}

func combineChecks(anyMatch bool, checks []func() (string, bool)) (string, bool) {
	if len(checks) == 0 {
		return "", true
	}
	var fails []string
	for _, fn := range checks {
		msg, ok := fn()
		if ok && anyMatch {
			return "", true
		}
		if !ok {
			if !anyMatch {
				return msg, false
			}
			fails = append(fails, msg)
		}
	}
	if anyMatch {
		return "none of the assertions matched: " + strings.Join(fails, "; "), false
	}
	return "", true
}

func evalHTTPAssertion(a assertion, data []byte) (string, bool) {
	if !a.isJSON {
		switch a.op {
		case "contains":
			if !strings.Contains(string(data), a.arg) {
				return fmt.Sprintf("keyword %q not found in the response", a.arg), false
			}
		case "not-contains":
			if strings.Contains(string(data), a.arg) {
				return fmt.Sprintf("unwanted text %q found in the response", a.arg), false
			}
		case "regex":
			if a.re == nil || !a.re.Match(data) {
				return "response does not match the pattern", false
			}
		default:
			return fmt.Sprintf("unknown assertion operator %q", a.op), false
		}
		return "", true
	}
	v, msg, ok := jsonAt(data, a.path)
	if !ok {
		return msg, false
	}
	got := jsonText(v)
	switch a.op {
	case "exists":
		return "", true
	case "eq":
		if got != a.arg {
			return fmt.Sprintf("%s is %q, expected %q", a.path, got, a.arg), false
		}
	case "ne":
		if got == a.arg {
			return fmt.Sprintf("%s is %q, expected not %q", a.path, got, a.arg), false
		}
	case "contains":
		if !strings.Contains(got, a.arg) {
			return fmt.Sprintf("%s = %q does not contain %q", a.path, got, a.arg), false
		}
	case "not-contains":
		if strings.Contains(got, a.arg) {
			return fmt.Sprintf("%s = %q contains unwanted %q", a.path, got, a.arg), false
		}
	case "regex":
		if a.re == nil || !a.re.MatchString(got) {
			return fmt.Sprintf("%s = %q does not match the pattern", a.path, got), false
		}
	case "num":
		f, err := strconv.ParseFloat(got, 64)
		if err != nil || !finite(f) {
			return fmt.Sprintf("%s is %q, not a number", a.path, got), false
		}
		if !a.num.match(f) {
			return fmt.Sprintf("%s is %s, expected %s", a.path, got, a.num), false
		}
	default:
		return fmt.Sprintf("unknown assertion operator %q", a.op), false
	}
	return "", true
}

type rawAssertion struct {
	fn  func([]byte) (string, bool)
	neg bool // not-contains: passing now does not settle it, more bytes may break it
}

// buildRawChecks parses every raw assertion fail-closed: a bad hex string,
// pattern or operator is an error, never a silently dropped check.
func buildRawChecks(o opts) (checks []rawAssertion, anyMatch bool, err error) {
	if v := o.str("expect", ""); v != "" && v != "any" && v != "none" {
		want := unescape(v)
		checks = append(checks, rawAssertion{fn: func(b []byte) (string, bool) {
			if !bytes.Contains(b, want) {
				return "reply does not contain the expected text", false
			}
			return "", true
		}})
	}
	if v := o.str("expect-hex", ""); v != "" {
		want, herr := decodeHex(v)
		if herr != nil {
			return nil, false, fmt.Errorf("expect-hex: %w", herr)
		}
		checks = append(checks, rawAssertion{fn: func(b []byte) (string, bool) {
			if !bytes.Contains(b, want) {
				return "reply does not contain the expected bytes", false
			}
			return "", true
		}})
	}
	if re, rerr := regexpOpt(o, "expect-regex"); rerr != nil {
		return nil, false, rerr
	} else if re != nil {
		checks = append(checks, rawAssertion{fn: func(b []byte) (string, bool) {
			if !re.Match(b) {
				return "reply does not match " + re.String(), false
			}
			return "", true
		}})
	}
	extra, am, perr := parseAssertions(assertRaw, o)
	if perr != nil {
		return nil, false, perr
	}
	anyMatch = am
	for _, a := range extra {
		a := a
		switch a.op {
		case "contains":
			checks = append(checks, rawAssertion{fn: func(b []byte) (string, bool) {
				if !bytes.Contains(b, a.raw) {
					return fmt.Sprintf("reply does not contain %q", a.arg), false
				}
				return "", true
			}})
		case "not-contains":
			checks = append(checks, rawAssertion{neg: true, fn: func(b []byte) (string, bool) {
				if bytes.Contains(b, a.raw) {
					return fmt.Sprintf("reply contains unwanted text %q", a.arg), false
				}
				return "", true
			}})
		case "hex":
			checks = append(checks, rawAssertion{fn: func(b []byte) (string, bool) {
				if !bytes.Contains(b, a.raw) {
					return "reply does not contain the expected bytes", false
				}
				return "", true
			}})
		case "regex":
			checks = append(checks, rawAssertion{fn: func(b []byte) (string, bool) {
				if a.re == nil || !a.re.Match(b) {
					return "reply does not match the pattern", false
				}
				return "", true
			}})
		default:
			return nil, false, fmt.Errorf("%s: unknown operator %q", a.key, a.op)
		}
	}
	return checks, anyMatch, nil
}

func evalRawChecks(b []byte, checks []rawAssertion, anyMatch bool) (string, bool) {
	bound := make([]func() (string, bool), len(checks))
	for i, c := range checks {
		c := c
		bound[i] = func() (string, bool) { return c.fn(b) }
	}
	return combineChecks(anyMatch, bound)
}

// rawSettled reports whether the bytes so far already decide success no
// matter what arrives next: in any mode one passing positive check is
// enough (a not-contains passing now could still be broken later); in
// all mode every check must pass and none may be a not-contains.
func rawSettled(b []byte, checks []rawAssertion, anyMatch bool) bool {
	if len(checks) == 0 {
		return true
	}
	if anyMatch {
		for _, c := range checks {
			if !c.neg {
				if _, ok := c.fn(b); ok {
					return true
				}
			}
		}
		return false
	}
	for _, c := range checks {
		if c.neg {
			return false
		}
		if _, ok := c.fn(b); !ok {
			return false
		}
	}
	return true
}

// rawNegFailed reports a not-contains already broken in all mode, which
// no later bytes can undo.
func rawNegFailed(b []byte, checks []rawAssertion, anyMatch bool) bool {
	if anyMatch {
		return false
	}
	for _, c := range checks {
		if c.neg {
			if _, ok := c.fn(b); !ok {
				return true
			}
		}
	}
	return false
}

func evalSNMPAssertion(a assertion, oid, text string, num float64, isNum bool) (string, bool) {
	switch a.op {
	case "eq":
		if text != a.arg {
			return fmt.Sprintf("%s = %q, expected %q", oid, text, a.arg), false
		}
	case "ne":
		if text == a.arg {
			return fmt.Sprintf("%s = %q, expected not %q", oid, text, a.arg), false
		}
	case "contains":
		if !strings.Contains(text, a.arg) {
			return fmt.Sprintf("%s = %q does not contain %q", oid, text, a.arg), false
		}
	case "not-contains":
		if strings.Contains(text, a.arg) {
			return fmt.Sprintf("%s = %q contains unwanted %q", oid, text, a.arg), false
		}
	case "regex":
		if a.re == nil || !a.re.MatchString(text) {
			return fmt.Sprintf("%s = %q does not match the pattern", oid, text), false
		}
	case "num":
		if !isNum || !a.num.match(num) {
			return fmt.Sprintf("%s = %s, expected %s", oid, text, a.num), false
		}
	default:
		return fmt.Sprintf("unknown assertion operator %q", a.op), false
	}
	return "", true
}
