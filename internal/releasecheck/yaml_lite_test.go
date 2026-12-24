package releasecheck

import (
	"fmt"
	"strings"
	"unicode"
)

// parseSimpleYAML reads the GitHub Actions subset we rely on (maps,
// lists, flow lists, block scalars, comments). It keeps the key "on"
// as a string, unlike YAML 1.1, so tests can run without PyYAML.
func parseSimpleYAML(data []byte) (map[string]any, error) {
	p := &yp{lines: strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")}
	v, err := p.parseMap(-1)
	if err != nil {
		return nil, err
	}
	p.skip()
	if p.i < len(p.lines) {
		return nil, fmt.Errorf("line %d: leftover %q", p.i+1, strings.TrimSpace(p.lines[p.i]))
	}
	return v, nil
}

type yp struct {
	lines []string
	i     int
}

func (p *yp) skip() {
	for p.i < len(p.lines) {
		trim := strings.TrimSpace(p.lines[p.i])
		if trim == "" || strings.HasPrefix(trim, "#") {
			p.i++
			continue
		}
		return
	}
}

func indentOf(line string) int {
	n := 0
	for _, r := range line {
		if r == ' ' {
			n++
			continue
		}
		if r == '\t' {
			n += 8
			continue
		}
		break
	}
	return n
}

func (p *yp) parseMap(parentIndent int) (map[string]any, error) {
	m := map[string]any{}
	for {
		p.skip()
		if p.i >= len(p.lines) {
			return m, nil
		}
		line := p.lines[p.i]
		ind := indentOf(line)
		if ind <= parentIndent {
			return m, nil
		}
		trim := stripInlineComment(strings.TrimSpace(line))
		if strings.HasPrefix(trim, "-") {
			return nil, fmt.Errorf("line %d: expected a key, got a list item", p.i+1)
		}
		key, rest, err := splitKey(trim)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", p.i+1, err)
		}
		p.i++
		val, err := p.parseRHS(ind, rest)
		if err != nil {
			return nil, err
		}
		m[key] = val
	}
}

func (p *yp) parseRHS(keyIndent int, rest string) (any, error) {
	if isBlockStyle(rest) {
		return p.parseBlockScalar(keyIndent, rest)
	}
	if rest == "" {
		p.skip()
		if p.i >= len(p.lines) {
			return nil, nil
		}
		next := p.lines[p.i]
		nind := indentOf(next)
		if nind <= keyIndent {
			return nil, nil
		}
		if strings.HasPrefix(strings.TrimSpace(next), "-") {
			return p.parseList(keyIndent)
		}
		return p.parseMap(keyIndent)
	}
	if strings.HasPrefix(rest, "[") {
		return parseFlowList(rest)
	}
	if strings.HasPrefix(rest, "{") {
		return parseFlowMap(rest)
	}
	return parseScalar(rest), nil
}

func (p *yp) parseList(parentIndent int) ([]any, error) {
	var out []any
	for {
		p.skip()
		if p.i >= len(p.lines) {
			return out, nil
		}
		line := p.lines[p.i]
		ind := indentOf(line)
		if ind <= parentIndent {
			return out, nil
		}
		trim := stripInlineComment(strings.TrimSpace(line))
		if !strings.HasPrefix(trim, "-") {
			return nil, fmt.Errorf("line %d: expected a list item", p.i+1)
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trim, "-"))
		p.i++
		if rest == "" {
			p.skip()
			if p.i < len(p.lines) && indentOf(p.lines[p.i]) > ind {
				var (
					v   any
					err error
				)
				if strings.HasPrefix(strings.TrimSpace(p.lines[p.i]), "-") {
					v, err = p.parseList(ind)
				} else {
					v, err = p.parseMap(ind)
				}
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			} else {
				out = append(out, nil)
			}
			continue
		}
		if isBlockStyle(rest) {
			v, err := p.parseBlockScalar(ind, rest)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			continue
		}
		if strings.HasPrefix(rest, "[") {
			v, err := parseFlowList(rest)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			continue
		}
		if strings.HasPrefix(rest, "{") {
			v, err := parseFlowMap(rest)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			continue
		}
		if key, after, err := splitKey(rest); err == nil {
			item := map[string]any{}
			val, err := p.parseRHS(ind, after)
			if err != nil {
				return nil, err
			}
			item[key] = val
			more, err := p.parseMap(ind)
			if err != nil {
				return nil, err
			}
			for k, v := range more {
				item[k] = v
			}
			out = append(out, item)
			continue
		}
		out = append(out, parseScalar(rest))
	}
}

func isBlockStyle(rest string) bool {
	switch rest {
	case "|", "|-", "|+", ">", ">-", ">+":
		return true
	default:
		return false
	}
}

func (p *yp) parseBlockScalar(keyIndent int, _ string) (string, error) {
	var raw []string
	for p.i < len(p.lines) {
		line := p.lines[p.i]
		if strings.TrimSpace(line) == "" {
			j := p.i
			for j < len(p.lines) && strings.TrimSpace(p.lines[j]) == "" {
				j++
			}
			if j >= len(p.lines) || indentOf(p.lines[j]) <= keyIndent {
				break
			}
			for p.i < j {
				raw = append(raw, "")
				p.i++
			}
			continue
		}
		if indentOf(line) <= keyIndent {
			break
		}
		raw = append(raw, line)
		p.i++
	}
	min := -1
	for _, line := range raw {
		if strings.TrimSpace(line) == "" {
			continue
		}
		n := indentOf(line)
		if min < 0 || n < min {
			min = n
		}
	}
	if min < 0 {
		return "", nil
	}
	var b strings.Builder
	for i, line := range raw {
		if i > 0 {
			b.WriteByte('\n')
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(line) >= min {
			b.WriteString(line[min:])
		}
	}
	return b.String(), nil
}

func splitKey(trim string) (key, rest string, err error) {
	trim = stripInlineComment(trim)
	if trim == "" {
		return "", "", fmt.Errorf("empty line")
	}
	var i int
	if trim[0] == '"' || trim[0] == '\'' {
		q, n, e := readQuoted(trim)
		if e != nil {
			return "", "", e
		}
		key = q
		i = n
		if i >= len(trim) || trim[i] != ':' {
			return "", "", fmt.Errorf("quoted key not followed by ':'")
		}
		return key, strings.TrimSpace(trim[i+1:]), nil
	}
	i = strings.Index(trim, ":")
	if i <= 0 {
		return "", "", fmt.Errorf("no key in %q", trim)
	}
	key = trim[:i]
	for _, r := range key {
		if unicode.IsSpace(r) {
			return "", "", fmt.Errorf("no key in %q", trim)
		}
	}
	return key, strings.TrimSpace(trim[i+1:]), nil
}

func parseScalar(s string) any {
	s = stripInlineComment(s)
	if s == "" {
		return ""
	}
	if s[0] == '"' || s[0] == '\'' {
		if q, _, err := readQuoted(s); err == nil {
			return q
		}
	}
	return s
}

func readQuoted(s string) (string, int, error) {
	if s == "" {
		return "", 0, fmt.Errorf("empty quote")
	}
	q := s[0]
	if q != '"' && q != '\'' {
		return "", 0, fmt.Errorf("not quoted")
	}
	var b strings.Builder
	esc := false
	for i := 1; i < len(s); i++ {
		c := s[i]
		if q == '\'' {
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					b.WriteByte('\'')
					i++
					continue
				}
				return b.String(), i + 1, nil
			}
			b.WriteByte(c)
			continue
		}
		if esc {
			b.WriteByte(c)
			esc = false
			continue
		}
		if c == '\\' {
			esc = true
			continue
		}
		if c == '"' {
			return b.String(), i + 1, nil
		}
		b.WriteByte(c)
	}
	return "", 0, fmt.Errorf("unterminated string")
}

func parseFlowList(s string) ([]any, error) {
	s = stripInlineComment(s)
	if !strings.HasPrefix(s, "[") {
		return nil, fmt.Errorf("not a flow list: %q", s)
	}
	inner, err := flowInner(s, '[', ']')
	if err != nil {
		return nil, err
	}
	parts, err := splitFlow(inner)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "[") {
			v, err := parseFlowList(p)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			continue
		}
		if strings.HasPrefix(p, "{") {
			v, err := parseFlowMap(p)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			continue
		}
		out = append(out, parseScalar(p))
	}
	return out, nil
}

func parseFlowMap(s string) (map[string]any, error) {
	s = stripInlineComment(s)
	if !strings.HasPrefix(s, "{") {
		return nil, fmt.Errorf("not a flow map: %q", s)
	}
	inner, err := flowInner(s, '{', '}')
	if err != nil {
		return nil, err
	}
	parts, err := splitFlow(inner)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		key, rest, err := splitKey(p)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(rest, "[") {
			v, err := parseFlowList(rest)
			if err != nil {
				return nil, err
			}
			m[key] = v
			continue
		}
		if strings.HasPrefix(rest, "{") {
			v, err := parseFlowMap(rest)
			if err != nil {
				return nil, err
			}
			m[key] = v
			continue
		}
		m[key] = parseScalar(rest)
	}
	return m, nil
}

func flowInner(s string, open, close byte) (string, error) {
	depth := 0
	inQ := byte(0)
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQ != 0 {
			if inQ == '\'' {
				if c == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						i++
						continue
					}
					inQ = 0
				}
				continue
			}
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == inQ {
				inQ = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			inQ = c
			continue
		}
		if c == open {
			depth++
			continue
		}
		if c == close {
			depth--
			if depth == 0 {
				return s[1:i], nil
			}
		}
	}
	return "", fmt.Errorf("unbalanced %q", s)
}

func splitFlow(s string) ([]string, error) {
	var parts []string
	start := 0
	depthSq, depthBr := 0, 0
	inQ := byte(0)
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQ != 0 {
			if inQ == '\'' {
				if c == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						i++
						continue
					}
					inQ = 0
				}
				continue
			}
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == inQ {
				inQ = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			inQ = c
		case '[':
			depthSq++
		case ']':
			depthSq--
		case '{':
			depthBr++
		case '}':
			depthBr--
		case ',':
			if depthSq == 0 && depthBr == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts, nil
}

func stripInlineComment(s string) string {
	inQ := byte(0)
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQ != 0 {
			if inQ == '\'' {
				if c == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						i++
						continue
					}
					inQ = 0
				}
				continue
			}
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == inQ {
				inQ = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			inQ = c
			continue
		}
		if c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}
