package server

import (
	"net/http"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// A refused site configuration is an error like the main one: 402 past
// the limit, 400 for a bad record, diagnostics kept.
func TestSiteLocalRefusalIsAnError(t *testing.T) {
	limit := []config.Diagnostic{{Pos: config.Pos{Line: 1, Col: 1}, Severity: config.SevError, Code: "monitor_limit", Msg: "31 monitors, the limit is 30"}}
	e := siteLocalError("a IN PING 1.1.1.1\n", limit)
	if e.Status != http.StatusPaymentRequired || e.Code != CodeQuota || e.Extra["diagnostics"] == nil {
		t.Fatalf("limit: %+v", e)
	}
	bad := []config.Diagnostic{
		{Pos: config.Pos{Line: 1, Col: 1}, Severity: config.SevWarning, Code: "w", Msg: "a warning"},
		{Pos: config.Pos{Line: 2, Col: 6}, Severity: config.SevError, Code: "unknown_type", Msg: "unknown type FOO"},
	}
	e = siteLocalError("a IN PING 1.1.1.1\nb IN FOO x\n", bad)
	if e.Status != http.StatusBadRequest || e.Code != CodeInvalid || e.Message != "unknown type FOO" || e.Location.Line != 2 {
		t.Fatalf("bad record: %+v", e)
	}
}
