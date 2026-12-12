package service

import (
	"errors"
	"orion/core/internal/db"
	"time"

	"gorm.io/gorm"
)

const (
	defaultAlertMaxRepeats     = 3
	defaultAlertRepeatInterval = 6 * time.Hour
	// diskRecoveryMarginPercent is how far below a threshold usage must fall before the
	// disk monitor recovers, so a disk hovering at the line does not flap.
	diskRecoveryMarginPercent = 5
)

// errSystemMonitorRemoved means the user deleted or disabled a self-monitor system
// monitor on purpose; the self-monitor must leave it alone and must not recreate it.
var errSystemMonitorRemoved = errors.New("system monitor was removed or disabled")

// selfMonitorMonitorIDs are the system monitors owned by the self-monitor.
var selfMonitorMonitorIDs = []string{coreStorageMonitorID, coreWorkerMonitorID}

func isSelfMonitorMonitorID(id string) bool {
	for _, known := range selfMonitorMonitorIDs {
		if known == id {
			return true
		}
	}
	return false
}

type directQuota struct {
	sent int
	last time.Time
}

// allowDirect reserves a direct notification for key. It is allowed when fewer than
// ORION_ALERT_MAX_REPEATS have gone out for this incident and the previous one is at
// least ORION_ALERT_REPEAT_INTERVAL old. Only resetDirect (recovery) starts a new count.
func (s *SelfMonitorService) allowDirect(key string, now time.Time) bool {
	if !s.alerts.hasDirectChannel() {
		return false // nothing could be sent, so do not spend quota
	}
	maxRepeats, interval := s.cfg.AlertMaxRepeats, s.cfg.AlertRepeatInterval
	if maxRepeats <= 0 {
		maxRepeats = defaultAlertMaxRepeats
	}
	if interval <= 0 {
		interval = defaultAlertRepeatInterval
	}
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	q := s.directQuotas[key]
	if q.sent >= maxRepeats {
		if q.sent == maxRepeats {
			s.logger.Warn("Direct self-monitor notification limit reached for this incident; no more will be sent until it recovers", "key", key, "max_repeats", maxRepeats)
			q.sent++ // log the limit once
			s.directQuotas[key] = q
		}
		return false
	}
	if q.sent > 0 && now.Sub(q.last) < interval {
		return false
	}
	s.directQuotas[key] = directQuota{sent: q.sent + 1, last: now}
	return true
}

// resetDirect forgets the quota for key: the condition recovered, so the next
// incident may notify again.
func (s *SelfMonitorService) resetDirect(key string) {
	s.statusMu.Lock()
	delete(s.directQuotas, key)
	s.statusMu.Unlock()
}

// resolveRemovedSystemMonitor closes any open incident on a self-monitor monitor the
// user removed, disabled or opted out of, so nothing keeps paging or stays Down.
func (s *SelfMonitorService) resolveRemovedSystemMonitor(monitorID string) error {
	var monitor db.Monitor
	if err := s.db.Where("id = ?", monitorID).First(&monitor).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := resolveIncidentsForRemovedMonitor(tx, s.logger, monitorID); err != nil {
			return err
		}
		if monitor.Health == "unknown" && monitor.IncidentState == "unknown" {
			return nil
		}
		return tx.Model(&db.Monitor{}).Where("id = ?", monitorID).
			Updates(map[string]any{"health": "unknown", "computed_health": "unknown", "incident_state": "unknown", "active_incident_id": ""}).Error
	})
}

// holdDiskLevel applies hysteresis: once the disk has been warn or critical, it only
// recovers when usage is diskRecoveryMarginPercent points below the threshold that
// raised the alert.
func (s *SelfMonitorService) holdDiskLevel(status DiskStatus) DiskStatus {
	prev := s.diskLevel
	if status.Level != DiskLevelOK || prev == DiskLevelOK || prev == "" {
		return status
	}
	lowered := *s.cfg
	if lowered.DiskWarnPercent > 0 {
		lowered.DiskWarnPercent = max(1, lowered.DiskWarnPercent-diskRecoveryMarginPercent)
	}
	if lowered.DiskCriticalPercent > 0 {
		lowered.DiskCriticalPercent = max(1, lowered.DiskCriticalPercent-diskRecoveryMarginPercent)
	}
	if lowered.DiskMinFreeMB > 0 {
		lowered.DiskMinFreeMB += max(1, lowered.DiskMinFreeMB/10) // free space must clear the floor by 10%
	}
	held := EvaluateDisk(status.DiskUsage, &lowered)
	if held.Level == DiskLevelCritical && prev == DiskLevelWarn {
		held.Level = DiskLevelWarn
	}
	status.Level = held.Level
	return status
}
