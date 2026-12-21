package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A monitors.conf refused at startup kept the last good version running
// with only a web banner: the server log, which a service manager shows,
// said nothing (3.7.0). It now names the file and each error by line; a
// file that loads with warnings (such as a form kept from before 3.7) says
// so in the log too.
func TestConfigDiagnosticsReachTheLog(t *testing.T) {
	a, _, logs, dir := newApp(t, testConfig)
	a.Store().Close()

	conf := filepath.Join(dir, "monitors.conf")
	if err := os.WriteFile(conf, []byte(brokenConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	logs2 := &safeBuffer{}
	a2, err := New(Options{DataDir: dir, Probe: (&fakeProbes{fail: map[string]bool{}}).run,
		Log: slog.New(slog.NewTextHandler(lockedWriter{&logs2.b, &logs2.mu}, nil)), Instance: "test"})
	if err != nil {
		t.Fatal(err)
	}
	got := logs2.String()
	a2.Store().Close()
	if !strings.Contains(got, "level=ERROR") || !strings.Contains(got, "running the last good version") || !strings.Contains(got, "monitors.conf:2:") {
		t.Errorf("a refused file is not in the log with its line:\n%s", got)
	}
	if strings.Contains(logs.String(), "monitors.conf has errors") {
		t.Errorf("a good file logged errors:\n%s", logs.String())
	}

	// A 3.6 file with an empty nodes= loads, and the log says what to write.
	old := strings.Replace(testConfig, `title="内网站点"`, `title="内网站点" nodes=`, 1)
	a3, _, logs3, _ := newApp(t, old)
	t.Cleanup(func() { a3.Store().Close() }) // Windows cannot remove an open database
	got = logs3.String()
	if !strings.Contains(got, "level=WARN") || !strings.Contains(got, "loaded with warnings") || !strings.Contains(got, "region=global") {
		t.Errorf("a file loaded with a warning is not in the log:\n%s", got)
	}
}
