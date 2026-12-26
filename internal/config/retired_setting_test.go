package config

import (
	"strings"
	"testing"
)

// A setting that an earlier version had and this one does not need is no
// reason to stop: the file loads with a warning that names it, the other
// settings on the line apply, and the server starts after an upgrade. A
// setting that never existed is refused as before.
func TestRetiredSettingDoesNotStopTheInstallation(t *testing.T) {
	src := "$FILE revision=2026010101\n$SET notify.max=5 values.retain=48h notify.repeat=20m\nweb IN TCP 127.0.0.1:1\n"
	_, cfg, diags := load(t, src)
	warned := false
	for _, d := range diags {
		if d.Severity == SevError {
			t.Fatalf("refused: %v", d)
		}
		warned = warned || d.Code == "retired_setting" && strings.Contains(d.Msg, "values.retain")
	}
	if !warned {
		t.Errorf("no warning names the setting: %v", diags)
	}
	if cfg.Tunables.Int("notify.max") != 5 || cfg.Tunables.Raw("notify.repeat") != "20m" || cfg.FindMonitor("web") == nil {
		t.Errorf("the rest of the file does not apply: %d, %s", cfg.Tunables.Int("notify.max"), cfg.Tunables.Raw("notify.repeat"))
	}
	if _, _, diags = load(t, "$FILE revision=2026010101\n$SET values.retian=48h\nweb IN TCP 127.0.0.1:1\n"); !HasErrors(diags) {
		t.Error("a setting that never existed is taken")
	}
}
