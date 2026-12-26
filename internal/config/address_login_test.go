package config

import (
	"strings"
	"testing"
)

// A login in an address is in clear text in the file, a token that stands
// alone (https://token@host) as much as a user with a password. The
// warning names the way out that works: an address takes no reference.
func TestALoginInAnAddressIsNamed(t *testing.T) {
	for target, want := range map[string]bool{
		"https://user:pw12@h.example/": true, "https://ghp_token@h.example/": true, "https://h.example/": false,
		"https://h.example/@me": false, "https://h.example?mail=a@b.example": false,
	} {
		_, _, diags := load(t, "$FILE revision=2026010101\na IN HTTP "+target+"\n")
		got := false
		for _, d := range diags {
			got = got || d.Code == "plaintext_secret" && strings.Contains(d.Msg, "basic=${secret:NAME}")
			if d.Severity == SevError {
				t.Errorf("%s: %v", target, d)
			}
		}
		if got != want {
			t.Errorf("%s: warned %v, want %v: %v", target, got, want, diags)
		}
	}
	if _, _, diags := load(t, "$FILE revision=2026010101\na IN HTTP https://h.example/ basic=${secret:NAME}\n"); HasErrors(diags) {
		t.Errorf("what the warning says does not load: %v", diags)
	}
}
