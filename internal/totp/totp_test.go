package totp

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

// RFC 6238 appendix B: the SHA-1 secret is the ASCII string below; the
// published codes have 8 digits, the last 6 are what a 6-digit code is.
var rfcSecret = base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))

func TestCodeMatchesRFC6238(t *testing.T) {
	for _, c := range []struct {
		unix int64
		want string
	}{
		{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"},
		{1234567890, "005924"}, {2000000000, "279037"}, {20000000000, "353130"},
	} {
		got, err := Code(rfcSecret, c.unix/Period)
		if err != nil || got != c.want {
			t.Errorf("t=%d: %q, %v; want %q", c.unix, got, err, c.want)
		}
	}
}

func TestVerifyWindowAndReplay(t *testing.T) {
	now := time.Unix(1111111109, 0)
	step := now.Unix() / Period
	cur, _ := Code(rfcSecret, step)
	prev, _ := Code(rfcSecret, step-1)
	next, _ := Code(rfcSecret, step+1)
	old, _ := Code(rfcSecret, step-2)
	far, _ := Code(rfcSecret, step+2)

	if s, ok := Verify(rfcSecret, cur, now, 0); !ok || s != step {
		t.Fatalf("current code: step %d ok %v", s, ok)
	}
	// One step either side covers a clock that is a little off.
	if _, ok := Verify(rfcSecret, prev, now, 0); !ok {
		t.Error("the previous step is refused")
	}
	if _, ok := Verify(rfcSecret, next, now, 0); !ok {
		t.Error("the next step is refused")
	}
	if _, ok := Verify(rfcSecret, old, now, 0); ok {
		t.Error("two steps old is accepted")
	}
	if _, ok := Verify(rfcSecret, far, now, 0); ok {
		t.Error("two steps ahead is accepted")
	}
	// A code is good once: a step already used, or an earlier one, is refused.
	if _, ok := Verify(rfcSecret, cur, now, step); ok {
		t.Error("the same step was accepted twice")
	}
	if _, ok := Verify(rfcSecret, prev, now, step); ok {
		t.Error("an earlier step was accepted after a later one")
	}
}

func TestVerifyRefusesMalformed(t *testing.T) {
	now := time.Unix(1111111109, 0)
	cur, _ := Code(rfcSecret, now.Unix()/Period)
	for _, bad := range []string{"", "12345", "1234567", "abcdef", cur + "0", " ", "０８１８０４"} {
		if _, ok := Verify(rfcSecret, bad, now, 0); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	// Spaces and dashes a person types or pastes are not part of the code.
	spaced := cur[:3] + " " + cur[3:]
	if _, ok := Verify(rfcSecret, " "+spaced+" ", now, 0); !ok {
		t.Error("a code with a space in the middle is refused")
	}
	if _, ok := Verify("not base32 !!", cur, now, 0); ok {
		t.Error("a bad secret verified")
	}
}

func TestSecretAndURI(t *testing.T) {
	a, b := NewSecret(), NewSecret()
	if a == b || len(a) != 32 || strings.ToUpper(a) != a {
		t.Fatalf("secrets %q %q", a, b)
	}
	if _, err := Code(a, 1); err != nil {
		t.Fatal(err)
	}
	u := URI("Unagikuma on host:1", "ann@example.com", a)
	for _, want := range []string{"otpauth://totp/", "secret=" + a, "issuer=Unagikuma%20on%20host%3A1", "algorithm=SHA1", "digits=6", "period=30"} {
		if !strings.Contains(u, want) {
			t.Errorf("%s lacks %s", u, want)
		}
	}
	if strings.ContainsAny(u, " ") {
		t.Errorf("space in %s", u)
	}
}
