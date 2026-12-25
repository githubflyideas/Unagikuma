package store

import (
	"testing"
	"time"
)

// Values judged by monitors' rules are kept and read back in order, by the
// definition that produced them.
func TestValueSamples(t *testing.T) {
	s, _, _ := open(t)
	for i := 0; i < 3; i++ {
		s.Value("room", "h1", t0.Add(time.Duration(i)*time.Minute), float64(30+i))
	}
	s.Value("port", "h1", t0, 1e9)
	s.Flush()
	got, err := s.ValueSamples(t0.Add(-time.Hour))
	if err != nil || len(got["room"]["h1"]) != 3 || got["room"]["h1"][2].V != 32 || !got["room"]["h1"][0].At.Equal(t0) || len(got["port"]["h1"]) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if later, _ := s.ValueSamples(t0.Add(90 * time.Second)); len(later["room"]["h1"]) != 1 {
		t.Fatalf("since: %v", later)
	}
}

// What was redefined, deleted or renamed leaves no values behind for a
// later monitor of the same name to take as its reference.
func TestValueSamplesFollowDefinitions(t *testing.T) {
	s, _, _ := open(t)
	if err := s.SyncMonitors([]MonitorDef{{"room", "h1"}, {"port", "h1"}, {"gone", "h1"}}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"room", "port", "gone"} {
		s.Value(n, "h1", t0, 10)
	}
	s.Flush()
	// room is redefined, gone is deleted, port stays.
	if err := s.SyncMonitors([]MonitorDef{{"room", "h2"}, {"port", "h1"}}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.ValueSamples(t0.Add(-time.Hour))
	if len(got["port"]["h1"]) != 1 || len(got["room"]) != 0 || len(got["gone"]) != 0 {
		t.Fatalf("after sync: %v", got)
	}
	// A monitor created again under a deleted name starts empty.
	if err := s.SyncMonitors([]MonitorDef{{"room", "h2"}, {"port", "h1"}, {"gone", "h1"}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ValueSamples(t0.Add(-time.Hour)); len(got["gone"]) != 0 {
		t.Fatalf("inherited: %v", got["gone"])
	}
}

// Each monitor's values stay for as long as its own rule reaches back: a
// comparison with last week finds its reference after a restart, and does
// not keep a week of the values of all others.
func TestValuesAreKeptAsLongAsTheirRuleNeeds(t *testing.T) {
	s, _, _ := open(t)
	for i := range 10 {
		at := t0.Add(-time.Duration(i) * 24 * time.Hour)
		s.Value("weekly", "h", at, 1)
		s.Value("daily", "h", at, 1)
		s.Value("limits", "h", at, 1)
	}
	s.Flush()
	count := func() (n [3]int) {
		got, err := s.ValueSamples(t0.Add(-100 * 24 * time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return [3]int{len(got["weekly"]["h"]), len(got["daily"]["h"]), len(got["limits"]["h"])}
	}
	// Before a configuration is applied nobody knows what is needed.
	if err := s.Prune(Retention{Raw: time.Hour, Events: time.Hour}); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != [3]int{10, 10, 10} {
		t.Fatalf("dropped too early: %v", n)
	}
	s.SetValueSpans(map[string]time.Duration{"weekly": 7*24*time.Hour + 10*time.Minute, "daily": 24*time.Hour + 10*time.Minute})
	if err := s.Prune(Retention{Raw: time.Hour, Events: time.Hour}); err != nil {
		t.Fatal(err)
	}
	if n := count(); n[0] < 8 || n[1] > 2 || n[1] < 1 || n[2] > 1 {
		t.Fatalf("kept %v of ten days", n)
	}
}

// The push tokens of the master's state are taken over as they are: the
// address stays, a changed one replaces the old, and nothing is written when
// nothing changed.
func TestCopyPushTokens(t *testing.T) {
	src, _, _ := open(t)
	dst, _, _ := open(t)
	want := map[string]string{}
	for _, m := range []string{"backup", "nightly"} {
		tok, err := src.PushToken(m)
		if err != nil {
			t.Fatal(err)
		}
		want[m] = tok
	}
	if _, err := dst.CopiedPushToken("backup"); err == nil {
		t.Fatal("an address before anything was copied")
	}
	// The receiving side already gave one of these tokens to another monitor.
	if err := dst.SetPushToken("other", want["nightly"]); err != nil {
		t.Fatal(err)
	}
	names := []string{"backup", "nightly", "neverseen"}
	if err := dst.CopyPushTokens(src, names); err != nil {
		t.Fatal(err)
	}
	for m, tok := range want {
		if got, err := dst.MonitorByPushToken(tok); err != nil || got != m {
			t.Errorf("%s: %q %v", m, got, err)
		}
		if got, _ := dst.PushToken(m); got != tok {
			t.Errorf("%s would show another address", m)
		}
	}
	if tok, _ := src.PushToken("neverseen"); tok != "" {
		if got, _ := dst.MonitorByPushToken(tok); got != "neverseen" {
			t.Error("an address nobody has looked at yet is not known")
		}
	}
	old := want["backup"]
	fresh, err := src.RotatePushToken("backup")
	if err != nil {
		t.Fatal(err)
	}
	if err := dst.CopyPushTokens(src, names); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.MonitorByPushToken(old); err == nil {
		t.Error("the old address still works")
	}
	if got, _ := dst.MonitorByPushToken(fresh); got != "backup" {
		t.Error("the new address does not work")
	}
}
