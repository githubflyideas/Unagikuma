package server

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A client that sends headers and then stalls in the body is cut off.
func TestStalledBodyIsCutOff(t *testing.T) {
	bodyIdle = 300 * time.Millisecond
	defer func() { bodyIdle = 30 * time.Second }()
	got := make(chan error, 1)
	ts := httptest.NewServer(bodyDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		got <- err
	})))
	defer ts.Close()
	c, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nabc")
	select {
	case err := <-got:
		if err == nil {
			t.Fatal("a stalled body was read to the end")
		}
	case <-time.After(bodyIdle + 10*time.Second):
		t.Fatal("a stalled body was not cut off")
	}
}
