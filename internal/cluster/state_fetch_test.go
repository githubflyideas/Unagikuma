package cluster

import (
	"bytes"
	"strings"
	"testing"
)

// TestStateTermHeader: a missing or malformed term from the master is an
// error, never a silent term 0.
func TestStateTermHeader(t *testing.T) {
	for _, h := range []string{"", "x", "-1", "1.5", "7 8", "99999999999999999999999"} {
		if _, err := parseStateTerm(h); err == nil {
			t.Errorf("%q accepted", h)
		}
	}
	if n, err := parseStateTerm(" 42 "); err != nil || n != 42 {
		t.Fatalf("42: %d %v", n, err)
	}
}

// TestStateArchiveCapped: a master that sends more than the cap fills no
// more than the cap and the fetch fails.
func TestStateArchiveCapped(t *testing.T) {
	var w bytes.Buffer
	err := copyState(&w, strings.NewReader(strings.Repeat("a", 101)), 100)
	if err == nil || w.Len() > 100 {
		t.Fatalf("over the cap: %v, wrote %d", err, w.Len())
	}
	w.Reset()
	if err := copyState(&w, strings.NewReader(strings.Repeat("a", 100)), 100); err != nil || w.Len() != 100 {
		t.Fatalf("at the cap: %v, wrote %d", err, w.Len())
	}
}
