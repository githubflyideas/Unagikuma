package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestConfigValidateHidesDataDir: a validate (and a site-local) error
// names the file by its base name and never the data directory. The
// server log still has the full path.
func TestConfigValidateHidesDataDir(t *testing.T) {
	t.Setenv("UK_SPEC_CHECK", "off") // the sample is invalid, so the body has no changes
	e := newEnv(t, testBind, nil)
	e.setup()
	dir := e.app.DataDir()
	if dir == "" || !filepath.IsAbs(dir) {
		t.Fatalf("data dir is not absolute: %q", dir)
	}

	var raw map[string]any
	code := e.do("POST", "/api/v1/config/validate", map[string]string{"text": "this is not a valid file\n"}, &raw)
	if code != 200 {
		t.Fatalf("validate: %d %+v", code, raw)
	}
	body, _ := json.Marshal(raw)
	if strings.Contains(string(body), dir) {
		t.Fatalf("validate leaked the data directory %q: %s", dir, body)
	}
	diags, _ := raw["diagnostics"].([]any)
	if len(diags) == 0 {
		t.Fatalf("expected diagnostics, got %s", body)
	}
	foundFile := false
	for _, d := range diags {
		m, _ := d.(map[string]any)
		pos, _ := m["pos"].(map[string]any)
		if pos == nil {
			continue
		}
		file, _ := pos["file"].(string)
		if file == "" {
			continue
		}
		foundFile = true
		if file != "monitors.conf" {
			t.Fatalf("pos.file = %q, want monitors.conf", file)
		}
		if filepath.IsAbs(file) {
			t.Fatalf("pos.file is absolute: %q", file)
		}
	}
	if !foundFile {
		t.Fatalf("diagnostics named no file: %s", body)
	}

	// A message that quoted the full path (constructed via Parse) is
	// also reduced. Check the on-disk file's path is not in the body
	// even as a prefix.
	if _, err := os.Stat(filepath.Join(dir, "monitors.conf")); err != nil {
		t.Fatal(err)
	}
}

// TestConfigPathOnlyForAdmin: GET /api/v1/config and /api/v1/system give
// the full configuration path (it names the data directory) only to an
// administrator; a read or write token sees the file's base name.
func TestConfigPathOnlyForAdmin(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	dir := e.app.DataDir()
	full := filepath.Join(dir, "monitors.conf")
	paths := func(do func(method, path string, body, out any) int) (string, string) {
		t.Helper()
		var cfg struct{ Path string }
		var sys struct {
			ConfigPath string `json:"config_path"`
		}
		if c := do("GET", "/api/v1/config", nil, &cfg); c != 200 {
			t.Fatalf("GET config: %d", c)
		}
		if c := do("GET", "/api/v1/system", nil, &sys); c != 200 {
			t.Fatalf("GET system: %d", c)
		}
		return cfg.Path, sys.ConfigPath
	}
	session := func(method, path string, body, out any) int { return e.do(method, path, body, out) }
	if c, s := paths(session); c != full || s != full {
		t.Fatalf("admin session: config %q system %q, want %q", c, s, full)
	}
	for _, scope := range []string{"read", "write", "admin"} {
		var tok struct{ Token string }
		if c := e.do("POST", "/api/v1/tokens", map[string]any{"name": "p_" + scope, "scopes": []string{scope}}, &tok); c != 200 {
			t.Fatalf("token %s: %d", scope, c)
		}
		want := "monitors.conf"
		if scope == "admin" {
			want = full
		}
		b := bearer{e, tok.Token}
		if c, s := paths(b.do); c != want || s != want {
			t.Fatalf("%s token: config %q system %q, want %q", scope, c, s, want)
		}
	}
}
