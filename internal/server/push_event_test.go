package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/store"
)

const pushBind = `@ IN SOA unagikuma. admin.localhost. ( 2026102301 1s 500ms 300ms 2 )
$SET engine.first-round-delay=0s suspend.recheck-spread=0s api.push-rate=100/s%s
backup  IN PUSH period=1h max-age=60s attempts=1
other   IN PUSH period=1h attempts=1
`

// pushEnv starts a server with two push monitors and returns their
// push paths.
func pushEnv(t *testing.T, reopen string) (*env, *env, map[string]string) {
	t.Helper()
	extra := ""
	if reopen != "" {
		extra = " notify.reopen-window=" + reopen
	}
	e := newEnv(t, fmt.Sprintf(pushBind, extra), nil)
	e.setup()
	paths := map[string]string{}
	for _, m := range []string{"backup", "other"} {
		var p struct{ Token, Path string }
		if code := e.do("GET", "/api/v1/monitors/"+m+"/push", nil, &p); code != 200 || p.Token == "" {
			t.Fatalf("push token of %s: %d", m, code)
		}
		paths[m] = p.Path
	}
	return e, &env{t: t, ts: e.ts, c: &http.Client{Timeout: 10 * time.Second}}, paths
}

type pushReply struct {
	OK      bool   `json:"ok"`
	Msg     string `json:"msg"`
	Ignored string `json:"ignored"`
}

func (e *env) push(path string, q url.Values) (int, pushReply) {
	e.t.Helper()
	var r pushReply
	code := e.do("GET", path+"?"+q.Encode(), nil, &r)
	return code, r
}

// status waits until the monitor's row has taken n pushes and returns
// its status.
func (e *env) statusAfter(name string, want string) {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		r, ok := e.app.Engine().Row(name)
		if ok && r.Status == want {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("%s: status %q, want %q", name, r.Status, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func v(kv ...string) url.Values {
	q := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	return q
}

// A push whose seq= is not above the last one taken from its source is
// ignored; sources count apart.
func TestPushSeq(t *testing.T) {
	e, anon, p := pushEnv(t, "")
	b := p["backup"]
	steps := []struct {
		q       url.Values
		ignored bool
		status  string
	}{
		{v("status", "up", "seq", "10"), false, "ok"},
		{v("status", "down", "seq", "9"), true, "ok"},
		{v("status", "down", "seq", "10"), true, "ok"},
		{v("status", "up", "seq", "1", "source", "b"), false, "ok"}, // another source starts low
		{v("status", "down", "seq", "11"), false, "critical"},
		{v("status", "up", "seq", "10"), true, "critical"},
		{v("status", "up", "seq", "12"), false, "ok"},
	}
	for i, s := range steps {
		code, r := anon.push(b, s.q)
		if code != 200 || !r.OK || (r.Ignored != "") != s.ignored {
			t.Fatalf("step %d %v: %d %+v", i, s.q, code, r)
		}
		e.statusAfter("backup", s.status)
	}
	if code, r := anon.push(b, v("seq", "-1")); code != 400 || r.OK {
		t.Fatalf("negative seq: %d %+v", code, r)
	}
}

// ts= against a fixed clock and max-age=60s: 60 s old is fine, 61 s
// fails, an event far ahead of this clock is UNKNOWN.
func TestPushFreshness(t *testing.T) {
	e, anon, p := pushEnv(t, "")
	now := time.Now().Truncate(time.Second)
	e.srv.now = func() time.Time { return now }
	b := p["backup"]
	at := func(d time.Duration) string { return fmt.Sprint(now.Add(-d).Unix()) }
	for _, s := range []struct {
		age    time.Duration
		status string
	}{
		{59 * time.Second, "ok"},
		{60 * time.Second, "ok"},
		{61 * time.Second, "critical"},
		{0, "ok"},
		{120 * time.Second, "critical"},
		{0, "ok"},
		{-3 * time.Second, "ok"}, // within the allowed skew
	} {
		if code, r := anon.push(b, v("status", "up", "ts", at(s.age))); code != 200 || !r.OK {
			t.Fatalf("age %s: %d %+v", s.age, code, r)
		}
		e.statusAfter("backup", s.status)
	}
	if code, _ := anon.push(b, v("status", "up", "ts", now.Add(10*time.Second).Format(time.RFC3339))); code != 200 {
		t.Fatalf("future: %d", code)
	}
	e.statusAfter("backup", "unknown")
	if code, r := anon.push(b, v("ts", "yesterday")); code != 400 || r.OK {
		t.Fatalf("bad ts: %d %+v", code, r)
	}
	// Without max-age= an old event is judged by its status alone.
	if code, _ := anon.push(p["other"], v("status", "up", "ts", at(time.Hour))); code != 200 {
		t.Fatalf("other: %d", code)
	}
	e.statusAfter("other", "ok")
}

// id= dedup, with reopen-window=0s and the default.
func TestPushEventID(t *testing.T) {
	for _, reopen := range []string{"0s", ""} {
		t.Run("reopen="+reopen, func(t *testing.T) {
			e, anon, p := pushEnv(t, reopen)
			b := p["backup"]
			steps := []struct {
				q       url.Values
				ignored bool
				status  string
			}{
				{v("status", "up", "id", "ok-1"), false, "ok"},
				{v("status", "up", "id", "ok-1"), true, "ok"}, // duplicate OK
				{v("status", "down", "id", "f-1"), false, "critical"},
				{v("status", "down", "id", "f-1"), true, "critical"},
				{v("status", "up", "id", "f-1"), true, "critical"}, // same ID turned OK
				{v("status", "up", "id", "ok-2"), false, "ok"},
				{v("status", "down", "id", "f-1"), true, "ok"}, // replay of the old fault
				{v("status", "down", "id", "f-2"), false, "critical"},
			}
			for i, s := range steps {
				code, r := anon.push(b, s.q)
				if code != 200 || !r.OK || (r.Ignored != "") != s.ignored {
					t.Fatalf("step %d %v: %d %+v", i, s.q, code, r)
				}
				e.statusAfter("backup", s.status)
			}
			want := 2
			if reopen == "" {
				want = 1 // the second fault reopens the first incident
			}
			count := func() int {
				var l struct{ Items []struct{ Monitor string } }
				e.do("GET", "/api/v1/incidents?state=all", nil, &l)
				n := 0
				for _, it := range l.Items {
					if it.Monitor == "backup" {
						n++
					}
				}
				return n
			}
			waitUntil(t, func() bool { return count() == want })
			time.Sleep(200 * time.Millisecond)
			if n := count(); n != want {
				t.Fatalf("incidents: %d, want %d", n, want)
			}
		})
	}
}

// What a push URL has taken holds across a restart of the receiver
// (here: its memory dropped, the database kept), and goes when the URL
// is rotated.
func TestPushSeenKept(t *testing.T) {
	e, anon, p := pushEnv(t, "")
	b := p["backup"]
	if code, r := anon.push(b, v("status", "up", "id", "e1", "seq", "5")); code != 200 || r.Ignored != "" {
		t.Fatalf("first: %d %+v", code, r)
	}
	e.srv.pushSeen = pushSeenSet{} // as after a restart
	if _, r := anon.push(b, v("status", "down", "id", "e1")); r.Ignored == "" {
		t.Fatalf("id after restart not kept: %+v", r)
	}
	if _, r := anon.push(b, v("status", "down", "seq", "5")); r.Ignored == "" {
		t.Fatalf("seq after restart not kept: %+v", r)
	}
	var np struct{ Path string }
	if code := e.do("POST", "/api/v1/monitors/backup/push/rotate", nil, &np); code != 200 || np.Path == "" {
		t.Fatalf("rotate: %d", code)
	}
	if _, r := anon.push(np.Path, v("status", "up", "id", "e1", "seq", "1")); r.Ignored != "" || !r.OK {
		t.Fatalf("after rotate: %+v", r)
	}
}

// The stored IDs are bounded: the oldest drops out.
func TestPushSeenBounded(t *testing.T) {
	s := &pushSeen{loaded: true, ids: map[string]bool{}}
	for i := range pushMaxIDs + 10 {
		ev := pushEvent{id: fmt.Sprint("e", i)}
		if why, _ := s.check(ev); why != "" {
			t.Fatalf("%d: %s", i, why)
		}
		s.take(ev)
	}
	if len(s.IDs) != pushMaxIDs || len(s.ids) != pushMaxIDs {
		t.Fatalf("kept %d/%d IDs", len(s.IDs), len(s.ids))
	}
	if why, _ := s.check(pushEvent{id: "e0"}); why != "" {
		t.Fatal("the oldest ID is still kept")
	}
	if why, _ := s.check(pushEvent{id: fmt.Sprint("e", pushMaxIDs+9)}); why == "" {
		t.Fatal("the newest ID is not kept")
	}
	for i := range pushMaxSources {
		s.take(pushEvent{source: fmt.Sprint("s", i), seq: 1, hasSeq: true})
	}
	if _, full := s.check(pushEvent{source: "one-more", seq: 1, hasSeq: true}); !full {
		t.Fatal("sources not bounded")
	}
}

// Isolation: a push URL drives only its own monitor; a token for another
// monitor, a rotated token or an unknown one is refused and audited,
// aggregated, without the token.
func TestPushRejected(t *testing.T) {
	e, anon, p := pushEnv(t, "")
	e.srv.pushRej.mu.Lock()
	e.srv.pushRej.window = 200 * time.Millisecond
	e.srv.pushRej.mu.Unlock()
	if code, _ := anon.push(p["backup"], v("status", "up")); code != 200 {
		t.Fatalf("backup up: %d", code)
	}
	e.statusAfter("backup", "ok")
	// other's legitimate fault: other fails, backup stays OK.
	if code, _ := anon.push(p["other"], v("status", "down", "monitor", "other")); code != 200 {
		t.Fatalf("other down: %d", code)
	}
	e.statusAfter("other", "critical")
	// other's URL aimed at backup: refused, backup unchanged.
	if code, r := anon.push(p["other"], v("status", "down", "monitor", "backup")); code != 403 || r.OK {
		t.Fatalf("misdirected: %d %+v", code, r)
	}
	e.statusAfter("backup", "ok")
	// A rotated (revoked) token and an unknown one.
	old := p["backup"]
	var np struct{ Path string }
	if code := e.do("POST", "/api/v1/monitors/backup/push/rotate", nil, &np); code != 200 {
		t.Fatalf("rotate: %d", code)
	}
	if code, _ := anon.push(old, v("status", "down")); code != 404 {
		t.Fatalf("revoked token: %d", code)
	}
	for range 5 {
		if code, _ := anon.push("/api/push/not-a-token", v("status", "down")); code != 404 {
			t.Fatalf("unknown token: %d", code)
		}
	}
	// backup's own fault, on its new URL.
	if code, _ := anon.push(np.Path, v("status", "down", "monitor", "backup")); code != 200 {
		t.Fatalf("backup down: %d", code)
	}
	e.statusAfter("backup", "critical")

	var all []store.AuditEntry
	waitUntil(t, func() bool {
		all, _ = e.app.Store().AuditLog(store.AuditQuery{Action: "push.reject", Limit: 100})
		total := 0
		for _, a := range all {
			n, _ := a.Detail["count"].(float64)
			if n == 0 {
				if i, ok := a.Detail["count"].(int); ok {
					n = float64(i)
				}
			}
			total += int(n)
		}
		return total == 7
	})
	if len(all) > 3 {
		t.Fatalf("%d audit entries for 7 refusals: not aggregated", len(all))
	}
	reasons := ""
	for _, a := range all {
		reasons += fmt.Sprint(a.Detail["rejects"])
	}
	for _, want := range []string{"wrong_monitor", "unknown_token"} {
		if !strings.Contains(reasons, want) {
			t.Fatalf("no %s in %s", want, reasons)
		}
	}
	for _, tok := range []string{strings.TrimPrefix(old, "/api/push/"), strings.TrimPrefix(p["other"], "/api/push/"), "not-a-token"} {
		if strings.Contains(reasons, tok) {
			t.Fatalf("a token is in the audit log: %s", reasons)
		}
	}
}

// The Uptime Kuma URL with no new parameters works as before.
func TestPushLegacy(t *testing.T) {
	e, anon, p := pushEnv(t, "")
	if code, r := anon.push(p["backup"], v("status", "up", "msg", "done", "ping", "12")); code != 200 || !r.OK || r.Ignored != "" {
		t.Fatalf("legacy up: %d %+v", code, r)
	}
	e.statusAfter("backup", "ok")
	if code, r := anon.push(p["backup"], v("status", "down", "msg", "failed")); code != 200 || !r.OK {
		t.Fatalf("legacy down: %d %+v", code, r)
	}
	e.statusAfter("backup", "critical")
	if code := anon.do("POST", p["backup"]+"?status=up", nil, nil); code != 200 {
		t.Fatalf("legacy POST: %d", code)
	}
	e.statusAfter("backup", "ok")
}

// A push of the old URL that is still being handled when the URL is
// rotated cannot write its seq and id back after the rotation deleted
// them: the new URL starts empty, also after a restart.
func TestPushRotateWaitsForAPushInFlight(t *testing.T) {
	e, _, _ := pushEnv(t, "")
	st := e.app.Store()
	set := &e.srv.pushSeen
	inFlight := set.of(st, "backup") // a request past its check, not yet written
	rotated := make(chan error, 1)
	go func() {
		rotated <- set.rotate("backup", func() error { _, err := st.RotatePushToken("backup"); return err })
	}()
	select {
	case err := <-rotated:
		t.Fatalf("the rotation ran while a push of the old URL held its record (err %v)", err)
	case <-time.After(100 * time.Millisecond):
	}
	ev := pushEvent{source: "", seq: 9, hasSeq: true, id: "late"}
	if err := inFlight.save(st, "backup", inFlight.take(ev)); err != nil {
		t.Fatal(err)
	}
	inFlight.mu.Unlock()
	if err := <-rotated; err != nil {
		t.Fatal(err)
	}
	if v, _ := st.Setting(pushSeenKey("backup")); v != "" {
		t.Fatalf("the old URL's seq and id survived the rotation: %s", v)
	}
	fresh := set.of(st, "backup")
	ignored, _ := fresh.check(ev)
	fresh.mu.Unlock()
	if ignored != "" {
		t.Fatalf("the new URL refuses an event of the old one: %s", ignored)
	}
}

// A push of the old URL that resolved its token before the rotation,
// but takes the monitor's record only after it, is refused like an
// unknown token: it neither counts nor writes its seq= and id= into the
// new URL's record.
func TestPushOldTokenBeforeRecordAfterRotation(t *testing.T) {
	e, anon, p := pushEnv(t, "")
	st := e.app.Store()
	var once sync.Once
	e.srv.pushResolved = func() {
		once.Do(func() {
			var np struct{ Path string }
			if code := e.do("POST", "/api/v1/monitors/backup/push/rotate", nil, &np); code != 200 || np.Path == "" {
				t.Errorf("rotate: %d", code)
			}
		})
	}
	if code, r := anon.push(p["backup"], v("status", "down", "seq", "9", "id", "late")); code != 404 {
		t.Fatalf("a push of the old URL resolved before the rotation: %d %+v, want 404", code, r)
	}
	e.srv.pushResolved = nil
	if v, _ := st.Setting(pushSeenKey("backup")); v != "" {
		t.Fatalf("the old URL's seq and id were written into the new URL's record: %s", v)
	}
	if r, ok := e.app.Engine().Row("backup"); ok && r.Status == "critical" {
		t.Fatalf("a push of the old URL was counted after the rotation: %s", r.Status)
	}
	var np struct{ Path string }
	if code := e.do("GET", "/api/v1/monitors/backup/push", nil, &np); code != 200 {
		t.Fatalf("push URL: %d", code)
	}
	if code, r := anon.push(np.Path, v("status", "up", "seq", "1", "id", "late")); code != 200 || !r.OK || r.Ignored != "" {
		t.Fatalf("the new URL refuses an event the old one carried: %d %+v", code, r)
	}
}

// A request that waited for the record while the URL was rotated is
// either handled before the rotation (and its write is then deleted with
// the old URL) or after it, on the new record: never a write of the old
// record after the rotation.
func TestPushWaitingThroughRotation(t *testing.T) {
	for i := 0; i < 20; i++ {
		e, _, _ := pushEnv(t, "")
		st := e.app.Store()
		set := &e.srv.pushSeen
		old := set.of(st, "backup")
		got := make(chan *pushSeen, 1)
		go func() {
			s := set.of(st, "backup")
			_ = s.save(st, "backup", s.take(pushEvent{seq: 7, hasSeq: true}))
			got <- s
			s.mu.Unlock()
		}()
		done := make(chan error, 1)
		go func() {
			done <- set.rotate("backup", func() error { _, err := st.RotatePushToken("backup"); return err })
		}()
		time.Sleep(20 * time.Millisecond)
		old.mu.Unlock()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		s := <-got
		v, _ := st.Setting(pushSeenKey("backup"))
		if s == old && v != "" {
			t.Fatalf("the old record was written after the rotation: %s", v)
		}
		if s != old && v == "" {
			t.Fatal("the new record's write was lost")
		}
	}
}

// A write that fails is tried again with the next event of the URL.
func TestPushSeenWriteRetried(t *testing.T) {
	s := &pushSeen{loaded: true, ids: map[string]bool{}, dirty: true}
	e, _, _ := pushEnv(t, "")
	if err := s.save(e.app.Store(), "backup", false); err != nil || s.dirty {
		t.Fatalf("save after a failed write: err %v, dirty %v", err, s.dirty)
	}
	if v, _ := e.app.Store().Setting(pushSeenKey("backup")); v == "" {
		t.Fatal("nothing written")
	}
}

// Random push tokens from one network are priced as failures of that
// network: each costs a database lookup, so after the burst the network
// is refused before the lookup, whatever token it makes up next.
func TestPushUnknownTokensLimitedPerNetwork(t *testing.T) {
	e := newEnv(t, `@ IN SOA unagikuma. admin.localhost. ( 2026102301 1s 500ms 300ms 2 )
backup  IN PUSH period=1h attempts=1
`, nil)
	e.setup()
	anon := &env{t: t, ts: e.ts, c: &http.Client{Timeout: 10 * time.Second}}
	limited := 0
	for i := 0; i < 40; i++ {
		code, _ := anon.push(fmt.Sprintf("/api/push/made-up-token-%d", i), v("status", "up"))
		if code == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("40 made-up tokens from one address in a row were all looked up")
	}
}

// ping= is a number of milliseconds a sender reports: one that is not a
// finite, non-negative, sane number is refused, not turned into a latency.
func TestPushPingIsBounded(t *testing.T) {
	_, anon, p := pushEnv(t, "")
	for _, bad := range []string{"NaN", "Inf", "-Inf", "-5", "1e300", "abc"} {
		if code, r := anon.push(p["backup"], v("status", "up", "ping", bad)); code != http.StatusBadRequest {
			t.Errorf("ping=%s: %d %+v, want 400", bad, code, r)
		}
	}
	if code, r := anon.push(p["backup"], v("status", "up", "ping", "12.5")); code != 200 || !r.OK {
		t.Fatalf("ping=12.5: %d %+v", code, r)
	}
	if code, r := anon.push(p["backup"], v("status", "up")); code != 200 || !r.OK {
		t.Fatalf("no ping: %d %+v", code, r)
	}
}

// A long message is cut to 200 bytes at a character boundary.
func TestPushMsgCutAtCharacter(t *testing.T) {
	long := strings.Repeat("监", 100) // 300 bytes
	got := pushMsg(long)
	if len(got) > 200 || !utf8.ValidString(got) || got != strings.Repeat("监", 66) {
		t.Fatalf("pushMsg cut %q (%d bytes)", got, len(got))
	}
	if got := pushMsg("a\xffb"); !utf8.ValidString(got) {
		t.Fatalf("invalid UTF-8 kept: %q", got)
	}
}

// Recording refused pushes never waits on the database while holding
// the counter: a write that hangs does not hold up the next refusal.
func TestPushRejectsDoNotWaitOnWrites(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	p := &pushRejects{window: 20 * time.Millisecond, write: func(store.AuditEntry) { <-block }}
	defer p.close()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 50; i++ {
			p.add(pushRejectKey{reason: "unknown_token", token: fmt.Sprint(i)})
			time.Sleep(2 * time.Millisecond)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("refusing a push waited on a write that hangs")
	}
}
