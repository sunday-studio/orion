//go:build windows

package db

import "errors"

// freeBytes is unknown on Windows; the backup proceeds and relies on the disk-full fallback.
func freeBytes(string) (uint64, error) { return 0, errors.New("free space check unsupported") }
