package notify

import (
	"strings"
	"testing"
)

// A failed check's error text can echo a driver's connection string or a
// JSON reply with a password in it.
func TestScrubTextConnectionStringAndJSON(t *testing.T) {
	for _, tc := range []struct{ in, secret, keep string }{
		{`dial failed for root:DSNPW7731@tcp(db.example:3306)/app`, "DSNPW7731", "db.example:3306"},
		{`bad login app:p%40ss@unix(/run/db.sock)/x`, "p%40ss", "/run/db.sock"},
		{`reply {"user":"u","password":"hunter2","n":1}`, "hunter2", `"n":1`},
		{`reply {"api_key": "abc123xyz", "ok": false}`, "abc123xyz", `"ok": false`},
		{`reply {"token":"tok-9"}`, "tok-9", `"token"`},
	} {
		out := ScrubText(tc.in)
		if strings.Contains(out, tc.secret) {
			t.Errorf("%q: %q still in %q", tc.in, tc.secret, out)
		}
		if !strings.Contains(out, tc.keep) {
			t.Errorf("%q: %q lost from %q", tc.in, tc.keep, out)
		}
	}
	// Plain text that only looks similar stays.
	for _, s := range []string{"lookup db:3306 failed", "time 12:30@home", `{"name":"web","tokens":3}`} {
		if out := ScrubText(s); out != s {
			t.Errorf("%q changed to %q", s, out)
		}
	}
}
