package valuerule

import (
	"strings"
	"testing"
	"time"
)

// A 64-bit counter's rate is worked out on the whole number: above 2^53 a
// float64 cannot hold every value, and a delta of 3 must not read as 4.
func TestCounter64Exact(t *testing.T) {
	tr := rules(t, map[string]string{"value": "in", "crit": "1Gbps"}, "bps")
	now := time.Unix(1_700_000_000, 0)
	obs := func(in uint64) Outcome {
		now = now.Add(8 * time.Second)
		m := map[string]float64{"if.speed_bps": 1e9}
		SetCounter(m, "if.in_octets", in)
		SetCounter(m, "if.out_octets", 0)
		return tr.Observe(now, m)
	}
	cases := []struct {
		from, to uint64
		bps      float64
	}{
		{4294967295, 4294967305, 10},                    // across 2^32
		{9007199254740992, 9007199254740995, 3},         // above 2^53
		{18446744073709551000, 18446744073709551000, 0}, // no traffic
		{1<<63 + 1, 1<<63 + 2, 1},
	}
	for _, c := range cases {
		tr.counters, tr.exact = nil, nil
		if o := obs(c.from); o.Level != Skip {
			t.Fatalf("%d first reading: %+v", c.from, o)
		}
		if o := obs(c.to); o.Level != OK || o.Value != c.bps {
			t.Fatalf("%d -> %d over 8s: got %v (%v), want %v bit/s", c.from, c.to, o.Value, o.Level, c.bps)
		}
	}
}

// A rate that cannot be known is never reported as a number: not on the
// first reading, not across a counter that went back (a restart), and not
// as a utilisation of a port whose speed is unknown. Each says why.
func TestRateUnknown(t *testing.T) {
	tr := rules(t, map[string]string{"value": "util", "crit": "70"}, "%")
	now := time.Unix(1_700_000_000, 0)
	obs := func(in uint64, speed float64) Outcome {
		now = now.Add(time.Minute)
		m := map[string]float64{}
		if speed > 0 {
			m["if.speed_bps"] = speed
		}
		SetCounter(m, "if.in_octets", in)
		SetCounter(m, "if.out_octets", in)
		return tr.Observe(now, m)
	}
	if o := obs(1000, 1e9); o.Level != Skip || o.Sampled || !strings.Contains(o.Detail, "first reading") {
		t.Fatalf("first reading: %+v", o)
	}
	if o := obs(2000, 1e9); o.Level != OK || !o.Sampled {
		t.Fatalf("second reading: %+v", o)
	}
	if o := obs(5, 1e9); o.Level != Skip || o.Sampled || !strings.Contains(o.Detail, "went back") {
		t.Fatalf("counter reset: %+v", o)
	}
	if o := obs(10, 0); o.Level != Skip || o.Sampled || !strings.Contains(o.Detail, "speed") {
		t.Fatalf("no speed: %+v", o)
	}
	// With only warn= the check's own verdict stands: a port that is up is
	// up, whatever its traffic.
	warnOnly := rules(t, map[string]string{"value": "util", "warn": "70"}, "%")
	m := map[string]float64{"if.speed_bps": 1e9}
	SetCounter(m, "if.in_octets", 1)
	SetCounter(m, "if.out_octets", 1)
	if o := warnOnly.Observe(now, m); o.Level != OK || o.Sampled || !strings.Contains(o.Detail, "first reading") {
		t.Fatalf("warn only, first reading: %+v", o)
	}
	// The same for a counter read as the value itself.
	tr = rules(t, map[string]string{"crit": "1000"}, "")
	for i, want := range []string{"first reading", "", "went back"} {
		now = now.Add(10 * time.Second)
		m := map[string]float64{"value.counter": 1}
		SetCounter(m, "value", []uint64{500, 600, 100}[i])
		o := tr.Observe(now, m)
		if want == "" {
			if o.Level != OK || o.Value != 10 {
				t.Fatalf("counter value: %+v", o)
			}
			continue
		}
		if o.Level != Skip || !strings.Contains(o.Detail, want) {
			t.Fatalf("counter value %d: %+v", i, o)
		}
	}
}
