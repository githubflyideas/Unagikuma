package server

import (
	"fmt"
	"strings"
	"testing"
)

func TestHeartbeatsExplicitNamesLimit(t *testing.T) {
	e := newEnv(t, isolationBind, nil)
	e.setup()
	names := make([]string, 501)
	for i := range names {
		names[i] = fmt.Sprintf("m%d", i)
	}
	if c := e.do("GET", "/api/v1/monitors/heartbeats?names="+strings.Join(names, ","), nil, nil); c != 400 {
		t.Fatalf("501 explicit names: %d, want 400", c)
	}
	if c := e.do("GET", "/api/v1/monitors/heartbeats?names="+strings.Join(names[:500], ","), nil, nil); c != 200 {
		t.Fatalf("500 explicit names: %d, want 200", c)
	}
	// The implicit all-monitors form still answers (capped server-side).
	if c := e.do("GET", "/api/v1/monitors/heartbeats", nil, nil); c != 200 {
		t.Fatalf("implicit heartbeats: %d, want 200", c)
	}
}
