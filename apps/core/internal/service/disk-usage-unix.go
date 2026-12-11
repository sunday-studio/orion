//go:build !windows

package service

import "syscall"

// ReadDiskUsage runs statfs on path.
func ReadDiskUsage(path string) (DiskUsage, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return DiskUsage{}, err
	}
	size := uint64(st.Bsize)
	return newDiskUsage(path, uint64(st.Blocks)*size, uint64(st.Bavail)*size, uint64(st.Bfree)*size), nil
}
