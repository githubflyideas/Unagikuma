package store

import (
	"bytes"
	"encoding/csv"
	"testing"
	"time"
)

// TestAuditCSVNoFormulas: names and browser strings a stranger can put in
// the audit log (a failed sign-in) open in a spreadsheet as text, never
// as a formula.
func TestAuditCSVNoFormulas(t *testing.T) {
	evil := []string{"=HYPERLINK(\"http://x\",\"a\")", "+1+1", "-2+3", "@SUM(A1)", "\t=1", "\r=1"}
	var items []AuditEntry
	for i, v := range evil {
		items = append(items, AuditEntry{ID: int64(i), At: time.Unix(0, 0), Actor: v, Action: "session.login_failed",
			Detail: map[string]any{"client": map[string]any{"ua": v}}})
	}
	items = append(items, AuditEntry{ID: 99, At: time.Unix(0, 0), Actor: "alice", Action: "user.create", Target: "-web"})
	var b bytes.Buffer
	if err := WriteAudit(&b, "csv", items); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&b).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows[1:] {
		for _, c := range r {
			if c != "" && bytes.ContainsRune([]byte("=+-@\t\r"), rune(c[0])) {
				t.Errorf("cell starts a formula: %q", c)
			}
		}
	}
	if rows[len(rows)-1][2] != "alice" {
		t.Errorf("plain cell changed: %q", rows[len(rows)-1][2])
	}
}
