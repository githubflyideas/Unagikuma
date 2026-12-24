package app

import (
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/config"
)

func TestValidateMonitorWithSecretRefs(t *testing.T) {
	// RADIUS secret=${secret:...} and SQL user=${secret:...} with query= stay present.
	for _, m := range []*config.Monitor{
		{Name: "rad", Type: "UDP", Target: "10.0.0.5:1812", Interval: time.Minute, Attempts: 1, Opts: map[string]string{"template": "radius", "secret": "${secret:rad_sec}"}},
		{Name: "pg", Type: "TCP", Target: "10.0.0.6:5432", Interval: time.Minute, Attempts: 1, Opts: map[string]string{"proto": "postgres", "user": "${secret:pg_user}", "password": "${secret:pg_pw}", "query": "SELECT 1"}},
	} {
		if err := ValidateMonitor(m); err != nil {
			t.Errorf("%s: unexpected error: %v", m.Name, err)
		}
	}
	// A target containing ${...} must still validate options instead of skipping completely.
	bad := &config.Monitor{
		Name: "h1", Type: "HTTP", Target: "https://${env:HOST}/health", Interval: time.Minute, Attempts: 1,
		Opts: map[string]string{"no-such-option": "1"},
	}
	if err := ValidateMonitor(bad); err == nil {
		t.Fatal("expected unknown option error when target contains ${env:HOST}")
	}
}
