package server

import (
	"io"
	"net/http"
	"os"
	"time"
)

// A request body must keep arriving: each read moves the connection's read
// deadline bodyIdle ahead, up to bodyMax after the request began. A client
// that stalls is cut off instead of holding a connection open for good.
// Once the body is read the deadline is cleared, so long answers (the
// event stream, downloads) are not affected.
var (
	bodyIdle = 30 * time.Second
	bodyMax  = 10 * time.Minute
	// A body must also keep a pace: after bodyGrace it has to average
	// bodyMinRate bytes a second, or it is cut off. Without a floor a client
	// that sends a byte every few seconds keeps the idle timer alive for
	// the whole bodyMax, and a few hundred of them hold the server's
	// connections.
	bodyGrace   = 10 * time.Second
	bodyMinRate = 1024
)

func bodyDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		rc := http.NewResponseController(w)
		b := &deadlineBody{rc: rc, body: r.Body, end: time.Now().Add(bodyMax), at: time.Now()}
		if b.extend() == nil {
			r.Body = b
			defer b.clear()
		}
		next.ServeHTTP(w, r)
	})
}

type deadlineBody struct {
	rc   *http.ResponseController
	body io.ReadCloser
	end  time.Time
	done bool
	at   time.Time
	got  int64
}

func (b *deadlineBody) extend() error {
	d := time.Now().Add(bodyIdle)
	if d.After(b.end) {
		d = b.end
	}
	return b.rc.SetReadDeadline(d)
}

func (b *deadlineBody) clear() {
	if !b.done {
		b.done = true
		_ = b.rc.SetReadDeadline(time.Time{})
	}
}

func (b *deadlineBody) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	if err != nil {
		b.clear()
	} else if n > 0 && !b.done {
		b.got += int64(n)
		if el := time.Since(b.at); el > bodyGrace && float64(b.got) < (el-bodyGrace).Seconds()*float64(bodyMinRate) {
			b.clear()
			return n, os.ErrDeadlineExceeded
		}
		_ = b.extend()
	}
	return n, err
}

func (b *deadlineBody) Close() error { return b.body.Close() }
