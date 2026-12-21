package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/githubflyideas/unagikuma/internal/store"
)

// A push may carry, besides the Uptime Kuma status=, msg= and ping=:
//
//   - source=  who sends it (several senders may share one push URL);
//   - seq=     a number that grows with every event of that source: an
//     event whose number is not above the last one taken is ignored;
//   - ts=      when the event happened (Unix seconds or RFC 3339): one
//     more than pushFutureSkew ahead of this clock is UNKNOWN, one older
//     than the monitor's max-age= is a failure;
//   - id=      an event ID: an ID already taken is ignored, whatever its
//     status, so a replayed or retried event never counts twice;
//   - monitor= the monitor the sender means: a token of another monitor
//     is refused.
//
// What a push URL has taken (the last seq= of each source and the last
// pushMaxIDs IDs) is kept in the database, so it holds across restarts;
// rotating the push URL clears it.
const (
	pushFutureSkew = 5 * time.Second
	pushMaxIDs     = 1024
	pushMaxSources = 64
	pushMaxIDLen   = 128
)

var pushSourceRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

// pushEvent is what a push says about itself.
type pushEvent struct {
	source string
	seq    uint64
	hasSeq bool
	ts     time.Time
	id     string
}

// parsePushEvent reads source=, seq=, ts= and id=; a value that is set
// but malformed is an error, not ignored.
func parsePushEvent(get func(string) string) (pushEvent, error) {
	var ev pushEvent
	if v := get("source"); v != "" {
		if !pushSourceRe.MatchString(v) {
			return ev, fmt.Errorf("source= is 1 to 64 letters, digits, '.', '_', ':' or '-'")
		}
		ev.source = v
	}
	if v := get("seq"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return ev, fmt.Errorf("seq= is a whole number from 0 to %d", uint64(1<<64-1))
		}
		ev.seq, ev.hasSeq = n, true
	}
	if v := get("ts"); v != "" {
		t, err := parsePushTime(v)
		if err != nil {
			return ev, err
		}
		ev.ts = t
	}
	if v := get("id"); v != "" {
		if len(v) > pushMaxIDLen || strings.IndexFunc(v, func(r rune) bool { return r <= ' ' || r > '~' }) >= 0 {
			return ev, fmt.Errorf("id= is 1 to %d visible ASCII characters", pushMaxIDLen)
		}
		ev.id = v
	}
	return ev, nil
}

// parsePushTime reads Unix seconds (with up to 9 decimals) or RFC 3339.
func parsePushTime(v string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t, nil
	}
	whole, frac, _ := strings.Cut(v, ".")
	sec, err := strconv.ParseInt(whole, 10, 64)
	if err == nil && len(frac) <= 9 && sec >= 0 && sec < 1<<40 {
		ns := int64(0)
		if frac != "" {
			ns, err = strconv.ParseInt((frac + "000000000")[:9], 10, 64)
		}
		if err == nil && ns >= 0 {
			return time.Unix(sec, ns), nil
		}
	}
	return time.Time{}, fmt.Errorf("ts= is Unix seconds or an RFC 3339 time, not %q", v)
}

// pushSeen is what one push monitor has taken.
type pushSeen struct {
	mu     sync.Mutex
	loaded bool
	stale  bool              // the push URL was rotated: a new record replaces this one
	dirty  bool              // the last write failed: the next event writes again
	Seq    map[string]uint64 `json:"seq,omitempty"`
	IDs    []string          `json:"ids,omitempty"` // oldest first
	ids    map[string]bool
}

// pushSeenSet holds a pushSeen per monitor; only monitors with a valid
// push token get one, so it is bounded by the push monitors.
type pushSeenSet struct {
	mu   sync.Mutex
	mons map[string]*pushSeen
}

func pushSeenKey(monitor string) string { return "push_seen:" + monitor }

// of returns the monitor's record, locked; the caller unlocks it.
func (p *pushSeenSet) of(st *store.Store, monitor string) *pushSeen {
	for {
		p.mu.Lock()
		if p.mons == nil {
			p.mons = map[string]*pushSeen{}
		}
		s := p.mons[monitor]
		if s == nil {
			s = &pushSeen{}
			p.mons[monitor] = s
		}
		p.mu.Unlock()
		s.mu.Lock()
		if s.stale {
			// Rotated while this request waited: what it takes belongs
			// to the new URL's record, which starts empty.
			s.mu.Unlock()
			continue
		}
		if !s.loaded {
			if v, err := st.Setting(pushSeenKey(monitor)); err == nil && v != "" {
				_ = json.Unmarshal([]byte(v), s)
			}
			if len(s.IDs) > pushMaxIDs {
				s.IDs = s.IDs[len(s.IDs)-pushMaxIDs:]
			}
			s.ids = make(map[string]bool, len(s.IDs))
			for _, id := range s.IDs {
				s.ids[id] = true
			}
			s.loaded = true
		}
		return s
	}
}

// rotate runs the rotation of a monitor's push URL (which deletes the kept
// record) with no push of the old URL in between: a request that already
// holds the old record finishes, including its write, before rotate
// deletes it, and one that arrives meanwhile waits and then starts the new
// record from what rotate left (nothing).
func (p *pushSeenSet) rotate(monitor string, fn func() error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.mons[monitor]; s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.stale = true
		delete(p.mons, monitor)
	}
	return fn()
}

// save writes the record after take, or again after a failed write.
func (s *pushSeen) save(st *store.Store, monitor string, changed bool) error {
	if !changed && !s.dirty {
		return nil
	}
	b, err := json.Marshal(s)
	if err == nil {
		err = st.SetSetting(pushSeenKey(monitor), string(b))
	}
	// Kept in memory either way; a failed write is tried again with the
	// next event of this URL.
	s.dirty = err != nil
	return err
}

// check says why an event is to be ignored, or "" to take it; full is
// set when a new source would pass pushMaxSources.
func (s *pushSeen) check(ev pushEvent) (ignored string, full bool) {
	if ev.id != "" && s.ids[ev.id] {
		return fmt.Sprintf("event %q was already taken", ev.id), false
	}
	if ev.hasSeq {
		last, ok := s.Seq[ev.source]
		if ok && ev.seq <= last {
			return fmt.Sprintf("seq %d is not after %d", ev.seq, last), false
		}
		if !ok && len(s.Seq) >= pushMaxSources {
			return "", true
		}
	}
	return "", false
}

// take records an event; it reports whether anything changed.
func (s *pushSeen) take(ev pushEvent) bool {
	changed := false
	if ev.hasSeq {
		if s.Seq == nil {
			s.Seq = map[string]uint64{}
		}
		s.Seq[ev.source] = ev.seq
		changed = true
	}
	if ev.id != "" {
		s.IDs = append(s.IDs, ev.id)
		s.ids[ev.id] = true
		if len(s.IDs) > pushMaxIDs {
			delete(s.ids, s.IDs[0])
			s.IDs = append([]string(nil), s.IDs[1:]...)
		}
		changed = true
	}
	return changed
}

// pushTag names a push token in the log without revealing it.
func pushTag(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:4])
}

// pushRejects gathers refused pushes into at most one audit entry per
// window: the first refusal is written at once, the rest of the window
// as one entry with counts when it ends.
type pushRejects struct {
	mu      sync.Mutex
	wg      sync.WaitGroup
	window  time.Duration
	open    bool
	counts  map[pushRejectKey]int
	dropped int
	timer   *time.Timer
	closed  bool
	write   func(store.AuditEntry)
}

type pushRejectKey struct{ reason, token, addr, monitor string }

const pushRejectKeys = 64

func (p *pushRejects) add(k pushRejectKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	if !p.open {
		p.open = true
		p.timer = time.AfterFunc(p.window, p.flush)
		// Written apart from the request and the lock: a busy database
		// must not hold up refusing the next push. One per window.
		e := pushRejectEntry(map[pushRejectKey]int{k: 1}, 0)
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.write(e)
		}()
		return
	}
	if p.counts == nil {
		p.counts = map[pushRejectKey]int{}
	}
	if _, ok := p.counts[k]; !ok && len(p.counts) >= pushRejectKeys {
		p.dropped++
		return
	}
	p.counts[k]++
}

// flush writes what the window gathered and opens the next one, or
// closes the window when it gathered nothing.
func (p *pushRejects) flush() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	if len(p.counts) == 0 && p.dropped == 0 {
		p.open = false
		p.mu.Unlock()
		return
	}
	e := pushRejectEntry(p.counts, p.dropped)
	p.counts, p.dropped = nil, 0
	p.timer = time.AfterFunc(p.window, p.flush)
	p.wg.Add(1)
	p.mu.Unlock()
	defer p.wg.Done()
	// Outside the lock: pushes refused meanwhile are counted, not held up.
	p.write(e)
}

func (p *pushRejects) close() {
	p.mu.Lock()
	p.closed = true
	if p.timer != nil {
		p.timer.Stop()
	}
	p.mu.Unlock()
	p.wg.Wait()
}

func pushRejectEntry(counts map[pushRejectKey]int, dropped int) store.AuditEntry {
	keys := make([]pushRejectKey, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.reason != b.reason {
			return a.reason < b.reason
		}
		if a.token != b.token {
			return a.token < b.token
		}
		if a.addr != b.addr {
			return a.addr < b.addr
		}
		return a.monitor < b.monitor
	})
	var list []map[string]any
	total, target, addr := dropped, "", ""
	for _, k := range keys {
		n := counts[k]
		e := map[string]any{"reason": k.reason, "token": k.token, "count": n}
		if k.addr != "" {
			e["addr"] = k.addr
		}
		if k.monitor != "" {
			e["monitor"] = k.monitor
		}
		list = append(list, e)
		total += n
		target, addr = k.monitor, k.addr
	}
	if len(counts) != 1 {
		target, addr = "", ""
	}
	d := map[string]any{"count": total, "rejects": list}
	if dropped > 0 {
		d["other"] = dropped
	}
	return store.AuditEntry{Actor: "push", Action: "push.reject", Target: target, Detail: d, Addr: addr}
}
