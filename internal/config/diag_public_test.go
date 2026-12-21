package config

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnosticJSONHidesDirectory(t *testing.T) {
	full := filepath.Join(string(filepath.Separator)+"var", "lib", "unagikuma", "monitors.conf")
	d := Diagnostic{
		Pos:      Pos{File: full, Line: 3, Col: 1},
		Severity: SevError,
		Code:     "syntax",
		Msg:      "cannot read " + full,
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), filepath.Dir(full)) || strings.Contains(string(b), "/var/lib") {
		t.Fatalf("directory leaked: %s", b)
	}
	var got struct {
		Pos struct {
			File string `json:"file"`
		} `json:"pos"`
		Msg string `json:"message"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Pos.File != "monitors.conf" {
		t.Fatalf("file: %q", got.Pos.File)
	}
	if got.Msg != "cannot read monitors.conf" {
		t.Fatalf("message: %q", got.Msg)
	}
	// Logs still carry the full path.
	if !strings.Contains(d.Error(), full) {
		t.Fatalf("Error() lost the path: %s", d.Error())
	}
}
