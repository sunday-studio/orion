package service

import (
	"context"
	"errors"
	"time"
)

const (
	coreStorageMonitorID   = "monitor-core-storage"
	coreStorageMonitorName = "Core storage"
	// selfMonitorFailureAlertAfter: one failed check (a busy SQLite lock) is noise;
	// this many in a row means Core cannot watch itself and a direct page goes out.
	selfMonitorFailureAlertAfter = 2
)

// SelfMonitorStatus is the in-memory state of the self-monitor, exposed on
// GET /v1/diagnostics/core. It is deliberately not stored in the database:
// the cases that matter are the ones where the database cannot be written.
type SelfMonitorStatus struct {
	LastCheckAt         *time.Time `json:"last_check_at,omitempty"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
}

// Status returns a copy of the self-monitor state.
func (s *SelfMonitorService) Status() SelfMonitorStatus {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	return s.status
}

// runCheck runs Check and makes sure a failure is never silent: it is logged at
// error level every time, kept in Status() for the Console, and after
// selfMonitorFailureAlertAfter failures in a row it is paged directly (no
// database write needed, because a failing check often means the database is
// the problem).
func (s *SelfMonitorService) runCheck(ctx context.Context, now time.Time) {
	err := s.Check(ctx, now)

	s.statusMu.Lock()
	s.status.LastCheckAt = &now
	if err == nil {
		s.status.LastSuccessAt = &now
		s.status.LastError = ""
		s.status.ConsecutiveFailures = 0
		s.statusMu.Unlock()
		s.resetDirect("self-monitor-check")
		return
	}
	s.status.LastError = err.Error()
	s.status.ConsecutiveFailures++
	failures := s.status.ConsecutiveFailures
	s.statusMu.Unlock()

	s.logger.Error("Core self-monitor check failed", "error", err, "consecutive_failures", failures)
	if failures >= selfMonitorFailureAlertAfter {
		s.notifyDirect("self-monitor-check", "Core cannot monitor itself",
			"The Core self-monitor check has failed repeatedly and may be unable to open incidents or deliver alerts: "+err.Error(), now)
	}
}

// notifyDirect sends a page that needs no database write, within the per-condition
// quota (ORION_ALERT_MAX_REPEATS, ORION_ALERT_REPEAT_INTERVAL; see allowDirect).
func (s *SelfMonitorService) notifyDirect(key, title, text string, now time.Time) {
	if !s.allowDirect(key, now) {
		if !s.alerts.hasDirectChannel() {
			s.logger.Error("Direct self-monitor notification had no webhook channel to use; configure an enabled webhook alert channel subscribed to incident_opened", "key", key)
		}
		return
	}

	sent, err := s.alerts.SendDirectNotification(DirectNotification{Key: key, Title: title, Text: text, Severity: "critical"}, now)
	switch {
	case err != nil:
		s.logger.Error("Direct self-monitor notification failed", "key", key, "sent", sent, "error", err)
	case sent == 0:
		s.logger.Error("Direct self-monitor notification had no webhook channel to use; configure an enabled webhook alert channel subscribed to incident_opened", "key", key)
	default:
		s.logger.Warn("Sent direct self-monitor notification without a database write", "key", key, "channels", sent)
	}
}

// checkStorage reports free space on the data directory as the system monitor
// "Core storage". warn maps to degraded and critical to down, so both open an
// incident and page through the normal pipeline. If that report cannot be
// stored (the usual symptom of a full disk), it falls back to a direct page.
func (s *SelfMonitorService) checkStorage(now time.Time) error {
	if s.cfg.DataDir == "" || (s.cfg.DiskWarnPercent <= 0 && s.cfg.DiskCriticalPercent <= 0 && s.cfg.DiskMinFreeMB <= 0) {
		return nil
	}
	usage, err := s.readDisk(s.cfg.DataDir)
	if err != nil {
		s.statusMu.Lock()
		first := !s.storageReadWarned
		s.storageReadWarned = true
		s.statusMu.Unlock()
		if first {
			s.logger.Warn("Cannot read free space of the Core data directory; the storage alert is inactive", "path", s.cfg.DataDir, "error", err)
		}
		return nil
	}
	if usage.TotalBytes == 0 {
		// Network and virtual mounts report zero blocks: there is no meaningful reading, so
		// never alert on it.
		s.statusMu.Lock()
		first := !s.storageZeroWarned
		s.storageZeroWarned = true
		s.statusMu.Unlock()
		if first {
			s.logger.Warn("The Core data directory reports a zero-size filesystem (network or virtual mount); the storage alert is inactive", "path", s.cfg.DataDir)
		}
		return nil
	}
	status := s.holdDiskLevel(EvaluateDisk(usage, s.cfg))
	s.diskLevel = status.Level
	if status.Level == DiskLevelOK {
		s.resetDirect("core-storage")
	}

	health := "up"
	switch status.Level {
	case DiskLevelWarn:
		health = "degraded"
		s.logger.Warn("Core data directory is running low on disk space", "level", status.Level, "used_percent", status.UsedPercent, "free_mb", status.FreeBytes/bytesPerMB, "warn_percent", status.WarnPercent, "critical_percent", status.CriticalPercent, "min_free_mb", status.MinFreeMB, "path", status.Path)
	case DiskLevelCritical:
		health = "down"
		s.logger.Warn("Core data directory is critically low on disk space; writes will fail when it is full", "level", status.Level, "used_percent", status.UsedPercent, "free_mb", status.FreeBytes/bytesPerMB, "warn_percent", status.WarnPercent, "critical_percent", status.CriticalPercent, "min_free_mb", status.MinFreeMB, "path", status.Path)
	}

	description := "Free space on Orion Core's data directory. Degraded or Down means the disk is filling up; when it is full Core cannot store reports or raise alerts."
	if err := s.ensureSystemMonitor(coreStorageMonitorID, coreStorageMonitorName, "core-storage", description); err != nil {
		if errors.Is(err, errSystemMonitorRemoved) {
			// The user removed or disabled "Core storage" on purpose: leave it removed.
			s.resetDirect("core-storage")
			return s.resolveRemovedSystemMonitor(coreStorageMonitorID)
		}
		s.directStorageAlert(status, err, now)
		return err
	}
	if _, err := s.reports.StoreMonitorReport(coreStorageMonitorID, MonitorReportPayload{
		Timestamp: now.Format(time.RFC3339),
		Health:    health,
		Metrics: map[string]any{
			"runner":           "core",
			"type":             "core-storage",
			"path":             status.Path,
			"level":            string(status.Level),
			"total_bytes":      status.TotalBytes,
			"free_bytes":       status.FreeBytes,
			"used_bytes":       status.UsedBytes,
			"used_percent":     status.UsedPercent,
			"warn_percent":     status.WarnPercent,
			"critical_percent": status.CriticalPercent,
			"min_free_mb":      status.MinFreeMB,
		},
	}); err != nil {
		s.directStorageAlert(status, err, now)
		return err
	}
	if status.Level != DiskLevelOK {
		// A delivery queued by this report is sent now, not at the next Worker tick.
		_, _ = s.alerts.ProcessDueDeliveries(selfMonitorDispatchCap)
	}
	return nil
}

// directStorageAlert pages without the database when the storage report could
// not be stored. It only fires when the disk is actually low or the write
// failed while the disk is low: a healthy disk with a failing write is the
// generic self-monitor failure, handled by runCheck.
func (s *SelfMonitorService) directStorageAlert(status DiskStatus, cause error, now time.Time) {
	if status.Level == DiskLevelOK {
		return
	}
	s.notifyDirect("core-storage", "Core storage is "+string(status.Level)+" and Core cannot record it",
		status.Summary()+". Core could not store the storage report ("+cause.Error()+"), so no incident could be opened.", now)
}
