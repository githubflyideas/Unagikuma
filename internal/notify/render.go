package notify

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/observation"
)

// detailCap bounds remote-controlled text (HTTP bodies, DNS answers, SNMP
// strings) carried into messages.
const detailCap = 512

// depthMark stands in for an absent depth so only its brackets are removed.
const depthMark = "\x00depth\x00"

var emptyBrackets = regexp.MustCompile(`\s*[(（]\s*\x00depth\x00\s*[)）]|\s*\x00depth\x00`)

// sanitize strips control characters (except newlines) and truncates.
func sanitize(s string, n int) string {
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count >= n {
			b.WriteString("…")
			break
		}
		if unicode.IsControl(r) && r != '\n' {
			r = ' '
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

var kindIcons = map[string]string{
	"PROBLEM": "🔴", "REPEAT": "🔴", "REOPEN": "🔴", "RECOVERY": "🟢", "ESCALATE": "🚨",
	"DRILL": "🧪", "TEST": "🧪", "SYSTEM": "⚠️", "DIGEST": "📋", "REPORT": "📊", "CHANGE": "🛠",
}

// Render produces the default title and body of a message in m.Lang,
// with the product name replaced by m.Brand when one is set.
func Render(m *Message) (title, body string) {
	title, body = render(m)
	if b := sanitize(m.Brand, 40); b != "" && b != productName {
		title = strings.ReplaceAll(title, productName, b)
		body = strings.ReplaceAll(body, productName, b)
	}
	return title, body
}

const productName = "Unagikuma"

func render(m *Message) (title, body string) {
	if m.Kind == "STATUS" {
		// A status page's message to its subscribers: their words only.
		return sanitize(m.Title, 200), sanitize(m.Body, 8000)
	}
	head := strings.Join(messagePrefix(m), " ")
	if head != "" {
		head += " "
	}
	switch m.Kind {
	case "SYSTEM", "DIGEST", "REPORT", "TEST", "DRILL", "CHANGE":
		return renderNotice(m, kindIcon(m), head)
	}
	if m.Group != nil {
		return renderGroup(m, kindIcon(m), head)
	}
	return renderMonitor(m, kindIcon(m), head)
}

// kindIcon is the mark at the start of a title.
func kindIcon(m *Message) string {
	icon := kindIcons[m.Kind]
	if m.Priority == "low" && m.Kind != "RECOVERY" {
		icon = "🟡"
	}
	if m.Kind == "SYSTEM" && m.Status == "ok" {
		icon = kindIcons["RECOVERY"] // a system problem that is over
	}
	return icon
}

// messagePrefix are the marks before a title: late, a drill, the site.
func messagePrefix(m *Message) []string {
	var prefix []string
	if m.Delayed > 0 {
		// A real delay under a minute must not truncate to "0 min":
		// it is stated in seconds.
		if m.Delayed < time.Minute {
			prefix = append(prefix, i18n.T(m.Lang, "msg.delayed_s", "seconds", int(m.Delayed.Seconds())))
		} else {
			prefix = append(prefix, i18n.T(m.Lang, "msg.delayed", "minutes", int(m.Delayed.Minutes())))
		}
	}
	if m.DryRun {
		prefix = append(prefix, i18n.T(m.Lang, "msg.drill"))
	}
	// Only a cluster names sites (a single machine sends none), and there
	// every machine is named, the master too, even when it kept the
	// product's own name.
	if m.Site != "" {
		prefix = append(prefix, "["+sanitize(m.Site, 60)+"]")
	}
	return prefix
}

// renderNotice renders a message that is not about one monitor.
func renderNotice(m *Message, icon, head string) (title, body string) {
	lang := m.Lang
	title = fmt.Sprintf("%s %s[Unagikuma] %s", icon, head, sanitize(m.Title, 200))
	body = sanitize(m.Body, 4000)
	if m.Kind == "TEST" && body == "" {
		body = i18n.T(lang, "msg.test_body", "instance", m.Instance)
	}
	if m.Instance != "" && m.Kind != "TEST" {
		body = strings.TrimSpace(body + "\n" + i18n.T(lang, "msg.instance", "instance", m.Instance))
	}
	if m.Site != "" {
		body = strings.TrimSpace(body + "\n" + i18n.T(lang, "msg.site", "site", sanitize(m.Site, 60)))
	}
	return title, body
}

// renderMonitor renders a problem or a recovery of one monitor.
func renderMonitor(m *Message, icon, head string) (title, body string) {
	lang := m.Lang
	status := ""
	if m.Status != "" {
		status = i18n.T(lang, "status."+m.Status)
	}
	tkey := "msg.title"
	if m.Monitor == "" || strings.EqualFold(strings.TrimSpace(m.Title), m.Monitor) || strings.TrimSpace(m.Title) == "" {
		// A monitor without its own title would read "Problem: web (web)".
		tkey = "msg.title_plain"
	}
	t := sanitize(m.Title, 200)
	if strings.TrimSpace(t) == "" {
		t = m.Monitor
	}
	title = strings.TrimSpace(icon + " " + head + i18n.T(lang, tkey, "kind", i18n.T(lang, "msg.kind."+m.Kind), "title", t, "monitor", m.Monitor, "status", status))
	if m.Kind != "RECOVERY" && m.Count > 0 {
		title += countNote(m)
	}
	var lines []string
	if m.Type != "" {
		var check string
		if m.Depth == "" { // no depth: drop its brackets, not ones in the target
			check = i18n.T(lang, "msg.check", "type", m.Type, "target", m.Target, "depth", depthMark)
			check = emptyBrackets.ReplaceAllString(check, "")
		} else {
			check = i18n.T(lang, "msg.check", "type", m.Type, "target", m.Target, "depth", m.Depth)
		}
		lines = append(lines, check)
	}
	if m.Kind == "RECOVERY" {
		if m.Body != "" {
			lines = append(lines, sanitize(m.Body, detailCap))
		}
		lines = append(lines, i18n.N(lang, "msg.down_for", m.Count, "duration", i18n.Duration(m.Duration, lang), "count", m.Count))
	} else {
		lines = append(lines, problemLines(m)...)
	}
	return title, strings.Join(append(lines, closingLines(m)...), "\n")
}

// countNote is "(notification 1 of 3)".
func countNote(m *Message) string {
	if m.Max > 0 {
		return " (" + i18n.T(m.Lang, "msg.count", "count", m.Count, "max", m.Max) + ")"
	}
	return " (" + i18n.T(m.Lang, "msg.count_unlimited", "count", m.Count) + ")"
}

// closingLines are the last lines of a message: what the sites see, where
// to read more and who sent it.
func closingLines(m *Message) (lines []string) {
	lang := m.Lang
	if m.Observations != nil {
		lines = append(lines, i18n.T(lang, "msg.observations", "table", ObservationText(lang, m.Observations, m.Site)))
	}
	if u := m.DetailURL; u != "" {
		lines = append(lines, i18n.T(lang, "msg.details", "url", u))
	}
	if m.Instance != "" {
		lines = append(lines, i18n.T(lang, "msg.instance", "instance", m.Instance))
	}
	if m.Site != "" {
		lines = append(lines, i18n.T(lang, "msg.site", "site", sanitize(m.Site, 60)))
	}
	return lines
}

// problemLines say why a monitor fails and since when.
func problemLines(m *Message) []string {
	lang := m.Lang
	reason := i18n.T(lang, "reason."+m.Reason)
	if d := sanitize(i18n.Detail(lang, m.Detail), detailCap); d != "" && !strings.EqualFold(d, reason) {
		reason += " — " + d // not "timeout — timeout"
	}
	lines := []string{i18n.T(lang, "msg.reason", "reason", reason)}
	lines = append(lines, startedLine(m))
	if m.Body != "" {
		lines = append(lines, sanitize(m.Body, detailCap))
	}
	return lines
}

// startedLine says since when it fails.
func startedLine(m *Message) string {
	start := m.Time.Add(-m.Duration)
	return i18n.T(m.Lang, "msg.started", "time", start.Format("2006-01-02 15:04:05"), "duration", i18n.Duration(m.Duration, m.Lang))
}

// ObservationText is each site's view of a monitor, ✓ normal, ✗ failing,
// ⊘ no recent word. For an alert about a failure, other sites' rows say
// whether they were checked after it began (asked to check at once) or
// are from before it, and how long before: those are the sites' last word,
// not proof either way. For a recovery the same is said of the moment it
// was back: a site that still says ✗ has mostly not checked since. The rows
// are marked (Snapshot.Mark); self is the site sending the alert.
func ObservationText(lang string, s *observation.Snapshot, self string) string {
	var parts []string
	before, after := "msg.obs.before", "msg.obs.after"
	if s.Recovery {
		before, after = "msg.obs.before_back", "msg.obs.after_back"
	}
	for _, r := range s.Rows {
		mark := "?"
		switch {
		case r.Stale:
			mark = "⊘"
		case r.Status == "up":
			mark = "✓"
		case r.Status == "down":
			mark = "✗"
		case r.Status == "paused":
			mark = "⏸"
		}
		p := firstOf(r.Title, r.NodeID) + " " + mark
		if r.Of > 1 && r.Down > 0 && !r.Stale {
			p += fmt.Sprintf(" %d/%d", r.Down, r.Of) // several monitors in one message
		}
		isSelf := r.NodeID == self || (r.Title != "" && r.Title == self)
		if !r.Stale && r.Status != "paused" && !s.Since.IsZero() && !isSelf {
			if r.Before {
				p += " (" + i18n.T(lang, before, "age", i18n.Duration(max((time.Duration(r.BeforeMS)*time.Millisecond).Round(time.Second), time.Second), lang)) + ")"
			} else {
				p += " (" + i18n.T(lang, after) + ")"
			}
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", ")
}
