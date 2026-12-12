package web

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

// The Overview's headline, the sidebar badge and the Needs attention list
// count the same set: the unhandled incidents. A monitor that cannot be
// judged (UNKNOWN) has no incident, so it is named apart in the headline
// and never counted as a problem; the public status page, which has no
// incidents, counts the monitors that are critical or degraded and names
// UNKNOWN apart too. The module is loaded through a file URL, which Windows
// needs (a bare D: path is not a URL node accepts).
func TestHeadlineCountsAgreeWithBadge(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	file, err := filepath.Abs("ui/js/tally.js")
	if err != nil {
		t.Fatal(err)
	}
	script := `import('node:url').then(u => import(u.pathToFileURL(process.argv[1]).href)).then(m => {
  const cases = JSON.parse(process.argv[2]);
  console.log(JSON.stringify(cases.map(c => m.tallyOf(c.counts, c.own))));
})`
	type tally struct {
		Problems, Handled, Confirming, Unknown, Paused, Total, Pending int
	}
	for _, c := range []struct {
		name   string
		counts map[string]int
		own    map[string]int
		want   tally
	}{
		{"3 unhandled and an unknown gateway: 3 problems, 1 apart",
			map[string]int{"total": 10, "ok": 4, "critical": 2, "degraded": 1, "unknown": 1, "paused": 2},
			map[string]int{"unhandled": 3}, tally{Problems: 3, Unknown: 1, Paused: 2, Total: 10}},
		{"only unknown: no problem at all",
			map[string]int{"total": 5, "ok": 4, "unknown": 1},
			map[string]int{"unhandled": 0}, tally{Unknown: 1, Total: 5}},
		{"all failing are taken on",
			map[string]int{"total": 5, "ok": 3, "critical": 2},
			map[string]int{"unhandled": 0}, tally{Handled: 2, Total: 5}},
		{"failing but not confirmed yet",
			map[string]int{"total": 5, "ok": 4, "critical": 1},
			map[string]int{"unhandled": 0, "confirming": 1}, tally{Confirming: 1, Total: 5}},
		{"public status page: critical and degraded, unknown apart",
			map[string]int{"total": 6, "ok": 2, "critical": 1, "degraded": 2, "unknown": 1},
			nil, tally{Problems: 3, Unknown: 1, Total: 6}},
	} {
		in, _ := json.Marshal([]any{map[string]any{"counts": c.counts, "own": c.own}})
		out, err := exec.Command(node, "--input-type=module", "-e", script, file, string(in)).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", c.name, err, out)
		}
		var got []tally
		if err := json.Unmarshal(out, &got); err != nil || len(got) != 1 {
			t.Fatalf("%s: unreadable %q: %v", c.name, out, err)
		}
		if got[0] != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got[0], c.want)
		}
	}
}
