package main

import (
	"strings"
	"testing"
)

func TestRandomPassword(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		p := randomPassword()
		if len(p) != 20 || strings.ContainsAny(p, "0O1lI") {
			t.Fatalf("bad password %q", p)
		}
		if seen[p] {
			t.Fatal("repeated password")
		}
		seen[p] = true
	}
}

func TestInterleavedFlags(t *testing.T) {
	got := interleavedFlags([]string{"kuma.db", "--dry-run", "--data", "d", "x"}, map[string]bool{"data": true})
	if strings.Join(got, " ") != "--dry-run --data d kuma.db x" {
		t.Fatalf("%v", got)
	}
}

// Eight characters, not eight bytes: three Chinese characters are nine
// bytes and still too short, as the web page and the server count them.
func TestCLIPasswordLengthCountsCharacters(t *testing.T) {
	for _, c := range []struct {
		s     string
		short bool
	}{
		{"", true}, {"abcdefg", true}, {"abcdefgh", false},
		{"密码密码", true}, {"秘密秘密秘密秘", true}, {"秘密秘密秘密秘密", false},
	} {
		if got := tooShort(c.s); got != c.short {
			t.Errorf("tooShort(%q) = %v, want %v", c.s, got, c.short)
		}
		err := checkBackupPassphrase(c.s)
		if want := c.short && c.s != ""; (err != nil) != want {
			t.Errorf("checkBackupPassphrase(%q) = %v, want refused %v", c.s, err, want)
		}
	}
}
