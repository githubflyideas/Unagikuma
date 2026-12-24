package probe

import (
	"context"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

// judgePing runs a verdict through the monitor's value rules, as the
// engine does.
func judgePing(t *testing.T, o opts, rtts []time.Duration, count int) (Result, valuerule.Level) {
	t.Helper()
	r := pingVerdict(rtts, count, "", o)
	rules, err := valuerule.ParseWith(func(k string) string { return o.str(k, "") }, ValueUnit(Spec{Type: "PING", Opts: o}), nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := &valuerule.Tracker{Rules: rules}
	return r, tr.Observe(time.Now(), r.Metrics).Level
}

func msList(v ...int) []time.Duration {
	out := make([]time.Duration, len(v))
	for i, x := range v {
		out[i] = time.Duration(x) * time.Millisecond
	}
	return out
}

// value=loss judges the share of lost requests by warn= and crit=; a
// value exactly at a limit does not cross it (6 of 20 is 30%, not more).
func TestPingLossWarnCrit(t *testing.T) {
	o := opts{"value": "loss", "warn": "10%", "crit": "30%", "count": "20"}
	for _, tc := range []struct {
		lost int
		want valuerule.Level
	}{{0, valuerule.OK}, {2, valuerule.OK}, {3, valuerule.Warn}, {6, valuerule.Warn}, {7, valuerule.Crit}, {19, valuerule.Crit}} {
		r, lvl := judgePing(t, o, make([]time.Duration, 20-tc.lost), 20)
		if lvl != tc.want {
			t.Errorf("lost %d: level %v, want %v (value %v)", tc.lost, lvl, tc.want, r.Metrics["value"])
		}
		if r.Metrics["value"] != float64(tc.lost*5) {
			t.Errorf("lost %d: value %v, want %d", tc.lost, r.Metrics["value"], tc.lost*5)
		}
	}
}

// value=jitter judges the mean absolute difference of consecutive round
// trips; with fewer than two replies there is no jitter to judge.
func TestPingJitterWarnCrit(t *testing.T) {
	o := opts{"value": "jitter", "warn": "10ms", "crit": "30ms"}
	for _, tc := range []struct {
		rtts []time.Duration
		want valuerule.Level
	}{
		{msList(10, 10, 10), valuerule.OK},
		{msList(10, 20, 10), valuerule.OK},
		{msList(10, 21, 10), valuerule.Warn},
		{msList(10, 40, 10), valuerule.Warn},
		{msList(10, 41, 10), valuerule.Crit},
	} {
		if _, lvl := judgePing(t, o, tc.rtts, 3); lvl != tc.want {
			t.Errorf("%v: level %v, want %v", tc.rtts, lvl, tc.want)
		}
	}
	r, lvl := judgePing(t, o, msList(10), 3)
	if _, ok := r.Metrics["value"]; ok || lvl != valuerule.Missing {
		t.Errorf("one reply: value %v, level %v; want no value, missing", r.Metrics["value"], lvl)
	}
	if r.Metrics["ping.jitter_ms"] != 0 {
		t.Errorf("one reply: jitter %v", r.Metrics["ping.jitter_ms"])
	}
	if got := jitter(msList(10, 21, 10)); got != 11 {
		t.Errorf("jitter = %v, want 11", got)
	}
}

// value=rtt judges the average round trip.
func TestPingRTTRule(t *testing.T) {
	o := opts{"value": "rtt", "crit": "100ms"}
	if _, lvl := judgePing(t, o, msList(90, 110), 2); lvl != valuerule.OK {
		t.Errorf("avg 100ms: %v", lvl)
	}
	if _, lvl := judgePing(t, o, msList(90, 112), 2); lvl != valuerule.Crit {
		t.Errorf("avg 101ms: %v", lvl)
	}
}

func TestPingRuleOptions(t *testing.T) {
	for _, good := range []map[string]string{
		{"value": "loss", "warn": "10%", "crit": "30%"},
		{"value": "jitter", "warn": "10ms", "crit": "30ms", "for": "5m"},
		{"value": "rtt", "warn": "80ms"},
		{"size": "0"}, {"size": "8"}, {"size": "1400"},
	} {
		if err := Validate(Spec{Type: "PING", Target: "192.0.2.1", Opts: good}); err != nil {
			t.Errorf("%v refused: %v", good, err)
		}
	}
	for _, bad := range []map[string]string{
		{"warn": "10%"},                                 // which number?
		{"value": "util", "warn": "10%"},                // a port's, not a ping's
		{"value": "loss", "warn": "10Mbps"},             // not a percentage
		{"value": "jitter", "warn": "10%"},              // not a time
		{"value": "loss", "warn": "30%", "crit": "10%"}, // crit nearer than warn
		{"size": "4"}, {"size": "-1"}, {"size": "1401"},
	} {
		if err := Validate(Spec{Type: "PING", Target: "192.0.2.1", Opts: bad}); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	if err := Validate(Spec{Type: "HTTP", Target: "http://192.0.2.1/", Opts: map[string]string{"value": "jitter", "json-path": "$.x", "warn": "5"}}); err == nil {
		t.Error("value=jitter accepted on HTTP")
	}
}

// size=0 sends echo requests with no payload; replies are matched by
// identifier and sequence alone.
func TestPingZeroPayloadLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := runPing(ctx, Spec{Type: "PING", Target: "127.0.0.1", Opts: map[string]string{"count": "3", "interval": "20ms", "size": "0", "fallback": "off"}})
	if r.Reason == ReasonPrivilege || r.Reason == ReasonPlatform {
		t.Skip("no ICMP socket here: " + r.Detail)
	}
	if r.Vote != VoteOK || r.Metrics["ping.loss"] != 0 {
		t.Fatalf("size=0: %+v", r)
	}
}
