//go:build windows

package main

import "testing"

// The double-click decision: only the server, with neither usable
// standard output nor a parent console, goes behind the tray. Every
// terminal, pipe, file and other-command start stays the CLI.
func TestDecideDesktop(t *testing.T) {
	cases := []struct {
		cmd           string
		hasStdout     bool
		parentConsole bool
		want          bool
	}{
		{"server", false, false, true}, // double-click in Explorer
		{"server", true, false, false}, // terminal, pipe or file
		{"server", false, true, false}, // attached to parent console
		{"server", true, true, false},  // terminal
		{"version", false, false, false},
		{"import", false, false, false},
		{"service", false, false, false},
		{"agent", false, false, false},
	}
	for _, c := range cases {
		if got := decideDesktop(c.cmd, c.hasStdout, c.parentConsole); got != c.want {
			t.Errorf("decideDesktop(%q, %v, %v) = %v, want %v",
				c.cmd, c.hasStdout, c.parentConsole, got, c.want)
		}
	}
}
