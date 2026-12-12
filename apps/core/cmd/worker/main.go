package main

import (
	"context"
	"log"
	"orion/core/internal/config"
	"orion/core/internal/db"
	"orion/core/internal/logstore"
	"orion/core/internal/service"
	"orion/core/internal/shared"
	"orion/core/internal/utils"
	"orion/core/internal/worker"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

const playwrightRunnerEnv = "ORION_PLAYWRIGHT_RUNNER"

func main() {
	logger := utils.NewLogger()

	cfg, err := shared.LoadConfig(".env")
	if err != nil {
		logger.Fatal("Failed to load config", "error", err)
	}

	if len(os.Args) > 1 && strings.EqualFold(os.Args[1], "healthcheck") {
		if err := runHealthcheck(cfg); err != nil {
			log.Fatal(err)
		}
		return
	}

	logger.Info("Starting Orion Core monitor worker", "worker_id", cfg.CoreWorkerID)
	if strings.TrimSpace(os.Getenv(playwrightRunnerEnv)) == "" {
		logger.Warn("Playwright transaction runtime is not configured", "env", playwrightRunnerEnv, "behavior", "playwright monitors report runtime_unavailable until a runner executable is configured", "docs", "docs/deployment/core-docker.md#playwright-transaction-runtime")
	} else {
		logger.Info("Playwright transaction runtime configured", "env", playwrightRunnerEnv)
	}

	database, err := shared.OpenMigratedDatabase(cfg)
	if err != nil {
		logger.Fatal("Failed to initialize database", "error", err)
	}
	defer shared.CloseDatabase(database, logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	diagnostics := service.NewWorkerDiagnosticsService(database, logger)
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		if err := runHeartbeatLoop(ctx, diagnostics, cfg, logger); err != nil {
			logger.Error("Core monitor worker diagnostics stopped", "error", err)
			stop()
		}
	}()

	// The Worker also records its own log lines (Internal logs), so it opens logs.db with a writer;
	// the API process still owns product log ingest and retention.
	logStore, err := logstore.Open(cfg.DataDir, logger, cfg.LogsQueueMax)
	if err != nil {
		logger.Warn("Product logs database unavailable; log alerts and internal logs are disabled in this Worker", "error", err)
	} else {
		defer logStore.Close()
		logger.AttachSink(logstore.NewCoreLogSink(logStore, "worker"))
	}

	// The Public Core URL can be changed in Settings while the Worker runs.
	cfg.SetPublicURLOverride(service.SavedPublicURL(database))
	// The Resend key and sender saved in Settings are refreshed the same way.
	refreshEmailOverride := func() {
		override, err := service.LoadEmailOverride(database, func(msg string) { logger.Warn(msg) })
		if err != nil {
			// Keep the override already applied; a busy database must not switch saved mail off.
			logger.Warn("Could not refresh the saved email settings; keeping the previous ones", "error", err)
			return
		}
		cfg.SetEmailOverride(override)
	}
	refreshEmailOverride()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cfg.SetPublicURLOverride(service.SavedPublicURL(database))
				refreshEmailOverride()
			}
		}
	}()

	app := worker.NewApp(database, logger, worker.Options{
		WorkerID:    cfg.CoreWorkerID,
		Config:      cfg,
		Concurrency: cfg.CoreWorkerConcurrency,
		LogStore:    logStore,
	})
	if err := app.Run(ctx); err != nil {
		logger.Fatal("Core monitor worker stopped with error", "error", err)
	}
	<-heartbeatDone
}

func runHealthcheck(cfg *config.Config) error {
	return db.CheckHealth(context.Background(), cfg.DataDir)
}

func runHeartbeatLoop(ctx context.Context, diagnostics *service.WorkerDiagnosticsService, cfg *config.Config, logger *utils.Logger) error {
	hostname, _ := os.Hostname()
	startedAt := time.Now().UTC()
	interval := time.Duration(cfg.CoreWorkerHeartbeatSeconds) * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	writeHeartbeat := func(writeCtx context.Context, status string) error {
		return diagnostics.RecordHeartbeat(writeCtx, service.WorkerHeartbeat{
			WorkerID:        cfg.CoreWorkerID,
			Hostname:        hostname,
			Status:          status,
			Version:         version,
			StartedAt:       startedAt,
			LastHeartbeatAt: time.Now().UTC(),
		})
	}

	if err := writeHeartbeat(ctx, "running"); err != nil {
		return err
	}
	logger.Info("Core monitor worker diagnostics heartbeat started", "worker_id", cfg.CoreWorkerID, "interval_seconds", cfg.CoreWorkerHeartbeatSeconds)

	for {
		select {
		case <-ctx.Done():
			stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if err := writeHeartbeat(stopCtx, "stopping"); err != nil {
				logger.Warn("Failed to write stopping heartbeat", "error", err)
			}
			cancel()
			logger.Info("Core monitor worker stopped", "worker_id", cfg.CoreWorkerID)
			return nil
		case <-ticker.C:
			if err := writeHeartbeat(ctx, "running"); err != nil {
				logger.Error("Failed to write Core monitor worker heartbeat", "error", err)
				return err
			}
		}
	}
}
