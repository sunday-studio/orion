//go:build windows

package service

import "errors"

// ReadDiskUsage is not implemented on Windows; Core's disk alert is skipped there.
func ReadDiskUsage(path string) (DiskUsage, error) {
	return DiskUsage{}, errors.New("disk usage is not supported on windows")
}
