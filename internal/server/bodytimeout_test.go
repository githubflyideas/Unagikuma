package server

import (
	"fmt"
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

// A client that keeps the idle timer alive with a byte now and then (the
// slow-drip form of the same attack) is cut off, while one that keeps up a
// fair rate is not.
func TestDrippedBodyIsCutOff(t *testing.T) {
	oldI, oldG, oldR := bodyIdle, bodyGrace, bodyMinRate
	bodyIdle, bodyGrace, bodyMinRate = 5*time.Second, 400*time.Millisecond, 1000
	defer func() { bodyIdle, bodyGrace, bodyMinRate = oldI, oldG, oldR }()
	got := make(chan error, 2)
	ts := httptest.NewServer(bodyDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		got <- err
	})))
	defer ts.Close()
	send := func(chunk int, every time.Duration, total int) {
		c, err := net.Dial("tcp", ts.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprintf(c, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n", total)
		for sent := 0; sent < total; sent += chunk {
			if _, err := c.Write(make([]byte, chunk)); err != nil {
				return
			}
			time.Sleep(every)
		}
	}
	// One byte every 100 ms is 10 B/s against a floor of 1000 B/s.
	go send(1, 100*time.Millisecond, 30)
	select {
	case err := <-got:
		if err == nil {
			t.Fatal("a dripped body was read to the end")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("a dripped body was not cut off")
	}
	// 600 bytes every 100 ms is 6000 B/s: fine.
	go send(600, 100*time.Millisecond, 3000)
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("a body at a fair rate was cut off: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("a fair body did not finish")
	}
}
