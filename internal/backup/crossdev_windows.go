//go:build windows

package backup

import "golang.org/x/sys/windows"

// errNotSameDevice is what Windows answers a rename across volumes.
var errNotSameDevice error = windows.ERROR_NOT_SAME_DEVICE
