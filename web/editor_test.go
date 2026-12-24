package web

import (
	"io/fs"
	"strings"
	"testing"
)

// Editing one monitor is titled "Edit <name>"; the bulk title ("Change {n}
// monitors") takes a count, and the editor showed its placeholder.
func TestEditorTitleNamesTheMonitor(t *testing.T) {
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(ui, "js/views/editor.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if strings.Contains(src, "'ui.mon.edit_title'") {
		t.Error("the single-monitor editor uses the bulk title, which shows {n}")
	}
	if !strings.Contains(src, "t('ui.edit')} <span class=\"hd-name ltr\">${name}</span>") {
		t.Error("the editor title no longer names the monitor")
	}
}
