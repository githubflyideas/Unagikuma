//go:build !windows

package main

// No tray off Windows: a terminal start is the desktop story there.
func prepareDesktop(string) bool { return false }

func runDesktop(run func() error) error { return run() }

func desktopError(error) {}
