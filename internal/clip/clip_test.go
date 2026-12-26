package clip

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBytes(t *testing.T) {
	for _, s := range []string{"", "abc", strings.Repeat("中文a🚀", 9), "\xff\xfe" + strings.Repeat("中", 5), strings.Repeat("\xe4\xb8", 20), "\x80\x80\x80\x80"} {
		for n := -1; n <= len(s)*3+1; n++ {
			got := Bytes(s, n)
			if !utf8.ValidString(got) || len(got) > max(n, 0) {
				t.Fatalf("Bytes(%q, %d) = %q", s, n, got)
			}
			if utf8.ValidString(s) && (!strings.HasPrefix(s, got) || n >= 0 && n < len(s) && len(got) < n-3) {
				t.Fatalf("Bytes(%q, %d) = %q is not the longest beginning", s, n, got)
			}
			if n >= len(s) && utf8.ValidString(s) && got != s {
				t.Fatalf("Bytes(%q, %d) = %q", s, n, got)
			}
		}
	}
}
