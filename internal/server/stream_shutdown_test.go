package server

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

// Stopping the server ends every open live stream at once, so a graceful
// shutdown is not held for its full timeout by a browser tab left open.
func TestCloseEndsOpenStreams(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: e.srv.Handler()}
	go func() { _ = hs.Serve(ln) }()
	req, _ := http.NewRequest("GET", "http://"+ln.Addr().String()+"/api/v1/stream", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp, err := (&http.Client{Jar: e.c.Jar}).Do(req.WithContext(ctx))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("stream: %v %v", resp, err)
	}
	defer resp.Body.Close()
	ended := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
		}
		close(ended)
	}()
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	e.srv.Close()
	sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer scancel()
	if err := hs.Shutdown(sctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("shutdown with an open stream took %v, want under a second", d)
	}
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("the stream is still open after shutdown")
	}
}
