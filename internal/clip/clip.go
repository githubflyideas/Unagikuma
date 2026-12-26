// Package clip shortens texts without breaking a character: a Chinese one
// takes three bytes, an emoji four, and a cut through one shows as "�".
package clip

import (
	"strings"
	"unicode/utf8"
)

// Bytes is the longest beginning of s that is at most n bytes and ends
// with a whole character. What is not UTF-8 in it becomes "�".
func Bytes(s string, n int) string {
	if len(s) > n {
		i := max(n, 0)
		for i > 0 && !utf8.RuneStart(s[i]) {
			i--
		}
		s = s[:i]
	}
	if utf8.ValidString(s) {
		return s
	}
	// A replacement is longer than the byte it stands for.
	if s = strings.ToValidUTF8(s, "\uFFFD"); len(s) > n {
		return Bytes(s, n)
	}
	return s
}
