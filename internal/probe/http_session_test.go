package probe

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func runHTTPTest(target string, o map[string]string) Result {
	return Run(context.Background(), Spec{Type: "HTTP", Target: target, Opts: o, Timeout: 2 * time.Second})
}

// A body is decoded as its Content-Encoding says before the keyword is
// looked for: RFC 9110 deflate (zlib), the raw deflate some servers send,
// and gzip the transport did not decode (the monitor set Accept-Encoding).
// A body that does not decode fails; it is never searched as it came.
func TestHTTPContentEncoding(t *testing.T) {
	const text = "鳗鱼熊 is fine"
	enc := func(f func(*bytes.Buffer) interface {
		Write([]byte) (int, error)
		Close() error
	}) []byte {
		var b bytes.Buffer
		w := f(&b)
		w.Write([]byte(text))
		w.Close()
		return b.Bytes()
	}
	zl := enc(func(b *bytes.Buffer) interface {
		Write([]byte) (int, error)
		Close() error
	} {
		return zlib.NewWriter(b)
	})
	raw := enc(func(b *bytes.Buffer) interface {
		Write([]byte) (int, error)
		Close() error
	} {
		w, _ := flate.NewWriter(b, flate.DefaultCompression)
		return w
	})
	gz := enc(func(b *bytes.Buffer) interface {
		Write([]byte) (int, error)
		Close() error
	} {
		return gzip.NewWriter(b)
	})
	for _, tc := range []struct {
		name, encoding string
		body           []byte
		acceptEncoding string
		want           Vote
	}{
		{"identity", "", []byte(text), "", VoteOK},
		{"deflate (zlib)", "deflate", zl, "", VoteOK},
		{"deflate (raw)", "deflate", raw, "", VoteOK},
		{"gzip asked by the monitor", "gzip", gz, "gzip", VoteOK},
		{"deflate cut short", "deflate", zl[:len(zl)-6], "", VoteFail},
		{"deflate that is plain text", "deflate", []byte(text), "", VoteFail},
		{"gzip asked by the monitor, plain text", "gzip", []byte(text), "gzip", VoteFail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.encoding != "" {
					w.Header().Set("Content-Encoding", tc.encoding)
				}
				w.Write(tc.body)
			}))
			defer s.Close()
			o := map[string]string{"keyword": "鳗鱼熊"}
			if tc.acceptEncoding != "" {
				o["header.Accept-Encoding"] = tc.acceptEncoding
			}
			r := runHTTPTest(s.URL, o)
			if r.Vote != tc.want || tc.want == VoteFail && r.Reason != ReasonProtoError {
				t.Fatalf("vote=%s reason=%s detail=%s", r.Vote, r.Reason, r.Detail)
			}
		})
	}
}

// A decoded body is read up to the same cap as a plain one: a small
// compressed reply that expands without end costs a bounded read.
func TestHTTPDeflateBomb(t *testing.T) {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	zero := make([]byte, 1<<16)
	for i := 0; i < 256; i++ { // 16 MiB of zeros, a few KiB compressed
		w.Write(zero)
	}
	w.Write([]byte("tail"))
	w.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "deflate")
		w.Write(b.Bytes())
	}))
	defer s.Close()
	r := runHTTPTest(s.URL, map[string]string{"absent": "tail"})
	if r.Vote != VoteOK {
		t.Fatalf("vote=%s reason=%s detail=%s", r.Vote, r.Reason, r.Detail)
	}
}

// chain serves /hop/N, which redirects to /hop/N-1 until /hop/0 answers.
func chain(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/hop/"):
			n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/hop/"))
			if n == 0 {
				fmt.Fprint(w, "arrived")
				return
			}
			http.Redirect(w, r, fmt.Sprintf("/hop/%d", n-1), http.StatusTemporaryRedirect)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// max-redirects= is how many redirects the check follows; one more fails
// it, and so does a loop. The count and where it ended are recorded.
func TestHTTPMaxRedirects(t *testing.T) {
	s := chain(t)
	for _, tc := range []struct {
		path, max string
		want      Vote
		hops      float64
	}{
		{"/hop/1", "2", VoteOK, 1},
		{"/hop/2", "2", VoteOK, 2},
		{"/hop/3", "2", VoteFail, 0},
		{"/loop", "2", VoteFail, 0},
		{"/hop/0", "0", VoteOK, 0},
		{"/hop/1", "0", VoteFail, 0},
		{"/hop/10", "", VoteOK, 10}, // the default stays ten
		{"/hop/11", "", VoteFail, 0},
	} {
		o := map[string]string{"keyword": "arrived"}
		if tc.max != "" {
			o["max-redirects"] = tc.max
		}
		r := runHTTPTest(s.URL+tc.path, o)
		if r.Vote != tc.want {
			t.Errorf("%s max=%s: vote=%s reason=%s detail=%s", tc.path, tc.max, r.Vote, r.Reason, r.Detail)
			continue
		}
		if tc.want == VoteFail {
			if r.Reason != ReasonProtoError || !strings.Contains(r.Detail, "redirects") {
				t.Errorf("%s max=%s: reason=%s detail=%s", tc.path, tc.max, r.Reason, r.Detail)
			}
			continue
		}
		if r.Metrics["http.redirects"] != tc.hops {
			t.Errorf("%s: redirects=%v, want %v", tc.path, r.Metrics["http.redirects"], tc.hops)
		}
		if tc.hops > 0 && !strings.Contains(r.Detail, "/hop/0") {
			t.Errorf("%s: the final address is not in %q", tc.path, r.Detail)
		}
	}
	for _, bad := range []map[string]string{
		{"max-redirects": "11"}, {"max-redirects": "-1"}, {"max-redirects": "two"},
		{"max-redirects": "2", "no-follow": "yes"},
	} {
		if err := Validate(Spec{Type: "HTTP", Target: s.URL, Opts: bad}); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// cookies=yes keeps the cookies a reply sets for the rest of that one
// check (a sign-in that redirects), by the cookie rules of net/http's
// jar: path, Max-Age, and Secure (which these loopback servers cannot
// show: the jar, like a browser, counts loopback as a secure origin).
// Without it, and from one run to the next, none are kept.
func TestHTTPCookies(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			http.SetCookie(w, &http.Cookie{Name: "lab", Value: "test", Path: "/qa", Secure: r.TLS != nil})
			http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
		case "/logout":
			http.SetCookie(w, &http.Cookie{Name: "lab", Value: "test", Path: "/qa", MaxAge: -1})
			http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
		default:
			if c, err := r.Cookie("lab"); err == nil && c.Value == "test" {
				fmt.Fprint(w, "cookie=yes")
				return
			}
			fmt.Fprint(w, "cookie=no")
		}
	})
	tlsSrv := httptest.NewTLSServer(handler)
	defer tlsSrv.Close()
	plain := httptest.NewServer(handler)
	defer plain.Close()
	for _, tc := range []struct {
		name, url, cookies, want string
	}{
		{"path itself", tlsSrv.URL + "/login?to=/qa", "yes", "cookie=yes"},
		{"below the path", tlsSrv.URL + "/login?to=/qa/a", "yes", "cookie=yes"},
		{"a longer name is not below", tlsSrv.URL + "/login?to=/qaa", "yes", "cookie=no"},
		{"Max-Age removes it", tlsSrv.URL + "/login?to=/logout%3Fto%3D/qa", "yes", "cookie=no"},
		{"off by default", tlsSrv.URL + "/login?to=/qa", "", "cookie=no"},
	} {
		o := map[string]string{"keyword": tc.want, "insecure": "yes"}
		if tc.cookies != "" {
			o["cookies"] = tc.cookies
		}
		r := runHTTPTest(tc.url, o)
		if r.Vote != VoteOK {
			t.Errorf("%s: vote=%s detail=%s", tc.name, r.Vote, r.Detail)
		}
		if r.Evidence != nil && strings.Contains(string(r.Evidence.Response)+string(r.Evidence.Request), "lab=test") {
			t.Errorf("%s: the cookie is in the evidence", tc.name)
		}
	}
	// Each run starts without cookies.
	r := runHTTPTest(tlsSrv.URL+"/qa", map[string]string{"keyword": "cookie=no", "insecure": "yes", "cookies": "yes"})
	if r.Vote != VoteOK {
		t.Errorf("a new run had a cookie: %s", r.Detail)
	}
	if err := Validate(Spec{Type: "HTTP", Target: plain.URL, Opts: map[string]string{"cookies": "maybe"}}); err == nil {
		t.Error("cookies=maybe accepted")
	}
}
