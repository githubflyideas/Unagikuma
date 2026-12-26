package notify

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/i18n"
)

// Group is what a message says that stands for several monitors at once:
// the services of a machine that failed together, or of several machines
// that failed in the same moment.
type Group struct {
	Hosts []GroupHost `json:"hosts"`
}

// GroupHost is one machine of a group.
type GroupHost struct {
	Name string `json:"name"`
	// Total is how many monitors check this machine (those the message's
	// policy covers); Down of them fail, Pending fail but are still being
	// confirmed, Back are the ones that failed and are fine again.
	Total   int         `json:"total"`
	Down    []GroupItem `json:"down,omitempty"`
	Pending []GroupItem `json:"pending,omitempty"`
	Back    []GroupItem `json:"back,omitempty"`
	// How many more there are than the lists name (see Trim).
	DownMore    int `json:"down_more,omitempty"`
	PendingMore int `json:"pending_more,omitempty"`
	BackMore    int `json:"back_more,omitempty"`
}

func (h *GroupHost) down() int    { return len(h.Down) + h.DownMore }
func (h *GroupHost) pending() int { return len(h.Pending) + h.PendingMore }
func (h *GroupHost) back() int    { return len(h.Back) + h.BackMore }

// Trim keeps the first n services of a group and counts the rest: a
// message is stored and sent as a whole, whatever the size of the failure.
func (g *Group) Trim(n int) {
	for i := range g.Hosts {
		h := &g.Hosts[i]
		for _, l := range []struct {
			items *[]GroupItem
			more  *int
		}{{&h.Down, &h.DownMore}, {&h.Pending, &h.PendingMore}, {&h.Back, &h.BackMore}} {
			keep := min(len(*l.items), n)
			*l.more += len(*l.items) - keep
			*l.items = (*l.items)[:keep:keep]
			n -= keep
		}
	}
}

// GroupItem is one monitor of a group.
type GroupItem struct {
	Monitor string `json:"monitor"`
	Title   string `json:"title"`
	Reason  string `json:"reason,omitempty"`
}

const (
	groupListCap  = 6000 // characters of the list of services
	groupTitleCap = 120
)

func (g *Group) count() (down, back int) {
	for _, h := range g.Hosts {
		down += h.down()
		back += h.back()
	}
	return down, back
}

// Monitors names every monitor of the group.
func (g *Group) Monitors() []string {
	var out []string
	for _, h := range g.Hosts {
		for _, l := range [][]GroupItem{h.Down, h.Pending, h.Back} {
			for _, it := range l {
				out = append(out, it.Monitor)
			}
		}
	}
	return out
}

// GroupTitle says in one line what happened to the machines of a message:
// "10.0.0.5 — all 20 services down".
func GroupTitle(m *Message) string {
	down, back := m.Group.count()
	if len(m.Group.Hosts) != 1 {
		n := len(m.Group.Hosts)
		switch {
		case m.Kind == "RECOVERY":
			return i18n.T(m.Lang, "msg.group.hosts_back", "hosts", n, "n", back)
		case back > 0:
			return i18n.T(m.Lang, "msg.group.hosts_part", "hosts", n, "n", down, "back", back)
		}
		return i18n.T(m.Lang, "msg.group.hosts_down", "hosts", n, "n", down)
	}
	h := m.Group.Hosts[0]
	name := sanitize(h.Name, groupTitleCap)
	switch {
	case m.Kind == "RECOVERY":
		return i18n.T(m.Lang, "msg.group.back", "host", name, "n", back)
	case back > 0:
		return i18n.T(m.Lang, "msg.group.part", "host", name, "n", down, "total", max(h.Total, down+back), "back", back)
	case down+h.pending() < h.Total:
		return i18n.T(m.Lang, "msg.group.down", "host", name, "n", down, "total", h.Total)
	case silent(h):
		return i18n.T(m.Lang, "msg.group.silent", "host", name, "n", down+h.pending())
	}
	return i18n.T(m.Lang, "msg.group.down_all", "host", name, "n", down+h.pending())
}

// silent reports whether nothing on a machine answered at all: a refused
// connection or a wrong answer still comes from a machine that runs.
func silent(h GroupHost) bool {
	for _, l := range [][]GroupItem{h.Down, h.Pending} {
		for _, it := range l {
			switch it.Reason {
			case "timeout", "host_unreachable", "filtered":
			default:
				return false
			}
		}
	}
	return true
}

// GroupList names every service of a message, machine by machine and
// cause by cause.
func GroupList(m *Message) string {
	var lines []string
	for _, h := range m.Group.Hosts {
		if len(m.Group.Hosts) > 1 {
			lines = append(lines, "", sanitize(h.Name, groupTitleCap)+" — "+fmt.Sprintf("%d/%d", h.down()+h.pending(), max(h.Total, h.down()+h.pending())))
			if m.Kind == "RECOVERY" {
				lines[len(lines)-1] = sanitize(h.Name, groupTitleCap)
			}
		}
		var reasons []string
		for _, it := range h.Down {
			if !slices.Contains(reasons, it.Reason) {
				reasons = append(reasons, it.Reason)
			}
		}
		for _, r := range reasons {
			var of []GroupItem
			for _, it := range h.Down {
				if it.Reason == r {
					of = append(of, it)
				}
			}
			what := i18n.T(m.Lang, "status.critical")
			if r != "" {
				what = i18n.T(m.Lang, "reason."+r)
			}
			lines = section(lines, what, of)
		}
		lines = more(lines, h.DownMore, m.Lang)
		lines = more(section(lines, i18n.T(m.Lang, "msg.group.pending"), h.Pending), h.PendingMore, m.Lang)
		lines = more(section(lines, i18n.T(m.Lang, "msg.group.back_list"), h.Back), h.BackMore, m.Lang)
	}
	return cutLines(strings.TrimPrefix(strings.Join(lines, "\n"), "\n"), cmp.Or(m.listCap, groupListCap), m.Lang)
}

func section(lines []string, what string, items []GroupItem) []string {
	if len(items) == 0 {
		return lines
	}
	lines = append(lines, fmt.Sprintf("%s (%d):", what, len(items)))
	for _, it := range items {
		lines = append(lines, "· "+sanitize(firstOf(it.Title, it.Monitor), groupTitleCap))
	}
	return lines
}

func more(lines []string, n int, lang string) []string {
	if n == 0 {
		return lines
	}
	return append(lines, i18n.T(lang, "msg.cut", "n", n))
}

// cutLines keeps the lines that fit in n characters and says how many do
// not.
func cutLines(s string, n int, lang string) string {
	lines, used := strings.Split(s, "\n"), 0
	for i, l := range lines {
		if used += len([]rune(l)) + 1; used > n {
			return strings.Join(append(lines[:i:i], i18n.T(lang, "msg.cut", "n", len(lines)-i)), "\n")
		}
	}
	return s
}

// renderGroup renders a message about several monitors.
func renderGroup(m *Message, icon, head string) (title, body string) {
	lang := m.Lang
	title = strings.TrimSpace(icon + " " + head + i18n.T(lang, "msg.title_plain", "kind", i18n.T(lang, "msg.kind."+m.Kind), "title", GroupTitle(m), "monitor", m.Monitor, "status", ""))
	if m.Kind != "RECOVERY" && m.Count > 0 {
		title += countNote(m)
	}
	lines := []string{GroupList(m)}
	if m.Kind == "RECOVERY" {
		lines = append(lines, i18n.N(lang, "msg.down_for", m.Count, "duration", i18n.Duration(m.Duration, lang), "count", m.Count))
	} else {
		lines = append(lines, startedLine(m))
	}
	if m.Body != "" {
		lines = append(lines, sanitize(m.Body, detailCap))
	}
	return title, strings.Join(append(lines, closingLines(m)...), "\n")
}
