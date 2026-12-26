package probe

import (
	"bufio"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// httpBodyCap bounds the body read for assertions: a hostile or runaway
// endpoint must not drive an unbounded allocation.
const httpBodyCap = 1 << 20

var httpOpts = map[string]bool{
	"method": true, "body": true, "expect": true, "keyword": true, "keyword-regex": true, "absent": true,
	"json-path": true, "json-expect": true, "json-expect-num": true, "assert-match": true, "no-follow": true, "insecure": true,
	"max-redirects": true, "cookies": true,
	"host": true, "basic": true, "bearer": true, "proxy": true, "cert-days": true, "cert-critical-days": true,
	"user-agent": true,
	// An application's status page (see app.go).
	"app": true, "field": true, "select": true,
	// Value rules, for the number at json-path or on the application's page.
	"warn": true, "crit": true, "change": true, "compare": true, "min": true, "for": true, "direction": true,
}

func validateHTTP(target string, o opts) error {
	if err := rejectUnknown(o, httpOpts, "header.", assertPrefix); err != nil {
		return err
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("target must be an http:// or https:// URL")
	}
	switch m := strings.ToUpper(o.str("method", http.MethodGet)); m {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
	default:
		return fmt.Errorf("method: want GET, HEAD, POST, PUT, PATCH, DELETE or OPTIONS, got %q", o.str("method", ""))
	}
	if _, err := parseStatus(o.str("expect", "")); err != nil {
		return err
	}
	if _, err := regexpOpt(o, "keyword-regex"); err != nil {
		return err
	}
	for _, k := range []string{"no-follow", "insecure", "cookies"} {
		if _, err := o.boolOpt(k, false); err != nil {
			return err
		}
	}
	if _, err := o.intOpt("max-redirects", defaultRedirects, 0, defaultRedirects); err != nil {
		return err
	}
	if o.has("max-redirects") && o.on("no-follow") {
		return errors.New("max-redirects and no-follow cannot be used together: no-follow judges the redirect itself")
	}
	if o.has("json-expect-num") {
		if _, err := parseNumExpect(o.str("json-expect-num", "")); err != nil {
			return err
		}
	}
	if (o.has("json-expect") || o.has("json-expect-num")) && !o.has("json-path") {
		return errors.New("json-expect needs json-path")
	}
	if o.has("json-path") {
		if _, err := parseJSONPath(o.str("json-path", "")); err != nil {
			return err
		}
	}
	if _, _, err := parseAssertions(assertHTTP, o); err != nil {
		return err
	}
	if err := validateApp(o); err != nil {
		return err
	}
	if err := textAndNumber(o, "json-expect", "json-expect-num"); err != nil {
		return err
	}
	if err := validateValueRules(o, appUnit(o)); err != nil {
		return err
	}
	for _, k := range []string{"warn", "crit", "change"} {
		if o.has(k) && primaryJSONPath(o) == "" && !o.has("app") {
			return fmt.Errorf("%s= judges a number: the one at json-path=, or a field of an application's page (app=), and neither is set", k)
		}
	}
	if b := o.str("basic", ""); b != "" && !strings.Contains(b, ":") {
		return errors.New(`basic must be "user:password"`)
	}
	if p := o.str("proxy", ""); p != "" {
		if pu, err := url.Parse(p); err != nil || pu.Host == "" {
			return errors.New("proxy must be a URL like http://proxy:3128")
		}
	}
	for _, k := range []string{"cert-days", "cert-critical-days"} {
		if _, err := o.intOpt(k, 0, 0, 3650); err != nil {
			return err
		}
	}
	return nil
}

func runHTTP(ctx context.Context, s Spec) Result {
	o := opts(s.Opts)
	u, _ := url.Parse(s.Target)
	req, err := httpRequest(ctx, s.Target, o)
	if err != nil {
		return abstain(ReasonConfig, "cannot build the request: %v", err)
	}

	// The transport may dial from its own goroutines (redirects); peer is
	// read after the request returns.
	var peerMu sync.Mutex
	var peer string
	setPeer := func(v string) { peerMu.Lock(); peer = v; peerMu.Unlock() }
	getPeer := func() string { peerMu.Lock(); defer peerMu.Unlock(); return peer }
	timeout := effTimeout(s)
	dialer := &net.Dialer{Timeout: timeout}
	hostSNI := serverName(o.str("host", ""))
	proxyURL := o.str("proxy", "")
	tlsCfg := &tls.Config{
		InsecureSkipVerify: o.on("insecure"), //nolint:gosec // opt-in per monitor
	}
	if hostSNI != "" && proxyURL != "" {
		tlsCfg.ServerName = hostSNI
	}
	dialCtx := func(dctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := resolveDial(dctx, host, o)
		if err != nil {
			return nil, err
		}
		c, addr, err := dialAny(dctx, dialer, ips, port)
		if c != nil {
			setPeer(c.RemoteAddr().String())
		} else {
			setPeer(addr)
		}
		return c, err
	}
	tr := &http.Transport{
		DisableKeepAlives:     true, // every probe opens a fresh connection
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		TLSClientConfig:       tlsCfg,
		DialContext:           dialCtx,
	}
	if hostSNI != "" && proxyURL == "" {
		// Scope the host= TLS SNI override to the initial target so a redirect
		// to another HTTPS host still verifies against the redirect's own host.
		initPort := u.Port()
		if initPort == "" {
			if u.Scheme == "https" {
				initPort = "443"
			} else {
				initPort = "80"
			}
		}
		initialAddr := net.JoinHostPort(u.Hostname(), initPort)
		tr.DialTLSContext = func(dctx context.Context, network, addr string) (net.Conn, error) {
			rawConn, err := dialCtx(dctx, network, addr)
			if err != nil {
				return nil, err
			}
			cfg := tlsCfg.Clone()
			if strings.EqualFold(addr, initialAddr) {
				cfg.ServerName = hostSNI
			} else if h, _, err := net.SplitHostPort(addr); err == nil {
				cfg.ServerName = h
			}
			tc := tls.Client(rawConn, cfg)
			// The handshake is bounded like the transport's own: a peer
			// that never answers it ends the check as a timeout.
			hctx, cancel := context.WithTimeout(dctx, timeout)
			defer cancel()
			if err := tc.HandshakeContext(hctx); err != nil {
				_ = rawConn.Close()
				return nil, err
			}
			return tc, nil
		}
	}
	// The environment's proxy is never used implicitly: a monitor checks
	// the path it names.
	if p := o.str("proxy", ""); p != "" {
		if pu, err := url.Parse(p); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	// The timeout covers the whole exchange: every redirect and the body.
	client := &http.Client{Transport: tr, Timeout: timeout}
	if o.on("cookies") {
		// A jar of this run's own: cookies carry from one reply to the
		// next request of the same check, never to another check or run.
		client.Jar, _ = cookiejar.New(nil)
	}
	redirects := 0
	if o.on("no-follow") {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	} else {
		maxRedirects, _ := o.intOpt("max-redirects", defaultRedirects, 0, defaultRedirects)
		client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
			// via holds the requests made so far, the first one included.
			if len(via) > maxRedirects {
				return tooManyRedirects(maxRedirects)
			}
			redirects = len(via)
			// Credentials and the headers the monitor was given are for its
			// own origin: a redirect to another host or port (a subdomain
			// included), or from HTTPS down to HTTP, does not get them.
			first := via[0].URL
			sameOrigin := r.URL.Host == first.Host && !(first.Scheme == "https" && r.URL.Scheme != "https")
			if !sameOrigin {
				r.Header.Del("Authorization")
				for k := range o {
					if name, ok := strings.CutPrefix(k, "header."); ok {
						r.Header.Del(name)
					}
				}
			}
			// Through a proxy the transport names the TLS server itself:
			// host= is for the first target, any other is verified against
			// its own name. Each hop dials afresh (no keep-alives) after this.
			if hostSNI != "" && proxyURL != "" {
				cfg := tlsCfg.Clone()
				if r.URL.Host != first.Host {
					cfg.ServerName = ""
				}
				tr.TLSClientConfig = cfg
			}
			return nil
		}
	}
	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start)
	if err != nil {
		r := httpError(err, o)
		if p := getPeer(); p != "" {
			r.Evidence = &Evidence{Peer: p}
		} else if r.Reason == ReasonTimeout && o.str("proxy", "") == "" {
			// Out of time before the name had an address: the resolver
			// never answered (the request itself never started).
			if _, perr := netip.ParseAddr(strings.Trim(u.Hostname(), "[]")); perr != nil {
				r = fail(ReasonDNSResolve, "cannot resolve %s: no answer within the timeout", u.Hostname())
			}
		}
		return r
	}
	defer resp.Body.Close()
	data, readErr := readBody(resp)

	r := ok("HTTP %d", resp.StatusCode)
	if redirects > 0 {
		r = ok("HTTP %d after %d %s, at %s", resp.StatusCode, redirects, plural(redirects, "redirect", "redirects"), shownURL(resp.Request.URL))
	}
	r.Latency = latency
	r.Metrics = map[string]float64{"http.status": float64(resp.StatusCode), "latency_ms": ms(latency), "http.redirects": float64(redirects)}
	r.Evidence = newEvidence(getPeer(), requestEvidence(req), responseEvidence(resp, data))
	if resp.TLS != nil {
		r = annotateTLS(r, resp.TLS)
	}
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		if res, done := certDays(r, s, resp.TLS.PeerCertificates[0], start); done {
			return res
		}
		r = certAnnotate(r, s, resp.TLS.PeerCertificates[0], start)
	}
	// A partial body can already contain the expected keyword.
	if readErr != nil {
		if isTimeout(readErr) {
			return failKeep(r, ReasonTimeout, "timed out reading the HTTP response body")
		}
		if errors.Is(readErr, errUndecodable) {
			return failKeep(r, ReasonProtoError, "the HTTP response body is not valid %s", resp.Header.Get("Content-Encoding"))
		}
		return failKeep(r, ReasonProtoError, "could not read the HTTP response body")
	}
	return httpAssertions(r, o, resp.StatusCode, data)
}

// defaultRedirects is how many redirects a check follows when
// max-redirects= does not say, and the most it may say.
const defaultRedirects = 10

// tooManyRedirects stops a redirect beyond max-redirects=.
type tooManyRedirects int

func (n tooManyRedirects) Error() string {
	return fmt.Sprintf("more than %d %s", int(n), plural(int(n), "redirect", "redirects"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// shownURL is where a redirect chain ended, without the user, query or
// fragment, which may carry what is not to be shown.
func shownURL(u *url.URL) string {
	v := url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}
	return v.String()
}

var errUndecodable = errors.New("undecodable body")

// readBody reads at most httpBodyCap bytes of the body, decoded as its
// Content-Encoding says when the transport has not already decoded it
// (gzip it asked for itself). The assertions see those first bytes; what
// lies beyond them is not read. A body that ends early or does not decode
// is an error, never a shorter body.
func readBody(resp *http.Response) ([]byte, error) {
	var body io.Reader = resp.Body
	if !resp.Uncompressed {
		// The compressed side is bounded too: input that inflates to
		// nothing must not be read without end.
		in := io.LimitReader(resp.Body, 8*httpBodyCap)
		switch strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))) {
		case "gzip", "x-gzip":
			zr, err := gzip.NewReader(in)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", errUndecodable, err)
			}
			body = zr
		case "deflate":
			body = inflater(in)
		}
	}
	data, err := io.ReadAll(io.LimitReader(body, httpBodyCap))
	if err != nil && body != resp.Body && !isTimeout(err) {
		err = fmt.Errorf("%w: %v", errUndecodable, err)
	}
	return data, err
}

// inflater reads a deflate body: RFC 9110 means the zlib format, and some
// servers send the raw deflate stream instead, which is told apart by the
// zlib header.
func inflater(in io.Reader) io.Reader {
	br := bufio.NewReader(in)
	if h, err := br.Peek(2); err == nil && h[0]&0x0f == 8 && (uint16(h[0])<<8|uint16(h[1]))%31 == 0 {
		zr, err := zlib.NewReader(br)
		if err != nil {
			return errReader{err}
		}
		return zr
	}
	return flate.NewReader(br)
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// httpRequest builds the request a monitor describes.
func httpRequest(ctx context.Context, target string, o opts) (*http.Request, error) {
	method := strings.ToUpper(o.str("method", http.MethodGet))
	var body io.Reader
	if b := o.str("body", ""); b != "" {
		body = strings.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	for k, v := range o {
		if name, ok := strings.CutPrefix(k, "header."); ok {
			req.Header.Set(name, v)
		}
	}
	req.Header.Set("User-Agent", o.str("user-agent", "unagikuma"))
	if h := o.str("host", ""); h != "" {
		req.Host = h
	}
	if b := o.str("basic", ""); b != "" {
		user, pass, _ := strings.Cut(b, ":")
		req.SetBasicAuth(user, pass)
	}
	if t := o.str("bearer", ""); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	return req, nil
}

// httpAssertions checks the status and the body against expect=,
// keyword=, absent=, keyword-regex= and json-path=.
func httpAssertions(r Result, o opts, status int, data []byte) Result {
	sm, serr := parseStatus(o.str("expect", ""))
	if serr != nil {
		return failKeep(r, ReasonConfig, "%v", serr)
	}
	if !sm.match(status) {
		return failKeep(r, ReasonHTTPStatus, "HTTP %d, expected %s", status, sm.expr)
	}
	var checks []func() (string, bool)
	if kw := o.str("keyword", ""); kw != "" {
		checks = append(checks, func() (string, bool) {
			if !strings.Contains(string(data), kw) {
				return fmt.Sprintf("keyword %q not found in the response", kw), false
			}
			return "", true
		})
	}
	if kw := o.str("absent", ""); kw != "" {
		checks = append(checks, func() (string, bool) {
			if strings.Contains(string(data), kw) {
				return fmt.Sprintf("unwanted text %q found in the response", kw), false
			}
			return "", true
		})
	}
	if re, rerr := regexpOpt(o, "keyword-regex"); rerr != nil {
		return failKeep(r, ReasonConfig, "%v", rerr)
	} else if re != nil {
		checks = append(checks, func() (string, bool) {
			if !re.Match(data) {
				return fmt.Sprintf("response does not match %s", re), false
			}
			return "", true
		})
	}
	if jp := o.str("json-path", ""); jp != "" {
		checks = append(checks, func() (string, bool) {
			return checkJSON(data, jp, o)
		})
	}
	extra, anyMatch, perr := parseAssertions(assertHTTP, o)
	if perr != nil {
		return failKeep(r, ReasonConfig, "%v", perr)
	}
	for _, a := range extra {
		a := a
		checks = append(checks, func() (string, bool) {
			return evalHTTPAssertion(a, data)
		})
	}
	if msg, good := combineChecks(anyMatch, checks); !good {
		return failKeep(r, ReasonAssertFailed, "%s", msg)
	}
	if jp := primaryJSONPath(o); jp != "" {
		// A number there is the value the monitor's rules judge.
		if f, ok := jsonNumber(data, jp); ok {
			if r.Metrics == nil {
				r.Metrics = map[string]float64{}
			}
			r.Metrics["value"] = f
		}
	}
	if o.has("app") {
		return appAssertions(r, o, data)
	}
	return r
}

func serverName(hostOpt string) string {
	if hostOpt != "" {
		if h, _, err := net.SplitHostPort(hostOpt); err == nil {
			return h
		}
		return hostOpt
	}
	return ""
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// failKeep turns a result into a failure while keeping evidence and metrics.
func failKeep(r Result, reason, format string, args ...any) Result {
	r.Vote, r.Reason, r.Detail = VoteFail, reason, oneLine(fmt.Sprintf(format, args...))
	return r
}

func httpError(err error, o opts) Result {
	var ce *tls.CertificateVerificationError
	var ue x509.UnknownAuthorityError
	var he x509.HostnameError
	var ie x509.CertificateInvalidError
	switch {
	case errors.As(err, &ue):
		return fail(ReasonTLS, "certificate rejected: not issued by a trusted authority (self-signed?)")
	case errors.As(err, &he):
		return fail(ReasonTLS, "certificate rejected: issued for another name (%s)", certNames(he.Certificate))
	case errors.As(err, &ie):
		switch ie.Reason {
		case x509.Expired:
			if c := ie.Cert; c != nil && time.Now().Before(c.NotBefore) {
				return fail(ReasonTLS, "certificate rejected: not valid yet")
			}
			return fail(ReasonTLS, "certificate rejected: expired")
		default:
			return fail(ReasonTLS, "certificate rejected: not valid for this use")
		}
	case errors.As(err, &ce):
		return fail(ReasonTLS, "certificate rejected")
	case strings.Contains(err.Error(), "tls:"), strings.Contains(err.Error(), "remote error"):
		return fail(ReasonTLS, "TLS handshake failed (no common protocol or the server refused)")
	}
	var tr tooManyRedirects
	if errors.As(err, &tr) {
		return fail(ReasonProtoError, "too many redirects (%v)", tr)
	}
	return classify(err, false, o)
}

// certNames lists the names a certificate is for, briefly.
func certNames(c *x509.Certificate) string {
	if c == nil {
		return "?"
	}
	names := c.DNSNames
	if len(names) == 0 && c.Subject.CommonName != "" {
		names = []string{c.Subject.CommonName}
	}
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	if len(names) > 3 {
		names = append(names[:3], "…")
	}
	if len(names) == 0 {
		return "?"
	}
	return strings.Join(names, ", ")
}

// certWindow is how many days before its end a certificate makes the check
// degraded, and how many before it fails; 0 is never. Thresholds the
// monitor does not set itself are at most a quarter and an eighth of the
// certificate's life: one of 90 days is renewed when 30 are left, so that
// a warning at 62 would stand most of the time and mean nothing.
func certWindow(s Spec, leaf *x509.Certificate) (warn, crit float64) {
	life := leaf.NotAfter.Sub(leaf.NotBefore).Hours() / 24
	days := func(key string, share float64) float64 {
		n, _ := opts(s.Opts).intOpt(key, 0, 0, 3650)
		if life > 0 && slices.Contains(s.Defaulted, key) {
			return min(float64(n), life*share)
		}
		return float64(n)
	}
	return days("cert-days", 1.0/4), days("cert-critical-days", 1.0/8)
}

// certDays fails the check when the certificate is inside the critical
// window; certAnnotate marks it degraded inside the warning window.
func certDays(r Result, s Spec, leaf *x509.Certificate, now time.Time) (Result, bool) {
	days := leaf.NotAfter.Sub(now).Hours() / 24
	warn, crit := certWindow(s, leaf)
	r.Metrics["cert.days"], r.Metrics["cert.warn"], r.Metrics["cert.critical"] = days, warn, crit
	if days < 0 {
		// Only reachable with insecure=yes (verification would refuse it):
		// skipping verification must not hide an expired certificate.
		return failKeep(r, ReasonTLS, "certificate expired %.0f days ago", -days), true
	}
	if crit > 0 && days < crit {
		return failKeep(r, ReasonTLS, "certificate expires in %.0f days (critical below %.0f)", days, crit), true
	}
	return r, false
}

func certAnnotate(r Result, s Spec, leaf *x509.Certificate, now time.Time) Result {
	days := leaf.NotAfter.Sub(now).Hours() / 24
	if warn, _ := certWindow(s, leaf); warn > 0 && days < warn {
		r.Degraded = true
		r.Detail = oneLine(fmt.Sprintf("%s; certificate expires in %.0f days", r.Detail, days))
	}
	return r
}

// requestEvidence records the request without credentials.
func requestEvidence(req *http.Request) []byte {
	var b strings.Builder
	u := *req.URL
	u.User = nil
	fmt.Fprintf(&b, "%s %s\r\n", req.Method, u.RequestURI())
	host := req.Host
	if host == "" {
		host = u.Host
	}
	fmt.Fprintf(&b, "Host: %s\r\n", host)
	for name, vals := range req.Header {
		if isSecretHeader(name) {
			fmt.Fprintf(&b, "%s: ***\r\n", name)
			continue
		}
		for _, v := range vals {
			fmt.Fprintf(&b, "%s: %s\r\n", name, v)
		}
	}
	return []byte(b.String())
}

func isSecretHeader(name string) bool {
	n := strings.ToLower(name)
	return n == "authorization" || n == "cookie" || n == "proxy-authorization" || strings.Contains(n, "token") || strings.Contains(n, "key") || strings.Contains(n, "secret")
}

func responseEvidence(resp *http.Response, body []byte) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\r\n", resp.Proto, resp.Status)
	for name, vals := range resp.Header {
		if strings.EqualFold(name, "Set-Cookie") {
			fmt.Fprintf(&b, "%s: ***\r\n", name)
			continue
		}
		for _, v := range vals {
			fmt.Fprintf(&b, "%s: %s\r\n", name, v)
		}
	}
	b.WriteString("\r\n")
	b.Write(body)
	return []byte(b.String())
}

// statusMatcher matches status codes like "200,301-399".
type statusMatcher struct {
	expr   string
	ranges [][2]int
}

func parseStatus(s string) (statusMatcher, error) {
	if s == "" {
		s = "200-399"
	}
	m := statusMatcher{expr: s}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		lo, hi, isRange := strings.Cut(part, "-")
		a, err1 := strconv.Atoi(lo)
		b := a
		var err2 error
		if isRange {
			b, err2 = strconv.Atoi(hi)
		}
		if err1 != nil || err2 != nil || a < 100 || b > 599 || a > b {
			return m, fmt.Errorf("expect: invalid status %q (use 200 or 200-299)", part)
		}
		m.ranges = append(m.ranges, [2]int{a, b})
	}
	return m, nil
}

func (m statusMatcher) match(code int) bool {
	for _, r := range m.ranges {
		if code >= r[0] && code <= r[1] {
			return true
		}
	}
	return false
}

func regexpOpt(o opts, k string) (*regexp.Regexp, error) {
	v := o.str(k, "")
	if v == "" {
		return nil, nil
	}
	re, err := regexp.Compile(v)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", k, err)
	}
	return re, nil
}

// numExpect is a numeric comparison such as ">100".
type numExpect struct {
	op  string
	val float64
}

func parseNumExpect(s string) (numExpect, error) {
	s = strings.TrimSpace(s)
	for _, op := range []string{">=", "<=", "!=", "==", ">", "<", "="} {
		if rest, ok := strings.CutPrefix(s, op); ok {
			f, err := strconv.ParseFloat(strings.TrimSpace(rest), 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				return numExpect{}, fmt.Errorf("invalid number in %q", s)
			}
			if op == "=" {
				op = "=="
			}
			return numExpect{op, f}, nil
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return numExpect{}, fmt.Errorf("want a comparison like >100, got %q", s)
	}
	return numExpect{"==", f}, nil
}

func (n numExpect) match(x float64) bool {
	switch n.op {
	case ">":
		return x > n.val
	case "<":
		return x < n.val
	case ">=":
		return x >= n.val
	case "<=":
		return x <= n.val
	case "!=":
		return x != n.val
	}
	return x == n.val
}

func (n numExpect) String() string { return n.op + strconv.FormatFloat(n.val, 'f', -1, 64) }
