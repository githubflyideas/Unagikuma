//go:build windows

package backup

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// Windows answers a rename across volumes with ERROR_NOT_SAME_DEVICE, not
// EXDEV: the copy must take over for it too.
func TestNotSameDeviceIsCrossDevice(t *testing.T) {
	if !crossDevice(&os.LinkError{Op: "rename", Old: `C:\a`, New: `D:\b`, Err: windows.ERROR_NOT_SAME_DEVICE}) {
		t.Fatal("ERROR_NOT_SAME_DEVICE is not taken for a move across volumes")
	}
}
