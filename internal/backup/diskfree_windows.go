//go:build windows

package backup

import "golang.org/x/sys/windows"

// diskFree is the space left for this user on dir's volume (false when it
// cannot be read).
func diskFree(dir string) (uint64, bool) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	var avail, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &total, &free); err != nil {
		return 0, false
	}
	return avail, true
}
