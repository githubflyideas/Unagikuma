package store

import (
	"strings"
	"testing"
)

func TestPasswordPolicy(t *testing.T) {
	for _, pw := range []string{"password", "12345678", "aaaaaaaa", "Password", "PASSWORD1", "qwertyui", "11111111", "abcdefgh", "admin123", "unagikuma", "1234567890", "short"} {
		if err := ValidatePassword("admin", pw); err == nil {
			t.Errorf("%q accepted", pw)
		}
	}
	if err := ValidatePassword("alice-ops", "alice-ops"); err == nil {
		t.Error("a password equal to the user name accepted")
	} else if !strings.Contains(err.Error(), "user name") {
		t.Errorf("the refusal does not say why: %v", err)
	}
	for _, pw := range []string{"secret123", "correct horse battery", "Eval-pass-1234!", "x7Gq-2mZp"} {
		if err := ValidatePassword("admin", pw); err != nil {
			t.Errorf("%q refused: %v", pw, err)
		}
	}
	st, _, _ := open(t)
	if _, err := st.CreateUserRole("bob", "12345678", "viewer", nil); err == nil {
		t.Error("CreateUserRole accepted a common password")
	}
}

// A changed or reset password follows the same rule as a new account; the
// user name was refused only when the account was made (3.7.0).
func TestSetPasswordRefusesUserName(t *testing.T) {
	st, _, _ := open(t)
	id, err := st.CreateUserRole("carol-ops", "x7Gq-2mZp", "viewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, pw := range []string{"carol-ops", "CAROL-OPS", "password", "zzzzzzzz", "short"} {
		if err := st.SetPassword(id, pw); err == nil {
			t.Errorf("SetPassword accepted %q", pw)
		}
	}
	if err := st.SetPassword(id, "Eval-pass-1234!"); err != nil {
		t.Fatalf("a good password refused: %v", err)
	}
	if _, err := st.Authenticate("carol-ops", "Eval-pass-1234!"); err != nil {
		t.Fatalf("the new password does not sign in: %v", err)
	}
	if err := st.SetPassword(id+1000, "Eval-pass-1234!"); err == nil {
		t.Error("SetPassword of an unknown account reported success")
	}
}

// The rule counts characters, as the screens say: three Chinese characters or
// four emoji are not eight characters however many bytes they take.
func TestPasswordLengthCountsCharactersNotBytes(t *testing.T) {
	for _, pw := range []string{"密码密码密码", "😀😀😀😀", "你好你好你好你"} {
		if err := ValidatePassword("admin", pw); err == nil {
			t.Errorf("%q accepted", pw)
		}
	}
	for _, pw := range []string{"密码密码密码密码", "😀😁😂🤣😃😄😅😆"} {
		if err := ValidatePassword("admin", pw); err != nil {
			t.Errorf("%q refused: %v", pw, err)
		}
	}
}
