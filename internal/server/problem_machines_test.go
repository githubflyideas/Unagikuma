package server

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const machinesBind = `$FILE revision=2026110401 interval=1s retry=500ms timeout=300ms attempts=1
$SET engine.first-round-delay=0s suspend.recheck-spread=0s api.login-rate=100/s notify.group-wait=1s
log     IN CHANNEL log
default IN POLICY chain=log
web1    IN TCP 127.0.0.8:1 group=web
web2    IN TCP 127.0.0.8:1 group=web
db1     IN TCP 127.0.0.8:1 group=db device=payroll-db
off     IN TCP 127.0.0.8:1 group=web disabled=yes
far     IN TCP 127.0.0.9:1 group=web
`

type machineList struct {
	Items []struct {
		ID      int64
		Monitor string
		State   struct {
			Acked bool
		}
	}
	Machines []struct {
		ID, Name string
		Total    int
		Monitors []string
	}
}

// The list of problems says which of them are on one machine, and how many
// services that machine has. An account limited to groups learns neither
// the name another group gave the machine nor how many services it has
// there.
func TestProblemsNameTheirMachine(t *testing.T) {
	admin := newEnv(t, machinesBind, nil)
	admin.setup()
	admin.register()
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "alice", "password": "secret123", "role": "operator", "groups": []string{"web"}}, nil); c != 200 {
		t.Fatalf("create: %d", c)
	}
	alice := admin.loginAs("alice", "secret123")
	list := func(e *env, state string) (l machineList) {
		t.Helper()
		if c := e.do("GET", "/api/v1/incidents?state="+state, nil, &l); c != 200 {
			t.Fatalf("%s: %d", state, c)
		}
		return l
	}
	for end := time.Now().Add(15 * time.Second); len(list(admin, "unhandled").Items) < 4; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%+v", list(admin, "unhandled"))
		}
	}
	// Until the machine has been told in one message: from then on each
	// problem carries the id of that message, and the answer is held to the
	// API's description with it.
	told := func() (n int) {
		var page struct {
			Items []struct {
				State struct{ Group string }
			}
		}
		if c := admin.do("GET", "/api/v1/incidents?state=unhandled", nil, &page); c != 200 {
			t.Fatalf("incidents: %d", c)
		}
		for _, it := range page.Items {
			if it.State.Group != "" {
				n++
			}
		}
		return n
	}
	for end := time.Now().Add(15 * time.Second); told() < 3; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d problems were told together, want 3", told())
		}
	}
	l := list(admin, "unhandled")
	if len(l.Machines) != 1 || l.Machines[0].Name != "payroll-db" || l.Machines[0].Total != 3 || !slices.Equal(l.Machines[0].Monitors, []string{"db1", "web1", "web2"}) {
		t.Fatalf("one machine with three services, one of them alone elsewhere: %+v", l.Machines)
	}
	a := list(alice, "unhandled")
	if len(a.Machines) != 1 || a.Machines[0].Name != "127.0.0.8" || a.Machines[0].Total != 2 || !slices.Equal(a.Machines[0].Monitors, []string{"web1", "web2"}) {
		t.Fatalf("alice sees %+v", a.Machines)
	}
	if strings.Contains(a.Machines[0].ID, "payroll") {
		t.Fatalf("the id names it: %q", a.Machines[0].ID)
	}
	if h := list(admin, "all"); len(h.Machines) != 1 || h.Machines[0].ID != l.Machines[0].ID {
		t.Fatalf("history: %+v", h.Machines)
	}

	// The machine is handled as one: acknowledged, and given back.
	var ids []int64
	for _, it := range l.Items {
		if slices.Contains(l.Machines[0].Monitors, it.Monitor) {
			ids = append(ids, it.ID)
		}
	}
	for _, step := range []struct {
		action  string
		handled int
	}{{"ack", 3}, {"unack", 0}} {
		var done struct{ Done int }
		if c := admin.do("POST", "/api/v1/incidents/bulk", map[string]any{"ids": ids, "action": step.action, "comment": "power", "duration_s": 0}, &done); c != 200 || done.Done != 3 {
			t.Fatalf("%s: %d %+v", step.action, c, done)
		}
		if n := len(list(admin, "handled").Items); n != step.handled {
			t.Fatalf("after %s %d are handled", step.action, n)
		}
	}
	// An unknown action is refused whatever it is asked of: also of nothing,
	// and of problems the caller may not act on.
	for who, e := range map[string]*env{"admin": admin, "alice": alice} {
		for what, ids := range map[string][]int64{"some": ids, "none": {}, "one that is not there": {987654}} {
			if c := e.do("POST", "/api/v1/incidents/bulk", map[string]any{"ids": ids, "action": "delete"}, nil); c != 400 {
				t.Errorf("%s, an unknown action on %s: %d", who, what, c)
			}
		}
	}
	// What was not done is said, not left out, whoever asks.
	for who, e := range map[string]*env{"admin": admin, "alice": alice} {
		var part struct {
			Done   int
			Failed map[string]string
		}
		if c := e.do("POST", "/api/v1/incidents/bulk", map[string]any{"ids": []int64{987654}, "action": "ack"}, &part); c != 200 || part.Done != 0 || !strings.Contains(part.Failed["987654"], "not found") {
			t.Errorf("%s: %d %+v", who, c, part)
		}
	}
}
