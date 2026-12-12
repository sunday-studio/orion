package service

import (
	"fmt"
	"orion/core/internal/config"
)

const bytesPerMB = 1024 * 1024

// DiskUsage is the free-space picture of the filesystem holding Core's data directory.
type DiskUsage struct {
	Path        string  `json:"path"`
	TotalBytes  uint64  `json:"total_bytes"`
	FreeBytes   uint64  `json:"free_bytes"`
	UsedBytes   uint64  `json:"used_bytes"`
	UsedPercent float64 `json:"used_percent"`
}

// DiskLevel is how worried Core is about the data directory's free space.
type DiskLevel string

const (
	DiskLevelOK       DiskLevel = "ok"
	DiskLevelWarn     DiskLevel = "warn"
	DiskLevelCritical DiskLevel = "critical"
)

// DiskStatus is a DiskUsage plus the configured thresholds and the resulting level.
type DiskStatus struct {
	DiskUsage
	Level           DiskLevel `json:"level"`
	WarnPercent     int       `json:"warn_percent"`
	CriticalPercent int       `json:"critical_percent"`
	MinFreeMB       int       `json:"min_free_mb"`
}

// newDiskUsage builds a DiskUsage from statfs numbers. Like df, the percentage
// is used / (used + available), so blocks reserved for root do not make a full
// disk look half empty.
func newDiskUsage(path string, total, available, free uint64) DiskUsage {
	used := total - min(total, free)
	percent := 0.0
	if denom := used + available; denom > 0 {
		percent = float64(used) / float64(denom) * 100
	}
	return DiskUsage{Path: path, TotalBytes: total, FreeBytes: available, UsedBytes: used, UsedPercent: percent}
}

// EvaluateDisk applies the configured thresholds. A threshold of 0 disables it.
// Critical when used >= critical percent or free space is below the MB floor
// (the floor protects small disks, where a percentage leaves too little room).
func EvaluateDisk(usage DiskUsage, cfg *config.Config) DiskStatus {
	status := DiskStatus{DiskUsage: usage, Level: DiskLevelOK, WarnPercent: cfg.DiskWarnPercent, CriticalPercent: cfg.DiskCriticalPercent, MinFreeMB: cfg.DiskMinFreeMB}
	switch {
	case cfg.DiskCriticalPercent > 0 && usage.UsedPercent >= float64(cfg.DiskCriticalPercent),
		cfg.DiskMinFreeMB > 0 && usage.FreeBytes < uint64(cfg.DiskMinFreeMB)*bytesPerMB:
		status.Level = DiskLevelCritical
	case cfg.DiskWarnPercent > 0 && usage.UsedPercent >= float64(cfg.DiskWarnPercent):
		status.Level = DiskLevelWarn
	}
	return status
}

// Summary is the one-line human description used in logs, incidents and pages.
func (d DiskStatus) Summary() string {
	return fmt.Sprintf("Core data directory %s is %.1f%% full (%d MB free of %d MB)", d.Path, d.UsedPercent, d.FreeBytes/bytesPerMB, d.TotalBytes/bytesPerMB)
}
