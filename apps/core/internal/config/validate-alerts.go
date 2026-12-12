package config

// validateDiskAndAlertRepeats checks the Core disk alert levels and the alert repeat limits.
func (c *Config) validateDiskAndAlertRepeats() error {
	if c.DiskWarnPercent < 0 || c.DiskWarnPercent > 100 || c.DiskCriticalPercent < 0 || c.DiskCriticalPercent > 100 || c.DiskMinFreeMB < 0 {
		return &ValidationError{Msg: "ORION_DISK_WARN_PERCENT and ORION_DISK_CRITICAL_PERCENT must be between 0 and 100 and ORION_DISK_MIN_FREE_MB must be >= 0 (0 disables a level)"}
	}
	if c.DiskWarnPercent > 0 && c.DiskCriticalPercent > 0 && c.DiskWarnPercent >= c.DiskCriticalPercent {
		return &ValidationError{Msg: "ORION_DISK_WARN_PERCENT must be lower than ORION_DISK_CRITICAL_PERCENT"}
	}
	if c.AlertMaxRepeats < 1 || c.AlertRepeatInterval <= 0 {
		return &ValidationError{Msg: "ORION_ALERT_MAX_REPEATS must be >= 1 and ORION_ALERT_REPEAT_INTERVAL a positive duration such as 30m or 6h"}
	}
	return nil
}
