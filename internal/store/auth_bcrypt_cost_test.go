package store

import (
	"errors"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// withCost rewrites a bcrypt hash's cost field; the check must refuse it
// from the cost alone, before any hashing.
func withCost(h []byte, cost string) string {
	return string(h[:4]) + cost + string(h[6:])
}

// TestBcryptCostBounded: a stored or imported bcrypt hash whose cost is
// above the bound is refused, so one sign-in cannot hold a hash slot for
// hours; the costs other tools write still work.
func TestBcryptCostBounded(t *testing.T) {
	h, _ := bcrypt.GenerateFromPassword([]byte("pw"), bcrypt.MinCost)
	for _, c := range []string{"15", "31"} {
		bad := withCost(h, c)
		if ValidHash(bad) {
			t.Errorf("cost %s: ValidHash accepted it", c)
		}
		if ok, err := CheckPasswordErr(bad, "pw", TierGeneral); ok || !errors.Is(err, ErrInvalidHash) {
			t.Errorf("cost %s: CheckPasswordErr = %v, %v", c, ok, err)
		}
	}
	s, _, _ := open(t)
	if _, err := s.CreateUserHash("slow", withCost(h, "31"), RoleViewer, nil); err == nil {
		t.Error("a cost-31 hash was imported")
	}
	if !ValidHash(string(h)) {
		t.Error("cost 4 refused")
	}
	h10, _ := bcrypt.GenerateFromPassword([]byte("pw"), 10)
	if _, err := s.CreateUserHash("ten", string(h10), RoleViewer, nil); err != nil {
		t.Fatalf("cost 10 import: %v", err)
	}
	if _, err := s.Authenticate("ten", "pw"); err != nil {
		t.Fatalf("cost 10 sign-in: %v", err)
	}
}
