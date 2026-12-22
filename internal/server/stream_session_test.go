package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestStreamEndsWhenTheAccountIsGone: a live stream opened by an account that
// is then deleted stops at the next heartbeat.
func TestStreamEndsWhenTheAccountIsGone(t *testing.T) {
	admin := newEnv(t, usersBind, nil)
	admin.setup()
	admin.register()
	admin.srv.hub.ping = 50 * time.Millisecond
	var created struct{ ID int64 }
	admin.do("POST", "/api/v1/users", map[string]any{"username": "ops", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, &created)
	ops := admin.loginAs("ops", "secret123")
	// The harness records answers for the spec check and holds a stream back: serve it directly.
	live := httptest.NewServer(admin.srv.Handler())
	defer live.Close()
	req, _ := http.NewRequest("GET", live.URL+"/api/v1/stream", nil)
	cl := &http.Client{Jar: ops.c.Jar}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := cl.Do(req.WithContext(ctx))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("stream: %v %v", resp, err)
	}
	defer resp.Body.Close()
	done := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
		}
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("the stream ended on its own")
	case <-time.After(200 * time.Millisecond):
	}
	if c := admin.do("DELETE", "/api/v1/users/"+itoa(created.ID), nil, nil); c != 204 {
		t.Fatalf("delete user: %d", c)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the stream of a deleted account kept running")
	}
}

// TestPasswordChangeGuessingIsLimited: the current password asked for when
// changing it is limited like signing in.
func TestPasswordChangeGuessingIsLimited(t *testing.T) {
	admin := newEnv(t, usersBind, nil)
	admin.setup()
	admin.register()
	admin.do("POST", "/api/v1/users", map[string]any{"username": "ops", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, nil)
	ops := admin.loginAs("ops", "secret123")
	var last int
	for i := 0; i < 12; i++ {
		last = ops.do("PUT", "/api/v1/session/password", map[string]string{"old": "wrong-guess", "new": "newsecret456"}, nil)
	}
	if last != 429 {
		t.Fatalf("the twelfth wrong guess answered %d, want 429", last)
	}
}

// TestStreamEndsAtOnceWhenTheAccountChanges: no waiting for a heartbeat. The
// heartbeat is set to an hour here, so only an immediate check can end it.
func TestStreamEndsAtOnceWhenTheAccountChanges(t *testing.T) {
	for _, how := range []string{"delete", "password", "signout"} {
		admin := newEnv(t, usersBind, nil)
		admin.setup()
		admin.register()
		admin.srv.hub.ping = time.Hour
		var created struct{ ID int64 }
		admin.do("POST", "/api/v1/users", map[string]any{"username": "ops", "password": "secret123", "role": "operator", "groups": []string{"ops"}}, &created)
		ops := admin.loginAs("ops", "secret123")
		live := httptest.NewServer(admin.srv.Handler())
		req, _ := http.NewRequest("GET", live.URL+"/api/v1/stream", nil)
		cl := &http.Client{Jar: ops.c.Jar}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		resp, err := cl.Do(req.WithContext(ctx))
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: stream: %v %v", how, resp, err)
		}
		done := make(chan struct{})
		go func() {
			sc := bufio.NewScanner(resp.Body)
			for sc.Scan() {
			}
			close(done)
		}()
		time.Sleep(200 * time.Millisecond)
		switch how {
		case "delete":
			admin.do("DELETE", "/api/v1/users/"+itoa(created.ID), nil, nil)
		case "password":
			admin.do("PUT", "/api/v1/users/"+itoa(created.ID), map[string]any{"role": "operator", "password": "another-secret-9", "groups": []string{"ops"}}, nil)
		case "signout":
			ops.do("DELETE", "/api/v1/session", nil, nil)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Errorf("%s: the stream kept running", how)
		}
		cancel()
		resp.Body.Close()
		live.Close()
	}
}
