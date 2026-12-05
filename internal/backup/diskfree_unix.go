//go:build linux || darwin || freebsd

package backup

import "golang.org/x/sys/unix"

// diskFree is the space left for this user on dir's file system (false when
// it cannot be read).
func diskFree(dir string) (uint64, bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return uint64(st.Bavail) * uint64(st.Bsize), true
}
