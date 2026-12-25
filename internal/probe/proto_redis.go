package probe

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/appprofile"
	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

func respCommand(args ...string) []byte {
	b := []byte("*" + strconv.Itoa(len(args)) + "\r\n")
	for _, a := range args {
		b = append(b, "$"+strconv.Itoa(len(a))+"\r\n"+a+"\r\n"...)
	}
	return b
}

func redisCheck(ctx context.Context, conn net.Conn, o opts, r Result) Result {
	br := bufio.NewReader(conn)
	line := func() (string, error) {
		s, err := readLine(br, lineCap)
		return strings.TrimRight(s, "\r\n"), err
	}
	if pw := o.str("password", ""); pw != "" {
		args := []string{"AUTH", pw}
		if u := o.str("user", ""); u != "" {
			args = []string{"AUTH", u, pw}
		}
		if _, err := conn.Write(respCommand(args...)); err != nil {
			return protoFail(r, "AUTH", err)
		}
		s, err := line()
		if err != nil {
			return protoFail(r, "AUTH", err)
		}
		if !strings.HasPrefix(s, "+") && !strings.HasPrefix(s, "-") {
			return failKeep(r, ReasonProtoError, "not a Redis reply to AUTH: %q", oneLine(s))
		}
		if !strings.HasPrefix(s, "+") {
			return failKeep(r, ReasonAuthError, "Redis refused the login: %s", strings.ToValidUTF8(oneLine(strings.TrimPrefix(s, "-")), "?"))
		}
	}
	if _, err := conn.Write(respCommand("PING")); err != nil {
		return protoFail(r, "PING", err)
	}
	s, err := line()
	if err != nil {
		return protoFail(r, "PING", err)
	}
	switch {
	case s == "+PONG":
	case strings.HasPrefix(s, "-NOAUTH"), strings.HasPrefix(s, "-WRONGPASS"), strings.HasPrefix(s, "-NOPERM"):
		return failKeep(r, ReasonAuthError, "Redis needs a password: %s", strings.TrimPrefix(s, "-"))
	case strings.HasPrefix(s, "-LOADING"):
		return failKeep(r, ReasonAssertFailed, "Redis is loading its dataset")
	case strings.HasPrefix(s, "-"):
		return failKeep(r, ReasonProtoError, "Redis: %s", strings.TrimPrefix(s, "-"))
	default:
		return failKeep(r, ReasonProtoError, "not a Redis reply: %q", s)
	}
	r.Detail = "Redis PONG"
	info := ""
	if redisNeedsInfo(o) {
		// Before ROLE: INFO's reply is read whole, so nothing is left in
		// the reader for the next command.
		if r = redisInfo(conn, br, o, r); r.Vote != VoteOK {
			return r
		}
		info = r.Detail
	}
	got := ""
	if want := strings.ToLower(o.str("role", "")); want != "" {
		var ok bool
		if r, got, ok = redisRole(conn, br, want, info, r); !ok {
			return r
		}
	}
	if got == "sentinel" {
		return r // it holds no keys
	}
	return redisServes(ctx, conn, br, r)
}

// redisRole asks the server for its part and what it says about it: a
// replica whether it is connected to its master, a Sentinel whether the
// masters it watches are up. It returns false when the check ends there.
func redisRole(conn net.Conn, br *bufio.Reader, want, info string, r Result) (Result, string, bool) {
	if _, err := conn.Write(respCommand("ROLE")); err != nil {
		return protoFail(r, "ROLE", err), "", false
	}
	v, err := respScalars(br)
	if err != nil {
		return protoFail(r, "ROLE", err), "", false
	}
	if len(v) == 0 || strings.HasPrefix(v[0], "-") {
		return failKeep(r, ReasonProtoError, "ROLE: unexpected reply %q", strings.Join(v, " ")), "", false
	}
	got := strings.ToLower(v[0])
	if got == "slave" {
		got = "replica"
	}
	if want == "slave" {
		want = "replica"
	}
	if got != want {
		return failKeep(r, ReasonAssertFailed, "Redis role is %s, expected %s", got, want), got, false
	}
	r.Detail = "Redis PONG, role " + got
	if info != "" {
		r.Detail = info + ", role " + got
	}
	switch {
	case got == "replica" && len(v) >= 4: // slave, host, port, state, offset
		master := net.JoinHostPort(v[1], v[2])
		switch state := v[3]; state {
		case "connected":
		case "sync":
			r.Degraded = true
			r.Detail = oneLine(r.Detail + "; it is copying the data of its master " + master)
		default: // connect, connecting, handshake, none
			return failKeep(r, ReasonAssertFailed, "the Redis replica is not connected to its master %s (%s): what it serves is no longer updated", master, state), got, false
		}
	case got == "sentinel":
		return redisSentinel(conn, br, v[1:], r), got, true
	}
	return r, got, true
}

var redisWatched = regexp.MustCompile(`(?m)^master\d+:name=([^,\r\n]{1,200}),status=([a-z_,]{1,60}?),address=([^,\r\n]{1,300}),slaves=(\d{1,6}),sentinels=(\d{1,6})`)

const redisMaxWatched = 8 // masters of one Sentinel that are asked about

// redisSentinel is what a Sentinel says about the masters it watches. An
// account that may not ask leaves the role as the answer.
func redisSentinel(conn net.Conn, br *bufio.Reader, names []string, r Result) Result {
	if _, err := conn.Write(respCommand("INFO", "sentinel")); err != nil {
		return protoFail(r, "INFO", err)
	}
	v, err := respScalars(br)
	if err != nil {
		return protoFail(r, "INFO", err)
	}
	var degraded []string
	var fine []string
	for _, m := range redisWatched.FindAllStringSubmatch(strings.Join(v, "\n"), redisMaxWatched) {
		who := m[1] + " (" + m[3] + ")"
		switch {
		case strings.Contains(m[2], "odown"):
			return failKeep(r, ReasonAssertFailed, "Sentinel: the master %s is down, and no replica has taken its place", who)
		case strings.Contains(m[2], "sdown"):
			degraded = append(degraded, "the master "+who+" does not answer this Sentinel")
		default:
			fine = append(fine, "master "+m[1]+" is "+m[3])
		}
	}
	for _, n := range names[:min(len(names), redisMaxWatched)] {
		if _, err := conn.Write(respCommand("SENTINEL", "CKQUORUM", n)); err != nil {
			return protoFail(r, "SENTINEL", err)
		}
		v, err := respScalars(br)
		if err != nil {
			return protoFail(r, "SENTINEL", err)
		}
		if len(v) > 0 && strings.HasPrefix(v[0], "-NOQUORUM") {
			degraded = append(degraded, "a failed master "+n+" could not be replaced: "+strings.TrimPrefix(v[0], "-NOQUORUM "))
		}
	}
	if len(degraded) > 0 {
		r.Degraded = true
		r.Detail = oneLine(r.Detail + "; " + strings.Join(degraded, "; "))
	} else if len(fine) > 0 {
		r.Detail = oneLine(r.Detail + ", " + strings.Join(fine, ", "))
	}
	return r
}

// redisServesWait is how long a server that has answered PING may take to
// say whether it serves keys. One that does not say has answered already.
const redisServesWait = 500 * time.Millisecond

// redisServes looks a key up. PING is answered by every node, also by one
// of a Redis Cluster that has lost the majority of its masters and refuses
// every command on keys. The key need not exist, nor be on this node.
func redisServes(ctx context.Context, conn net.Conn, br *bufio.Reader, r Result) Result {
	if _, err := conn.Write(respCommand("EXISTS", "unagikuma")); err != nil {
		return r
	}
	end := time.Now().Add(redisServesWait)
	if dl, ok := ctx.Deadline(); ok && dl.Before(end) {
		end = dl
	}
	_ = conn.SetReadDeadline(end)
	s, err := readLine(br, lineCap)
	if err != nil {
		return r
	}
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "-CLUSTERDOWN"):
		return failKeep(r, ReasonAssertFailed, "the Redis Cluster serves nothing: %s", strings.TrimSpace(strings.TrimPrefix(s, "-CLUSTERDOWN")))
	case strings.HasPrefix(s, "-MASTERDOWN"):
		return failKeep(r, ReasonAssertFailed, "the Redis replica serves nothing: %s", strings.TrimSpace(strings.TrimPrefix(s, "-MASTERDOWN")))
	}
	return r // a number, "it is on another node", or an account that may not ask
}

const (
	respMaxItems = 4096      // values of one reply, those inside of others included
	respMaxBytes = 256 << 10 // of all their text
)

// respScalars reads one reply whole and returns the values in it in order,
// whatever they are nested in; an error is one value that begins with "-".
func respScalars(br *bufio.Reader) ([]string, error) {
	var out []string
	size, items := 0, 0
	for left := 1; left > 0; left-- {
		if items++; items > respMaxItems {
			return nil, errors.New("the reply has too many items")
		}
		l, err := readLine(br, lineCap)
		if err != nil {
			return nil, err
		}
		l = strings.TrimRight(l, "\r\n")
		if l == "" {
			return nil, errors.New("not a Redis reply")
		}
		n, _ := strconv.Atoi(l[1:])
		switch l[0] {
		case '*':
			if n > respMaxItems || left+n > respMaxItems {
				return nil, errors.New("the reply has too many items")
			}
			left += max(n, 0)
		case '$':
			if n < 0 {
				out = append(out, "")
				continue
			}
			if size += n; size > respMaxBytes {
				return nil, errors.New("the reply is too long")
			}
			b := make([]byte, n+2)
			if _, err := io.ReadFull(br, b); err != nil {
				return nil, err
			}
			out = append(out, string(b[:n]))
		case '-':
			out = append(out, l)
		default: // +text, :number
			out = append(out, l[1:])
		}
	}
	return out, nil
}

func redisProfile() *appprofile.Profile {
	p, _ := appprofile.Get("redis")
	return p
}

func redisHasNamedRules(o opts) bool {
	return valuerule.HasNamedCond(o.str("warn", "")) || valuerule.HasNamedCond(o.str("crit", ""))
}

func redisNeedsInfo(o opts) bool {
	return o.has("field") || redisHasNamedRules(o)
}

func redisField(o opts) (*appprofile.Field, bool) {
	return redisProfile().Field(o.str("field", ""))
}

// redisInfo sends INFO and turns its reply into the metrics the value
// rules judge ("app.<field>", and "value" for field=).
func redisInfo(conn net.Conn, br *bufio.Reader, o opts, r Result) Result {
	if _, err := conn.Write(respCommand("INFO")); err != nil {
		return protoFail(r, "INFO", err)
	}
	head, err := readLine(br, lineCap)
	if err != nil {
		return protoFail(r, "INFO", err)
	}
	head = strings.TrimRight(head, "\r\n")
	if strings.HasPrefix(head, "-") {
		reason := ReasonProtoError
		if strings.HasPrefix(head, "-NOPERM") || strings.HasPrefix(head, "-NOAUTH") {
			reason = ReasonAuthError
		}
		return failKeep(r, reason, "Redis refused INFO: %s", strings.TrimPrefix(head, "-"))
	}
	n, err := strconv.Atoi(strings.TrimPrefix(head, "$"))
	if !strings.HasPrefix(head, "$") || err != nil || n < 0 || n > 1<<20 {
		return failKeep(r, ReasonProtoError, "INFO: unexpected reply %q", head)
	}
	body := make([]byte, n+2) // the text and its closing CRLF
	if _, err := io.ReadFull(br, body); err != nil {
		return protoFail(r, "INFO", err)
	}
	p := redisProfile()
	vals, err := p.Read(body[:n], appprofile.Select{})
	if err != nil {
		return failKeep(r, ReasonProtoError, "%s", strings.Replace(err.Error(), "this is not the Redis status page", "this is not Redis INFO", 1))
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	for k, x := range vals {
		r.Metrics["app."+k] = x
	}
	if o.has("field") {
		f, ok := redisField(o)
		if ok {
			v, exists := vals[f.Key]
			if !exists {
				return failKeep(r, ReasonAssertFailed, "Redis INFO has no %q (a replica-only field on a master?)", f.Label)
			}
			r.Metrics["value"] = v
			if f.Type == "counter" {
				r.Metrics["value.counter"] = 1
			}
		}
	}
	r.Detail = p.Describe(vals)
	return r
}
