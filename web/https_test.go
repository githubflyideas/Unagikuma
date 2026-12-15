package web

import (
	"strings"
	"testing"
)

// Switching back to plain HTTP warns, in the page, before it is saved:
// passwords and session cookies would travel unencrypted. The --http
// lock gets its own banner, and the first-run page explains the
// self-signed certificate the browser just warned about.
func TestHTTPSWarningsAreShown(t *testing.T) {
	set := readUI(t, "js/views/settings.js")
	if !strings.Contains(set, "f.mode === 'off' && st.mode !== 'off'") ||
		!strings.Contains(set, "t('ui.ssl.off_warning')") {
		t.Error("settings does not warn when switching back to plain HTTP")
	}
	if !strings.Contains(set, "st.cli_http ? 'ui.ssl.cli_http_locked' : 'ui.ssl.cli_locked'") {
		t.Error("settings does not name the --http lock")
	}
	if !strings.Contains(set, "st.self_signed && st.active") ||
		!strings.Contains(set, "t('ui.ssl.self_note')") {
		t.Error("settings does not explain downloading/trusting the self-signed certificate")
	}
	app := readUI(t, "js/app.js")
	if !strings.Contains(app, "location.protocol === 'https:'") ||
		!strings.Contains(app, "t('ui.setup.https_note')") {
		t.Error("first-run setup does not explain the self-signed certificate")
	}
}
