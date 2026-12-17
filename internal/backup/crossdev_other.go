//go:build !windows

package backup

// errNotSameDevice: elsewhere a rename across file systems is EXDEV.
var errNotSameDevice error
