//go:build linux || darwin

package server

import "syscall"

// diskSpace is the free (to an ordinary user) and total bytes of the
// filesystem dir is on, or zeros when it cannot say.
func diskSpace(dir string) (free, total uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, 0
	}
	size := uint64(st.Bsize)
	return uint64(st.Bavail) * size, uint64(st.Blocks) * size
}
