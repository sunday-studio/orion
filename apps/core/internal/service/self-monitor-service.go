package service

import (
	"context"
	"errors"
	"net/http"
	"orion/core/internal/config"
	"orion/core/internal/db"
	"orion/core/internal/utils"
	"sync"
	"time"

	"gorm.io/gorm"
)

const (
	selfMonitorInterval    = 30 * time.Second
	deadManInterval        = time.Minute
	coreWorkerMonitorID    = "monitor-core-worker-liveness"
	coreWorkerMonitorName  = "Core worker"
	selfMonitorDispatchCap = 100
)

// SelfMonitorService lets Core watch itself from the API process, which is the
// one place guaranteed to be alive when the Worker is not:
//
//   - It reports the Worker's liveness as an ordinary monitor, so a dead or stuck
//     Worker opens an incident and pages through the normal alert pipeline.
//   - While the Worker is not online it also drains the alert queue itself
//     (deliveries are leased, so this can never double-send), otherwise the page
//     about the dead Worker would sit in a queue only the dead Worker empties.
//   - It watches free space on the data directory and reports it as the system
//     monitor "Core storage" (see self-monitor-storage.go).
//   - It pings ORION_DEADMAN_URL (for example a healthchecks.io check) every
//     minute; when Core itself dies the external service raises the alarm.
//
// Delivery when database writes fail: the normal pipeline (monitor report,
// incident, alert_deliveries row, lease UPDATE, attempt INSERT) needs several
// successful writes before anything is sent, so a full disk silences it. The
// checks therefore fall back to AlertService.SendDirectNotification, which only
// reads the alert channels and POSTs to webhook channels. Gaps that remain:
// email channels are not used on that path, there is no retry, route filtering
// or delivery history, and it is rate limited per condition. The dead-man ping
// is the only signal that survives Core dying outright.
type SelfMonitorService struct {
	db         *gorm.DB
	logger     *utils.Logger
	cfg        *config.Config
	reports    *ReportService
	alerts     *AlertService
	httpClient *http.Client

	noWorkerWarning sync.Once

	statusMu     sync.Mutex
	status       SelfMonitorStatus
	directQuotas map[string]directQuota

	storageReadWarned bool
	storageZeroWarned bool
	diskLevel         DiskLevel                            // last reported level, for recovery hysteresis
	readDisk          func(path string) (DiskUsage, error) // ReadDiskUsage; replaced in tests
}

func NewSelfMonitorService(database *gorm.DB, logger *utils.Logger, cfg *config.Config, diagnostics *RuntimeDiagnosticsService) *SelfMonitorService {
	reports := NewReportService(database, logger, cfg)
	reports.SetDiagnostics(diagnostics)
	return &SelfMonitorService{
		db:           database,
		logger:       logger,
		cfg:          cfg,
		reports:      reports,
		alerts:       NewAlertService(database, logger, cfg),
		httpClient:   &http.Client{Timeout: 10 * time.Second},
		directQuotas: map[string]directQuota{},
		readDisk:     ReadDiskUsage,
	}
}

// Run checks every 30s and sends the dead-man ping every minute until ctx ends.
func (s *SelfMonitorService) Run(ctx context.Context) {
	check := time.NewTicker(selfMonitorInterval)
	defer check.Stop()
	ping := time.NewTicker(deadManInterval)
	defer ping.Stop()

	s.pingDeadMan(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-check.C:
			s.runCheck(ctx, now.UTC())
		case <-ping.C:
			s.pingDeadMan(ctx)
		}
	}
}

// Check runs every self-monitor check: data-directory storage, then Worker
// liveness. One check failing never stops the other from running.
func (s *SelfMonitorService) Check(ctx context.Context, now time.Time) error {
	storageErr := s.checkStorage(now)
	workerErr := s.checkWorker(ctx, now)
	return errors.Join(storageErr, workerErr)
}

// checkWorker records the Worker's liveness and, if the Worker is down, delivers pending alerts itself.
//
// A Worker that registered once and is now gone must stay loud: the retention job
// prunes core_worker_statuses rows after worker_status_retention_days, so "no
// rows" alone cannot mean "never had a Worker". The "Core worker" monitor is
// created the first time a Worker is seen and is never removed by retention, so
// its existence is the durable marker that a Worker is expected.
func (s *SelfMonitorService) checkWorker(ctx context.Context, now time.Time) error {
	if s.cfg.WorkerNotExpected {
		// ORION_WORKER_EXPECTED=false: nothing to watch. Keep delivering alerts from here.
		s.resetDirect("core-worker")
		if err := s.resolveRemovedSystemMonitor(coreWorkerMonitorID); err != nil {
			return err
		}
		_, err := s.alerts.ProcessDueDeliveries(selfMonitorDispatchCap)
		return err
	}
	staleAfter := time.Duration(s.cfg.CoreWorkerStaleSeconds) * time.Second
	diag, err := NewWorkerDiagnosticsService(s.db, s.logger).GetDiagnostics(ctx, staleAfter, now)
	if err != nil {
		return err
	}
	workerGone := false
	if diag.WorkerCount == 0 {
		var known int64
		if err := s.db.Model(&db.Monitor{}).Where("id = ?", coreWorkerMonitorID).Count(&known).Error; err != nil {
			return err
		}
		if known == 0 {
			// No Worker has ever registered. There is nothing to watch, but alerts still
			// have to go out (API-only runs, a forgotten Worker container); leases make
			// this safe if a Worker does appear.
			s.warnNoWorkerOnce()
			_, err := s.alerts.ProcessDueDeliveries(selfMonitorDispatchCap)
			return err
		}
		workerGone = true
		s.logger.Warn("A Core worker registered before but no worker status row exists any more (stopped and pruned); reporting the Core worker as down")
	}

	healthy := diag.OnlineCount > 0
	if err := s.ensureWorkerMonitor(); err != nil {
		if errors.Is(err, errSystemMonitorRemoved) {
			// The user deleted or disabled the Core worker monitor on purpose: do not recreate
			// it, close any open incident, and keep delivering alerts if the Worker is gone.
			s.resetDirect("core-worker")
			if rerr := s.resolveRemovedSystemMonitor(coreWorkerMonitorID); rerr != nil {
				return rerr
			}
			if !healthy {
				_, derr := s.alerts.ProcessDueDeliveries(selfMonitorDispatchCap)
				return derr
			}
			return nil
		}
		return err
	}
	if healthy {
		s.resetDirect("core-worker")
	}
	health := "up"
	if !healthy {
		health = "down"
	}
	_, reportErr := s.reports.StoreMonitorReport(coreWorkerMonitorID, MonitorReportPayload{
		Timestamp: now.Format(time.RFC3339),
		Health:    health,
		Metrics: map[string]any{
			"runner":                "core",
			"type":                  "core-worker-liveness",
			"workers_online":        diag.OnlineCount,
			"workers_stale":         diag.StaleCount,
			"workers_missing":       workerGone,
			"stale_after_seconds":   int(staleAfter.Seconds()),
			"oldest_heartbeat_secs": oldestHeartbeatAge(diag),
		},
	})
	if reportErr != nil && !healthy {
		s.notifyDirect("core-worker", "Core worker is down and Core cannot record it",
			"The Core worker is not running and Core could not store the report that would page about it ("+reportErr.Error()+"). Checks, heartbeat monitors and alert delivery are not running.", now)
	}

	var dispatchErr error
	if !healthy {
		// Drain even when the report write failed: earlier deliveries may still be due.
		_, dispatchErr = s.alerts.ProcessDueDeliveries(selfMonitorDispatchCap)
	}
	return errors.Join(reportErr, dispatchErr)
}

func (s *SelfMonitorService) warnNoWorkerOnce() {
	s.noWorkerWarning.Do(func() {
		s.logger.Warn("No Core worker has registered; the API process is delivering alerts itself. Run orion-core-worker for Core monitors, heartbeats and scheduled delivery.")
	})
}

func oldestHeartbeatAge(diag CoreWorkerDiagnostics) int64 {
	var oldest int64
	for _, w := range diag.Workers {
		oldest = max(oldest, w.HeartbeatAgeSeconds)
	}
	return oldest
}

func (s *SelfMonitorService) ensureWorkerMonitor() error {
	description := "Orion Core's own monitor worker. Down means checks, heartbeat monitors and alert delivery are not running."
	return s.ensureSystemMonitor(coreWorkerMonitorID, coreWorkerMonitorName, "core-worker", description)
}

func (s *SelfMonitorService) ensureSystemMonitor(id, name, monitorType, description string) error {
	var existing db.Monitor
	err := s.db.Where("id = ?", id).First(&existing).Error
	if err == nil {
		if existing.Lifecycle != "active" {
			return errSystemMonitorRemoved
		}
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	owner, err := NewIncidentService(s.db, s.logger, s.cfg).ensureCoreOwnerNode("")
	if err != nil {
		return err
	}
	return s.db.Create(&db.Monitor{
		ID:                       id,
		NodeID:                   owner.ID,
		Name:                     name,
		System:                   true,
		Description:              &description,
		Type:                     monitorType,
		Lifecycle:                "active",
		Health:                   "unknown",
		ComputedHealth:           "unknown",
		IncidentState:            "unknown",
		ReportingIntervalSeconds: int(selfMonitorInterval.Seconds()),
	}).Error
}

func (s *SelfMonitorService) pingDeadMan(ctx context.Context) {
	if s.cfg.DeadManURL == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.DeadManURL, nil)
	if err != nil {
		s.logger.Error("Invalid ORION_DEADMAN_URL", "error", err)
		return
	}
	req.Header.Set("User-Agent", "orion-core-deadman/1")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		s.logger.Warn("Dead-man ping failed", "error", err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		s.logger.Warn("Dead-man ping answered with an error status", "status", resp.StatusCode)
	}
}
