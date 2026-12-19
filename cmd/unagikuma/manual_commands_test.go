package main

import (
	"bytes"
	"os"
	"regexp"
	"testing"
)

// Every command the program lists in its help is also in the manual's
// command line section, and the manual lists no command the program does
// not have.
func TestManualListsEveryCommand(t *testing.T) {
	b, err := os.ReadFile("../../docs/manual.md")
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) // a Windows checkout
	cmd := regexp.MustCompile(`(?m)^\s*unagikuma ([a-z][a-z0-9-]*)`)
	names := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, m := range cmd.FindAllStringSubmatch(s, -1) {
			out[m[1]] = true
		}
		return out
	}
	sec := regexp.MustCompile("(?s)## Command line\n\n```text\n(.*?)```").FindSubmatch(b)
	if sec == nil {
		t.Fatal("no command list in the manual's Command line section")
	}
	inHelp, inManual := names(usage), names(string(sec[1]))
	for n := range inHelp {
		if !inManual[n] {
			t.Errorf("unagikuma %s is in the help but not in the manual", n)
		}
	}
	for n := range inManual {
		if !inHelp[n] {
			t.Errorf("unagikuma %s is in the manual but not in the help", n)
		}
	}
}
