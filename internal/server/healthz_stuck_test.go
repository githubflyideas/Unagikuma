package server

import (
	"net/http"
	"runtime"
	"testing"
	"time"
)

// While the engine is stuck, /healthz answers 503 in its own time, and
// however often it is asked (it needs no login) it leaves at most one
// question waiting on the engine, not one per request. The waiting
// question belongs to this server: another server in the same process
// still answers for its own engine.
func TestHealthzWhileTheEngineIsStuck(t *testing.T) {
	stuck := newEnv(t, testBind, nil)
	stuck.setup()
	other := newEnv(t, testBind, nil)
	other.setup()
	release := make(chan struct{})
	defer close(release)
	stuck.srv.engineProbe = func() { <-release }
	stuck.srv.healthWait = 20 * time.Millisecond

	get := func(e *env) int {
		resp, err := e.ts.Client().Get(e.ts.URL + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := get(stuck); c != http.StatusServiceUnavailable {
		t.Fatalf("stuck engine: %d, want 503", c)
	}
	time.Sleep(50 * time.Millisecond)
	base := runtime.NumGoroutine()
	for i := 0; i < 40; i++ {
		if c := get(stuck); c != http.StatusServiceUnavailable {
			t.Fatalf("stuck engine, request %d: %d", i, c)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if n := runtime.NumGoroutine(); n > base+10 {
		t.Fatalf("40 health checks of a stuck engine left %d goroutines more", n-base)
	}
	start := time.Now()
	if c := get(other); c != 200 || time.Since(start) > time.Second {
		t.Fatalf("the other server: %d after %v, want 200 at once", c, time.Since(start))
	}
}
