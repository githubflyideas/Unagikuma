package server

import (
	"io"
	"net/http"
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
)

func bodyDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		rc := http.NewResponseController(w)
		b := &deadlineBody{rc: rc, body: r.Body, end: time.Now().Add(bodyMax)}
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
		_ = b.extend()
	}
	return n, err
}

func (b *deadlineBody) Close() error { return b.body.Close() }
