package notify

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/observation"
)

func groupOf(n int, reason string) *Message {
	h := GroupHost{Name: "10.0.0.5", Total: n}
	for i := range n {
		h.Down = append(h.Down, GroupItem{Monitor: fmt.Sprintf("svc-%03d", i+1), Title: fmt.Sprintf("Service %03d", i+1), Reason: reason})
	}
	m := &Message{Kind: "PROBLEM", Priority: "high", Monitor: "svc-001", Target: "10.0.0.5", Status: "critical", Reason: reason, Count: 1, Max: 3,
		GlobalIncidentID: "g1", DeliveryID: "d1", Time: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC), Duration: time.Minute, Lang: "en", Group: &Group{Hosts: []GroupHost{h}}}
	m.Title = GroupTitle(m)
	return m
}

// What the title says follows from what is known: a machine that does not
// answer is not one whose services refuse the connection.
func TestGroupTitleSaysWhatIsKnown(t *testing.T) {
	part := groupOf(20, "timeout")
	part.Group.Hosts[0].Total = 25
	pending := groupOf(19, "timeout")
	pending.Group.Hosts[0].Total = 20
	pending.Group.Hosts[0].Pending = []GroupItem{{Monitor: "svc-020", Title: "Service 020", Reason: "timeout"}}
	back := groupOf(20, "")
	back.Kind = "RECOVERY"
	back.Group.Hosts[0].Back, back.Group.Hosts[0].Down = back.Group.Hosts[0].Down, nil
	some := groupOf(2, "timeout")
	some.Kind = "REPEAT"
	some.Group.Hosts[0].Total = 20
	some.Group.Hosts[0].Back = make([]GroupItem, 18)
	two := groupOf(20, "timeout")
	two.Group.Hosts = append(two.Group.Hosts, GroupHost{Name: "10.0.0.6", Total: 1, Down: []GroupItem{{Monitor: "x", Title: "x"}}})
	for _, c := range []struct {
		m    *Message
		want string
	}{
		{groupOf(20, "timeout"), "10.0.0.5 does not answer — all 20 services down"},
		{groupOf(20, "conn_refused"), "10.0.0.5 — all 20 services down"},
		{part, "10.0.0.5 — 20 of 25 services down"},
		{pending, "10.0.0.5 does not answer — all 20 services down"},
		{back, "10.0.0.5 — all 20 services are back"},
		{some, "10.0.0.5 — 2 of 20 services still down, 18 are back"},
		{two, "2 hosts — 21 services down"},
	} {
		if title, _ := Render(c.m); !strings.Contains(title, c.want) {
			t.Errorf("title %q, want %q", title, c.want)
		}
	}
}

// Every language has its words for a group, and every service is in it.
func TestGroupInEveryLanguage(t *testing.T) {
	for _, l := range i18n.Langs() {
		m := groupOf(20, "timeout")
		m.Lang = l.Code
		title, body := Render(m)
		if strings.Contains(title+body, "msg.") || strings.Contains(title+body, "{") || strings.Contains(title, "  ") {
			t.Errorf("%s: %q\n%s", l.Code, title, body)
		}
		for i := range 20 {
			if !strings.Contains(body, fmt.Sprintf("Service %03d", i+1)) {
				t.Errorf("%s: service %d is missing", l.Code, i+1)
			}
		}
	}
}

// However many services there are, and whatever their names, the message
// is bounded and says how much it leaves out.
func TestGroupListIsBounded(t *testing.T) {
	m := groupOf(3000, "timeout")
	for i := range m.Group.Hosts[0].Down {
		m.Group.Hosts[0].Down[i].Title = strings.Repeat("x", 5000) + "\x1b[31m"
	}
	m.Group.Hosts[0].Name = strings.Repeat("h", 9000)
	title, body := Render(m)
	if len(title) > 1000 || len(body) > 9000 {
		t.Fatalf("title %d, body %d bytes", len(title), len(body))
	}
	if !strings.Contains(body, "more lines not shown") || strings.Contains(body, "\x1b") {
		t.Fatalf("%q", body[len(body)-300:])
	}
}

// A channel's own template or webhook body that knows nothing of groups
// still tells every service, once.
func TestGroupSurvivesOwnTemplates(t *testing.T) {
	m := groupOf(20, "timeout")
	_, body := textOf(map[string]string{"template": "{{.Name}} {{.StatusText}}"}, m)
	if strings.Count(body, "Service 020") != 1 {
		t.Fatalf("template: %q", body)
	}
	title, body := textOf(map[string]string{"template": `{{.Monitor}}\n{{.GroupText}}`}, m)
	if title != "10.0.0.5" || strings.Count(body, "Service 020") != 1 {
		t.Fatalf("template: %q %q", title, body)
	}
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
	}))
	defer srv.Close()
	send := func(o map[string]string) string {
		o["url"] = srv.URL
		if a := (&Sender{}).Send(t.Context(), Channel{Name: "w", Kind: "webhook", Opts: o}, m); !a.OK {
			t.Fatalf("%v: %+v", o, a)
		}
		return got
	}
	var obj map[string]any
	for _, tpl := range []string{"", `{"who":"{{.Monitor}}"}`} {
		o := map[string]string{}
		if tpl != "" {
			o["body"] = tpl
		}
		obj = nil
		if err := json.Unmarshal([]byte(send(o)), &obj); err != nil || obj["group"] == nil {
			t.Fatalf("%s: %v %s", tpl, err, got)
		}
	}
	if out := send(map[string]string{"body": `{"t":"{{.Text}}"}`}); strings.Contains(out, "group") || strings.Count(out, "Service 020") != 1 {
		t.Fatalf("named already: %s", out)
	}
	if out := send(map[string]string{"body": "who={{.Monitor}}", "content-type": "form"}); !strings.Contains(out, "&group_text="+url.QueryEscape("No response within the timeout (20):")) {
		t.Fatalf("form: %s", out)
	}
	if out := send(map[string]string{"body": "{{.Monitor}} is down", "content-type": "text"}); strings.Count(out, "Service 020") != 1 {
		t.Fatalf("text: %s", out)
	}
}

// The sites' views of a group are one row a site, with how many of its
// services each sees failing.
func TestGroupObservationsAreSummed(t *testing.T) {
	row := func(node, status string) observation.Row {
		return observation.Row{NodeID: node, Status: status, CheckedAt: time.Unix(100, 0)}
	}
	var snaps []*observation.Snapshot
	for i := range 20 {
		b := row("b", "up")
		if i < 3 {
			b.Status = "down"
		}
		c := row("c", "up")
		c.Stale = true
		snaps = append(snaps, &observation.Snapshot{Rows: []observation.Row{row("a", "down"), b, c, row("d", "up")}})
	}
	if got := ObservationText("en", observation.Sum(snaps), "a"); got != "a ✗ 20/20, b ✗ 3/20, c ⊘, d ✓" {
		t.Fatalf("%q", got)
	}
}

// A trimmed group still counts what it does not name.
func TestTrimmedGroupKeepsItsNumbers(t *testing.T) {
	m := groupOf(3000, "timeout")
	m.Group.Trim(500)
	title, body := Render(m)
	if !strings.Contains(title, "all 3000 services down") || len(m.Group.Hosts[0].Down) != 500 || !strings.Contains(body, "more lines not shown") {
		t.Fatalf("%q, %d named\n%s", title, len(m.Group.Hosts[0].Down), body[len(body)-300:])
	}
	if b, _ := json.Marshal(m); len(b) > 60000 {
		t.Fatalf("%d bytes", len(b))
	}
}
