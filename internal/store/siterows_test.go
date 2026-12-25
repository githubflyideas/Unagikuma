package store

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/observation"
)

// A list reads the results of all monitors at once: each is what a question
// for that monitor alone gives, of rows that are written and of rows that
// still wait, and the later of two rows of one site counts.
func TestSiteRowsAreWhatEachMonitorHas(t *testing.T) {
	s, c, _ := open(t)
	see := func(i int, status string) {
		if err := s.RecordSiteObservation(observation.Row{MonitorID: fmt.Sprint("m", i), NodeID: "a", Status: status, CheckedAt: c.now(), IntervalMS: 1000, DefHash: "h"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 5 {
		see(i, "up")
	}
	s.Flush()
	c.t = c.t.Add(time.Second)
	see(1, "down") // waits to be written
	all, err := s.SiteRows("")
	if err != nil || len(all) != 5 {
		t.Fatalf("%d monitors: %v", len(all), err)
	}
	for i := range 6 {
		name := fmt.Sprint("m", i)
		one, err := s.SiteObservationSnapshot(name, "h", []string{"a", "b"}, c.now())
		if err != nil {
			t.Fatal(err)
		}
		if got := SiteSnapshot(all[name], name, "h", []string{"a", "b"}, c.now()); !reflect.DeepEqual(got, one) {
			t.Errorf("%s: %+v, want %+v", name, got, one)
		}
		want := map[int]string{1: "down", 5: "unknown"}[i]
		if want == "" {
			want = "up"
		}
		if one.Rows[0].Status != want || one.Rows[1].Status != "unknown" {
			t.Errorf("%s: %+v", name, one.Rows)
		}
	}
	since := all["m1"][len(all["m1"])-1].StatusSince
	s.Flush()
	after, _ := s.SiteObservationSnapshot("m1", "h", []string{"a"}, c.now())
	if after.Rows[0].Status != "down" || !after.Rows[0].StatusSince.Equal(since) {
		t.Errorf("after it was written: %+v, down since %v", after.Rows[0], since)
	}
}
