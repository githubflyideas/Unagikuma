package schedule

import (
	"testing"
	"time"
)

// A window written as a wall-clock time starts at that time on the day the
// clocks change, in both directions.
func TestDailyWindowKeepsItsWallClockOnDSTDays(t *testing.T) {
	for _, c := range []struct {
		zone  string
		day   [3]int
		start int // minutes after midnight
	}{
		{"America/New_York", [3]int{2026, 3, 8}, 3 * 60},  // 02:00 -> 03:00
		{"America/New_York", [3]int{2026, 11, 1}, 3 * 60}, // 02:00 -> 01:00
		{"Europe/Berlin", [3]int{2026, 3, 29}, 4 * 60},    // 02:00 -> 03:00
		{"Europe/Berlin", [3]int{2026, 10, 25}, 4 * 60},   // 03:00 -> 02:00
		{"Australia/Sydney", [3]int{2026, 10, 4}, 4 * 60}, // 02:00 -> 03:00
		{"Australia/Sydney", [3]int{2026, 4, 5}, 4 * 60},  // 03:00 -> 02:00
	} {
		loc, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Skip("no zone data")
		}
		s := Spec{Daily: true, Start: c.start, Duration: time.Hour}
		y, m, d := c.day[0], time.Month(c.day[1]), c.day[2]
		want := time.Date(y, m, d, c.start/60, c.start%60, 0, 0, loc)
		if st, _, ok := s.Active(want.Add(30*time.Minute), loc); !ok || !st.Equal(want) {
			t.Errorf("%s %v: not active half an hour in (start %v, want %v)", c.zone, c.day, st, want)
		}
		if next, ok := s.Next(time.Date(y, m, d, 0, 0, 0, 0, loc).Add(time.Minute), loc); !ok || !next.Equal(want) {
			t.Errorf("%s %v: next start %v, want %v", c.zone, c.day, next, want)
		}
	}
}
