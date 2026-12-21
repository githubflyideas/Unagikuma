//go:build !windows

package probe

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestHandlerMacroIsOneArgument: a value put in for a macro stays one
// argument, whatever spaces or quotes the monitored address has, so
// whoever may edit a target cannot add arguments to the
// administrator's handler.
func TestHandlerMacroIsOneArgument(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\necho \"$#|$1|$2\"\n"
	if err := os.WriteFile(filepath.Join(dir, "h"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	SetPluginDirs([]string{dir})
	t.Cleanup(func() { SetPluginDirs(nil) })
	for _, addr := range []string{"a b", "x' --y", `x" --y`, "plain"} {
		_, out, err := RunHandler(context.Background(), "h $HOSTADDRESS$ '$SERVICESTATE$'",
			map[string]string{"$HOSTADDRESS$": addr, "$SERVICESTATE$": "CRITICAL"}, nil)
		if err != nil || out != "2|"+addr+"|CRITICAL" {
			t.Errorf("address %q: %q %v", addr, out, err)
		}
	}
}
