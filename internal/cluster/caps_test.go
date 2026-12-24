package cluster

import (
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/probe"
)

// A node only gets the checks it can run; one that announces nothing is
// an older release with the original check types.
func TestConfigFollowsNodeCapabilities(t *testing.T) {
	cfg := &AgentConfig{Hash: "h", Monitors: []AgentMonitor{
		{Name: "web", Probe: probe.Spec{Type: "HTTP"}},
		{Name: "exp", Probe: probe.Spec{Type: "DOMAIN"}},
	}}
	for _, c := range []struct {
		caps []string
		keep []string
	}{
		{nil, nil},
		{[]string{"check:HTTP", "check:DOMAIN"}, []string{"web", "exp"}},
	} {
		p := &peer{caps: capSet(c.caps), cfgReady: make(chan struct{}, 1), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		p.setConfig(cfg)
		var got []string
		for _, m := range p.pending.Monitors {
			got = append(got, m.Name)
		}
		if !slices.Equal(got, c.keep) {
			t.Errorf("caps %v: sent %v, want %v", c.caps, got, c.keep)
		}
		if want := len(cfg.Monitors) - len(c.keep); len(p.status.Unsupported) != want {
			t.Errorf("caps %v: unsupported %v", c.caps, p.status.Unsupported)
		}
	}
	if len(cfg.Monitors) != 2 {
		t.Fatal("filtering changed the shared config")
	}
	for _, c := range LocalCaps() {
		if !capSet(LocalCaps())[c] {
			t.Fatal(c)
		}
	}
}

// What a node says it cannot read comes from a peer: the list, each name and
// the reason are bounded, and hold no control characters.
func TestLeftIsBounded(t *testing.T) {
	var l []string
	for range 5000 {
		l = append(l, strings.Repeat("é\n", 5000))
	}
	got := clipLeft(l)
	if len(got) != MaxLeft || len(got[0]) > maxLeftLen || strings.ContainsAny(got[0], "\n") {
		t.Fatal(len(got), len(got[0]))
	}
	if !utf8.ValidString(got[0]) || !utf8.ValidString(clip("ab\xff\x1b[31m", 9)) || clip("ab\x1b", 9) != "ab" {
		t.Fatal("not clean text")
	}
}

// The ways a node misses something are shown as one list, each name
// once, and end when their cause ends.
func TestUnsupportedJoinsItsCauses(t *testing.T) {
	p := &peer{skipped: []string{"a", "b"}, left: []string{"b", "c"}}
	p.unsupported()
	if !slices.Equal(p.status.Unsupported, []string{"a", "b", "c"}) {
		t.Fatal(p.status.Unsupported)
	}
	p.skipped, p.left = nil, nil
	if p.unsupported(); p.status.Unsupported != nil {
		t.Fatal(p.status.Unsupported)
	}
}
