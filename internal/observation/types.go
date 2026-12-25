// Package observation contains informational, source-owned observations.
package observation

import (
	"strings"
	"time"
)

type Row struct {
	MonitorID string `json:"monitor_id"`
	NodeID    string `json:"node_id"`
	// Title is the site's title (its NODE record's description), for display.
	Title string `json:"title,omitempty"`
	// URL is the node's own console address, when known: clicking the
	// node name opens its sign-in page in a new tab.
	URL         string    `json:"url,omitempty"`
	Status      string    `json:"status"`
	CheckedAt   time.Time `json:"checked_at"`
	StatusSince time.Time `json:"status_since"`
	ReceivedAt  time.Time `json:"received_at"`
	LatencyMS   float64   `json:"latency_ms"`
	Error       string    `json:"error,omitempty"`
	Epoch       string    `json:"epoch"`
	Seq         int64     `json:"seq"`
	IntervalMS  int64     `json:"interval_ms"`
	AgeMS       int64     `json:"age_ms"`
	DefHash     string    `json:"def_hash"`
	Stale       bool      `json:"stale"`
	// Before: the site last checked before the change a message is about (a
	// snapshot's Since), so its status is from before it. Never set for the
	// site that sends the message, nor outside of messages. BeforeMS is how
	// long before.
	Before   bool  `json:"before,omitempty"`
	BeforeMS int64 `json:"before_ms,omitempty"`
	// Down of Of monitors fail on this site, in the sum of several
	// monitors' rows (see Sum); zero in the row of one monitor.
	Down int `json:"down,omitempty"`
	Of   int `json:"of,omitempty"`
}
type Delta struct {
	NodeID string `json:"node_id"`
	Epoch  string `json:"epoch"`
	Cursor int64  `json:"cursor"`
	More   bool   `json:"more"`
	Rows   []Row  `json:"rows"`
}
type Snapshot struct {
	TakenAt time.Time `json:"taken_at"`
	// Since is when the failure the snapshot is taken for was first seen
	// here (zero when it is not for a failure): rows checked before it
	// show the sites' state from before the failure.
	Since time.Time `json:"since,omitempty"`
	// Recovery: it is taken for a recovery, and Since is when that was.
	Recovery bool   `json:"recovery,omitempty"`
	Rows     []Row  `json:"rows"`
	Gateway  string `json:"gateway"`
	Uplink   string `json:"uplink"`
}

func (s Snapshot) Summary() string {
	var parts []string
	for _, r := range s.Rows {
		mark := "?"
		if !r.Stale {
			switch r.Status {
			case "up":
				mark = "✓"
			case "down":
				mark = "✗"
			}
		} else {
			mark = "⊘"
		}
		parts = append(parts, r.NodeID+" "+mark)
	}
	return strings.Join(parts, ", ")
}

// Mark notes which rows are from before Since, and how long before; self
// names the site the snapshot was taken on.
func (s *Snapshot) Mark(self string) {
	for i := range s.Rows {
		r := &s.Rows[i]
		if s.Since.IsZero() || r.Stale || r.NodeID == self {
			continue
		}
		if ahead := s.Since.Sub(r.CheckedHere()); ahead > 0 {
			r.Before, r.BeforeMS = true, ahead.Milliseconds()
		}
	}
}

// CheckedHere is when the row's check was made, on the receiving site's
// clock: the time it arrived less its age then. Clocks of other sites are
// never compared with this one.
func (r Row) CheckedHere() time.Time {
	if r.ReceivedAt.IsZero() {
		return r.CheckedAt
	}
	return r.ReceivedAt.Add(-time.Duration(r.AgeMS) * time.Millisecond)
}

// Sum is one row a site over the snapshots of several monitors: down when
// any of them fails there, with how many do. A row that is stale does not
// count, unless they all are. A site's word is from before when any of it
// is: each monitor has its own moment.
func Sum(snaps []*Snapshot) *Snapshot {
	if len(snaps) == 0 {
		return nil
	}
	out := *snaps[0]
	out.Rows = nil
	at := map[string]int{}
	for _, s := range snaps {
		for _, r := range s.Rows {
			i, ok := at[r.NodeID]
			if !ok {
				i, at[r.NodeID] = len(out.Rows), len(out.Rows)
				out.Rows = append(out.Rows, Row{NodeID: r.NodeID, Title: r.Title, URL: r.URL, Stale: true, Status: r.Status})
			}
			o := &out.Rows[i]
			if r.Stale {
				continue
			}
			if o.Stale {
				o.Stale, o.CheckedAt, o.ReceivedAt, o.AgeMS, o.Status = false, r.CheckedAt, r.ReceivedAt, r.AgeMS, r.Status
			}
			if r.CheckedAt.Before(o.CheckedAt) {
				o.CheckedAt, o.ReceivedAt, o.AgeMS = r.CheckedAt, r.ReceivedAt, r.AgeMS
			}
			o.Before, o.BeforeMS = o.Before || r.Before, max(o.BeforeMS, r.BeforeMS)
			o.Of++
			switch {
			case r.Status == "down":
				o.Status = "down"
				o.Down++
			case r.Status == "up" && o.Status != "down":
				o.Status = "up"
			}
		}
	}
	return &out
}
