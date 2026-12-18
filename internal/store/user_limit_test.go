package store

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// Account creations that arrive together are counted against the limit
// before their passwords are hashed: the ones past it are refused at
// once, and only the ones that fit pay for a hash.
func TestUserLimitBeforeHash(t *testing.T) {
	s, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.UserLimit = func() int { return 2 }
	if _, err := s.CreateUserRole("admin", "secret123", RoleAdmin, nil); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	HashPassword("one hash, for scale")
	one := time.Since(start)

	start = time.Now()
	var wg sync.WaitGroup
	errs := make([]error, 20)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.CreateUserRole(fmt.Sprint("user", i), "secret123", RoleViewer, nil)
		}()
	}
	wg.Wait()
	took := time.Since(start)
	ok, refused := 0, 0
	for _, err := range errs {
		var le *UserLimitError
		switch {
		case err == nil:
			ok++
		case errors.As(err, &le):
			refused++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 1 || refused != 19 {
		t.Fatalf("%d created, %d refused", ok, refused)
	}
	// Twenty hashes would take ten times one (two run at once).
	if took > 4*one+100*time.Millisecond {
		t.Fatalf("20 requests for 1 free account took %s; one hash takes %s", took, one)
	}
}
