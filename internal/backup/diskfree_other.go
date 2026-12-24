//go:build !linux && !darwin && !freebsd && !windows

package backup

func diskFree(string) (uint64, bool) { return 0, false }
