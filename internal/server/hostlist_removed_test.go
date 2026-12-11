package server

import (
	"testing"

	"github.com/githubflyideas/unagikuma/internal/store"
)

// The host list import is gone: its two endpoints answer 404 like any
// address that does not exist, and audit entries it wrote in earlier
// versions are still read as high risk.
func TestHostlistImportIsGone(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	for _, path := range []string{"/api/v1/hostlist/preview", "/api/v1/hostlist/import"} {
		if c := e.do("POST", path, map[string]any{"data": "{}"}, nil); c != 404 {
			t.Errorf("POST %s = %d, want 404", path, c)
		}
	}
	if r := store.RiskOf("hostlist.import", nil); r != "high" {
		t.Errorf("an old hostlist.import audit entry reads as %q risk, want high", r)
	}
}
