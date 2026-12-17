package server

import (
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// GET /events takes q (a part of a monitor's name or of the event text)
// and since/until (RFC 3339): a bad value is refused, never guessed at,
// and a search never shows a group's member a monitor outside its groups.
func TestEventsSearchAndWindow(t *testing.T) {
	admin, _, bob, _ := isolationEnv(t)
	for _, bad := range []string{
		"q=" + strings.Repeat("x", 65),
		"since=yesterday",
		"until=2026-13-01T00:00:00Z",
		"since=2026-12-02T00:00:00Z&until=2026-12-01T00:00:00Z",
	} {
		if c := admin.do("GET", "/api/v1/events?"+bad, nil, nil); c != 400 {
			t.Errorf("%s: %d, want 400", bad, c)
		}
	}
	// 64 characters are code points, as the OpenAPI maxLength and the
	// search box count them: an emoji is one; the spaces around are not.
	for _, ok := range []string{strings.Repeat("é", 64), strings.Repeat("😀", 64), "  " + strings.Repeat("y", 64) + "  "} {
		if c := admin.do("GET", "/api/v1/events?q="+url.QueryEscape(ok), nil, nil); c != 200 {
			t.Errorf("%d characters %q…: %d, want 200", utf8.RuneCountInString(ok), ok[:8], c)
		}
	}
	if c := admin.do("GET", "/api/v1/events?q="+url.QueryEscape(strings.Repeat("😀", 65)), nil, nil); c != 400 {
		t.Errorf("65 emoji: %d, want 400", c)
	}
	// Events are written in batches: wait for the gateway's first ones.
	for deadline := time.Now().Add(15 * time.Second); len(names(t, admin, "/api/v1/events?monitor=gw", "monitor")) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("no events for gw")
		}
		time.Sleep(100 * time.Millisecond)
	}
	var found struct {
		Items []struct{ Monitor, Message string }
	}
	if c := admin.do("GET", "/api/v1/events?q=GW&limit=500", nil, &found); c != 200 || len(found.Items) == 0 {
		t.Fatalf("q=GW: %d, %d events", c, len(found.Items))
	}
	for _, e := range found.Items {
		if !strings.Contains(strings.ToLower(e.Monitor+" "+e.Message), "gw") {
			t.Fatalf("q=GW found %+v", e)
		}
	}
	// bob sees the db group only: searching for the gateway finds nothing.
	if ms := names(t, bob, "/api/v1/events?q=gw&limit=500", "monitor"); len(ms) != 0 {
		t.Fatalf("bob found %q", ms)
	}
	future := url.QueryEscape(time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	if ms := names(t, admin, "/api/v1/events?monitor=gw&since="+future, "monitor"); len(ms) != 0 {
		t.Fatalf("since in the future found %q", ms)
	}
	if ms := names(t, admin, "/api/v1/events?monitor=gw&until="+future, "monitor"); len(ms) == 0 {
		t.Fatal("until in the future found nothing")
	}
}

// type is a comma-separated list; there are nine event types, so a list of
// more than 20 is refused rather than turned into a query with thousands
// of placeholders.
func TestEventsTypeListIsBounded(t *testing.T) {
	admin, _, _, _ := isolationEnv(t)
	twenty := strings.TrimSuffix(strings.Repeat("STATE,", 20), ",")
	if c := admin.do("GET", "/api/v1/events?type="+twenty, nil, nil); c != 200 {
		t.Errorf("20 types: %d, want 200", c)
	}
	for _, n := range []int{21, 5000} {
		list := strings.TrimSuffix(strings.Repeat("STATE,", n), ",")
		if c := admin.do("GET", "/api/v1/events?type="+list, nil, nil); c != 400 {
			t.Errorf("%d types: %d, want 400", n, c)
		}
	}
}
