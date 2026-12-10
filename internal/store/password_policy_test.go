package store

import "testing"

func TestPasswordPolicy(t *testing.T) {
	for _, pw := range []string{"password", "12345678", "aaaaaaaa", "Password", "PASSWORD1", "qwertyui", "11111111", "abcdefgh", "admin123", "unagikuma", "1234567890", "short"} {
		if err := ValidatePassword("admin", pw); err == nil {
			t.Errorf("%q accepted", pw)
		}
	}
	if err := ValidatePassword("alice-ops", "alice-ops"); err == nil {
		t.Error("a password equal to the user name accepted")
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
