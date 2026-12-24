package postmortem

import (
	"strings"

	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/notify"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// A report is made to be passed on, so every free-text part of it is
// cleaned before the story is assembled, not only the monitor address
// and the incident detail. Record text from a configuration change is
// left out altogether: it can hold credentials in forms no pattern
// catches, and the audit log remains the administrators' record of it.

func scrubCoverage(c *Coverage) {
	c.Type = notify.ScrubText(c.Type)
	c.Target = notify.ScrubText(c.Target)
	c.Depth = notify.ScrubText(c.Depth)
	c.Policy = notify.ScrubText(c.Policy)
	for i := range c.Nodes {
		c.Nodes[i] = notify.ScrubText(c.Nodes[i])
	}
}

func scrubIncident(inc *store.IncidentRow) {
	inc.Monitor = notify.ScrubText(inc.Monitor)
	inc.Kind = notify.ScrubText(inc.Kind)
	inc.System = notify.ScrubText(inc.System)
	inc.Policy = notify.ScrubText(inc.Policy)
	inc.Title = notify.ScrubText(inc.Title)
	inc.Reason = notify.ScrubText(inc.Reason)
	inc.Detail = notify.ScrubText(inc.Detail)
	inc.AckComment = notify.ScrubText(inc.AckComment)
	for i := range inc.Acks {
		inc.Acks[i].By = notify.ScrubText(inc.Acks[i].By)
		inc.Acks[i].Via = notify.ScrubText(inc.Acks[i].Via)
		inc.Acks[i].Action = notify.ScrubText(inc.Acks[i].Action)
		inc.Acks[i].Comment = notify.ScrubText(inc.Acks[i].Comment)
	}
}

func scrubDecisions(ds []engine.Decision) {
	for i := range ds {
		ds[i].Monitor = notify.ScrubText(ds[i].Monitor)
		ds[i].Kind = notify.ScrubText(ds[i].Kind)
		ds[i].Step = notify.ScrubText(ds[i].Step)
		ds[i].Class = notify.ScrubText(ds[i].Class)
		ds[i].Note = notify.ScrubText(ds[i].Note)
		ds[i].Evidence = scrubMap(ds[i].Evidence)
		for j := range ds[i].Recipients {
			ds[i].Recipients[j] = notify.ScrubText(ds[i].Recipients[j])
		}
		scrubAttempts(ds[i].Receipts)
	}
}

func scrubDeliveries(ds []store.DeliveryRow) {
	for i := range ds {
		ds[i].Site = notify.ScrubText(ds[i].Site)
		ds[i].IntentID = notify.ScrubText(ds[i].IntentID)
		ds[i].Kind = notify.ScrubText(ds[i].Kind)
		scrubAttempts(ds[i].Attempts)
	}
}

func scrubAttempts(as []notify.Attempt) {
	for i := range as {
		as[i].Channel = notify.ScrubText(as[i].Channel)
		as[i].Error = notify.ScrubText(as[i].Error)
		as[i].Response = notify.ScrubText(as[i].Response)
		as[i].Partial = notify.ScrubText(as[i].Partial)
		for j := range as[i].Bounces {
			as[i].Bounces[j].Address = notify.ScrubText(as[i].Bounces[j].Address)
			as[i].Bounces[j].Reason = notify.ScrubText(as[i].Bounces[j].Reason)
		}
	}
}

func scrubAuditEntries(es []store.AuditEntry) {
	for i := range es {
		es[i].Actor = notify.ScrubText(es[i].Actor)
		es[i].Action = notify.ScrubText(es[i].Action)
		es[i].Target = notify.ScrubText(es[i].Target)
		es[i].Area = notify.ScrubText(es[i].Area)
		es[i].Addr = notify.ScrubText(es[i].Addr)
		es[i].Risk = notify.ScrubText(es[i].Risk)
		es[i].Hash = notify.ScrubText(es[i].Hash)
		es[i].Site = notify.ScrubText(es[i].Site)
		es[i].Detail = scrubMap(es[i].Detail)
	}
}

// scrubMap copies a recorded detail map with its texts cleaned. The
// sign-in tag of the client that made a change is hidden; the browser
// or program it used is part of the story.
func scrubMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch {
		case k == "client":
			out[k] = scrubClient(v)
		case secretKey(k) && holdsText(v):
			out[k] = "***"
		case k == "diff":
			out[k] = scrubDiff(v)
		default:
			out[k] = scrubValue(v)
		}
	}
	return out
}

// scrubClient keeps the shape of a recorded client without its
// sign-in tag.
func scrubClient(v any) map[string]any {
	ua := ""
	if m, ok := v.(map[string]any); ok {
		ua, _ = m["ua"].(string)
	}
	return map[string]any{"session": "***", "ua": notify.ScrubText(ua)}
}

// scrubDiff keeps which records changed and how, without the record
// text itself.
func scrubDiff(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				out = append(out, scrubDiffItem(m))
			} else {
				out = append(out, scrubValue(item))
			}
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, 0, len(x))
		for _, m := range x {
			out = append(out, scrubDiffItem(m))
		}
		return out
	case []map[string]string:
		out := make([]map[string]string, 0, len(x))
		for _, m := range x {
			item := make(map[string]string, len(m))
			for k, s := range m {
				if k == "before" || k == "after" {
					continue
				}
				if secretKey(k) {
					item[k] = "***"
				} else {
					item[k] = notify.ScrubText(s)
				}
			}
			out = append(out, item)
		}
		return out
	default:
		return scrubValue(v)
	}
}

func scrubDiffItem(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k == "before" || k == "after" {
			continue
		}
		if secretKey(k) && holdsText(v) {
			out[k] = "***"
			continue
		}
		out[k] = scrubValue(v)
	}
	return out
}

func scrubValue(v any) any {
	switch x := v.(type) {
	case string:
		return notify.ScrubText(x)
	case []string:
		out := make([]string, len(x))
		for i, s := range x {
			out[i] = notify.ScrubText(s)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = scrubValue(item)
		}
		return out
	case map[string]any:
		return scrubMap(x)
	case map[string]string:
		out := make(map[string]string, len(x))
		for k, s := range x {
			if secretKey(k) {
				out[k] = "***"
			} else {
				out[k] = notify.ScrubText(s)
			}
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(x))
		for i, m := range x {
			out[i] = scrubMap(m)
		}
		return out
	case []map[string]string:
		out := make([]map[string]string, len(x))
		for i, m := range x {
			out[i] = scrubValue(m).(map[string]string)
		}
		return out
	default:
		return v
	}
}

// holdsText reports whether a value could carry a credential in text
// form; numbers and booleans under a secret-sounding name (a count of
// sessions, say) are facts, not credentials.
func holdsText(v any) bool {
	switch v.(type) {
	case string, []string, []any, map[string]any, map[string]string,
		[]map[string]any, []map[string]string:
		return true
	}
	return false
}

// secretKey reports whether a recorded field's name says its value is
// a credential, whatever form the value itself takes.
func secretKey(k string) bool {
	k = strings.ToLower(k)
	switch k {
	case "auth", "authorization", "cookie", "credential", "credentials",
		"passwd", "password", "private_key", "pwd", "secret", "session",
		"signature", "token":
		return true
	}
	for _, w := range []string{"api_key", "apikey", "authorization",
		"cookie", "credential", "passwd", "password", "private_key",
		"secret", "token"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}
