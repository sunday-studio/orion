package api

import (
	"orion/core/internal/db"
	"orion/core/internal/service"
	"orion/core/internal/utils"
	"time"

	"github.com/gin-gonic/gin"
)

// getSystemHealth retrieves overall system health summary
// @Summary      Get system health summary
// @Description  Get overall system health summary including node and monitor counts
// @Tags         health
// @Accept       json
// @Produce      json
// @ID           getHealthSummary
// @Success      200  {object}  utils.APIResponse{data=object{overall_health=string,nodes=object{total=int},monitors=object{total=int,up=int,down=int,degraded=int,unknown=int,stale=int}}}
// @Failure      500  {object}  utils.APIResponse
// @Router       /v1/health/summary [get]
func (s *Server) getSystemHealth(c *gin.Context) {
	healthService := service.NewHealthService(s.db, s.logger)
	config := service.DefaultHealthConfig()

	// Get all active nodes
	var nodes []db.Node
	if err := s.db.Where("(deleted_at IS NULL OR deleted_at = ?) AND system = ?", time.Time{}, false).Find(&nodes).Error; err != nil {
		s.logger.Error("Failed to get nodes", "error", err)
		utils.InternalError(c, "Failed to get system health", err)
		return
	}

	totalNodes := len(nodes)
	totalMonitors := 0
	upCount := 0
	downCount := 0
	degradedCount := 0
	unknownCount := 0
	staleCount := 0

	// Get all active monitors
	var monitors []db.Monitor
	if err := s.db.Where("lifecycle = ?", "active").Find(&monitors).Error; err != nil {
		s.logger.Error("Failed to get monitors", "error", err)
		utils.InternalError(c, "Failed to get system health", err)
		return
	}

	// Core's own monitors count toward overall_health (the header chip) but not toward the reported numbers.
	var sysDown, sysDegraded, sysStale, sysUnknown bool
	totalMonitors = 0
	for _, monitor := range monitors {
		if !monitor.System {
			totalMonitors++
		}
	}

	staleMonitorIDs := map[string]struct{}{}
	staleMonitors, err := healthService.DetectStaleMonitors(config)
	if err != nil {
		s.logger.Error("Failed to detect stale monitors", "error", err)
	} else {
		for _, monitor := range staleMonitors {
			staleMonitorIDs[monitor.ID] = struct{}{}
		}
	}

	// Compute health for each monitor
	for _, monitor := range monitors {
		if _, stale := staleMonitorIDs[monitor.ID]; stale {
			if monitor.System {
				sysStale = true
			} else {
				staleCount++
			}
			continue
		}

		computedHealth, err := healthService.ComputeMonitorHealth(monitor.ID, config)
		if err != nil {
			computedHealth = "unknown"
		}

		switch computedHealth {
		case "up":
			if !monitor.System {
				upCount++
			}
		case "down":
			if monitor.System {
				sysDown = true
			} else {
				downCount++
			}
		case "degraded":
			if monitor.System {
				sysDegraded = true
			} else {
				degradedCount++
			}
		default:
			if monitor.System {
				sysUnknown = true
			} else {
				unknownCount++
			}
		}
	}

	// Determine overall system health
	var overallHealth string
	if downCount > 0 || sysDown {
		overallHealth = "down"
	} else if degradedCount > 0 || sysDegraded {
		overallHealth = "degraded"
	} else if staleCount > 0 || sysStale {
		overallHealth = "stale"
	} else if unknownCount > 0 || (sysUnknown && totalMonitors > 0) {
		overallHealth = "unknown"
	} else {
		overallHealth = "up"
	}

	utils.SuccessResponse(c, 200, "System health retrieved successfully", gin.H{
		"overall_health": overallHealth,
		"nodes": gin.H{
			"total": totalNodes,
		},
		"monitors": gin.H{
			"total":    totalMonitors,
			"up":       upCount,
			"down":     downCount,
			"degraded": degradedCount,
			"unknown":  unknownCount,
			"stale":    staleCount,
		},
	})
}

// getCoreWorkerDiagnostics retrieves Core monitor worker process state.
// @Summary      Get Core worker diagnostics
// @Description  Get Core monitor worker heartbeat state without affecting Core API health
// @Tags         health
// @Accept       json
// @Produce      json
// @ID           getCoreWorkerDiagnostics
// @Success      200  {object}  utils.APIResponse{data=object{api=object,worker=object}}
// @Failure      500  {object}  utils.APIResponse
// @Router       /v1/diagnostics/core-worker [get]
func (s *Server) getCoreWorkerDiagnostics(c *gin.Context) {
	staleAfter := time.Duration(s.cfg.CoreWorkerStaleSeconds) * time.Second
	workerDiagnostics, err := s.workerDiagnosticsService.GetDiagnostics(c.Request.Context(), staleAfter, time.Now().UTC())
	if err != nil {
		utils.InternalError(c, "Failed to get Core worker diagnostics", err)
		return
	}

	utils.SuccessResponse(c, 200, "Core worker diagnostics retrieved successfully", gin.H{
		"api": gin.H{
			"status":  "healthy",
			"service": "orion-core",
		},
		"worker": workerDiagnostics,
	})
}

// getCoreDiagnostics retrieves Core runtime ingestion and SQLite diagnostics.
// @Summary      Get Core diagnostics
// @Description  Get Core runtime request, ingestion, report write, incident reconciliation, SQLite, and slow-operation diagnostics, plus data-directory disk usage and self-monitor state
// @Tags         health
// @Accept       json
// @Produce      json
// @ID           getCoreDiagnostics
// @Success      200  {object}  utils.APIResponse{data=object{api=object,metrics=service.RuntimeDiagnosticsSnapshot,disk=service.DiskStatus,self_monitor=service.SelfMonitorStatus}}
// @Failure      500  {object}  utils.APIResponse
// @Router       /v1/diagnostics/core [get]
func (s *Server) getCoreDiagnostics(c *gin.Context) {
	metrics, err := s.runtimeDiagnosticsService.Snapshot(c.Request.Context())
	if err != nil {
		utils.InternalError(c, "Failed to get Core diagnostics", err)
		return
	}

	data := gin.H{
		"api": gin.H{
			"status":  "healthy",
			"service": "orion-core",
		},
		"metrics": metrics,
	}
	// disk is omitted when statfs is unavailable; self_monitor when no self-monitor runs in this process.
	if usage, err := service.ReadDiskUsage(s.cfg.DataDir); err == nil {
		data["disk"] = service.EvaluateDisk(usage, s.cfg)
	}
	if s.selfMonitor != nil {
		data["self_monitor"] = s.selfMonitor.Status()
	}
	utils.SuccessResponse(c, 200, "Core diagnostics retrieved successfully", data)
}

// getHealthIssues retrieves all health issues in the system
// @Summary      Get health issues
// @Description  Get a list of all monitors with health issues (down, degraded, or stale)
// @Tags         health
// @Accept       json
// @Produce      json
// @ID           getHealthIssues
// @Success      200  {object}  utils.APIResponse{data=HealthIssuesResponse}
// @Failure      500  {object}  utils.APIResponse
// @Router       /v1/health/issues [get]
func (s *Server) getHealthIssues(c *gin.Context) {
	healthService := service.NewHealthService(s.db, s.logger)
	config := service.DefaultHealthConfig()

	// Get all active monitors
	var monitors []db.Monitor
	if err := s.db.Where("lifecycle = ?", "active").Find(&monitors).Error; err != nil {
		s.logger.Error("Failed to get monitors", "error", err)
		utils.InternalError(c, "Failed to get health issues", err)
		return
	}

	var issues []gin.H

	// Check each monitor for issues
	for _, monitor := range monitors {
		computedHealth, err := healthService.ComputeMonitorHealth(monitor.ID, config)
		if err != nil {
			continue
		}

		if computedHealth == "down" || computedHealth == "degraded" {
			// Get node info
			var node db.Node
			if err := s.db.Where("id = ?", monitor.NodeID).First(&node).Error; err != nil {
				continue
			}

			issues = append(issues, gin.H{
				"monitor_id":   monitor.ID,
				"monitor_name": monitor.Name,
				"monitor_type": monitor.Type,
				"health":       computedHealth,
				"node_id":      monitor.NodeID,
				"node_name":    node.Name,
			})
		}
	}

	// Check for stale monitors
	staleMonitors, err := healthService.DetectStaleMonitors(config)
	if err != nil {
		s.logger.Error("Failed to detect stale monitors", "error", err)
	} else {
		for _, monitor := range staleMonitors {
			var node db.Node
			if err := s.db.Where("id = ?", monitor.NodeID).First(&node).Error; err != nil {
				continue
			}

			issues = append(issues, gin.H{
				"monitor_id":   monitor.ID,
				"monitor_name": monitor.Name,
				"monitor_type": monitor.Type,
				"health":       "stale",
				"issue_type":   "stale_data",
				"node_id":      monitor.NodeID,
				"node_name":    node.Name,
			})
		}
	}

	issues = s.enrichHealthIssues(issues)
	utils.SuccessResponse(c, 200, "Health issues retrieved successfully", gin.H{
		"issues": issues,
		"count":  len(issues),
	})
}

// getIncidentCandidates retrieves monitors that are candidates for incidents
// @Summary      Get incident candidates
// @Description  Get a list of monitors that are candidates for incidents based on failing health status or stale reports
// @Tags         health
// @Accept       json
// @Produce      json
// @ID           getIncidentsCandidates
// @Success      200  {object}  utils.APIResponse{data=IncidentCandidatesResponse}
// @Failure      500  {object}  utils.APIResponse
// @Router       /v1/incidents/candidates [get]
func (s *Server) getIncidentCandidates(c *gin.Context) {
	healthService := service.NewHealthService(s.db, s.logger)
	config := service.DefaultHealthConfig()

	// Get all active monitors
	var monitors []db.Monitor
	if err := s.db.Where("lifecycle = ?", "active").Find(&monitors).Error; err != nil {
		s.logger.Error("Failed to get monitors", "error", err)
		utils.InternalError(c, "Failed to get incident candidates", err)
		return
	}

	var candidates []gin.H
	candidateMonitorIDs := map[string]struct{}{}

	// Check each monitor for incident candidates (down or degraded)
	for _, monitor := range monitors {
		computedHealth, err := healthService.ComputeMonitorHealth(monitor.ID, config)
		if err != nil {
			continue
		}

		if computedHealth == "down" || computedHealth == "degraded" {
			// Get node info
			var node db.Node
			if err := s.db.Where("id = ?", monitor.NodeID).First(&node).Error; err != nil {
				continue
			}
			if node.InMaintenance(time.Now().UTC()) {
				continue
			}

			// Get recent reports to determine severity
			var recentReports []db.MonitorReport
			if err := s.db.Where("monitor_id = ?", monitor.ID).
				Order("created_at DESC").
				Limit(5).
				Find(&recentReports).Error; err == nil {
				downCount := 0
				for _, report := range recentReports {
					if report.Health == "down" {
						downCount++
					}
				}

				severity := "low"
				if downCount >= 3 {
					severity = "high"
				} else if downCount >= 1 {
					severity = "medium"
				}

				candidates = append(candidates, gin.H{
					"monitor_id":   monitor.ID,
					"monitor_name": monitor.Name,
					"monitor_type": monitor.Type,
					"health":       computedHealth,
					"severity":     severity,
					"node_id":      monitor.NodeID,
					"node_name":    node.Name,
					"down_count":   downCount,
				})
				candidateMonitorIDs[monitor.ID] = struct{}{}
			}
		}
	}

	staleMonitors, err := healthService.DetectStaleMonitors(config)
	if err != nil {
		s.logger.Error("Failed to detect stale incident candidates", "error", err)
	} else {
		for _, monitor := range staleMonitors {
			if _, exists := candidateMonitorIDs[monitor.ID]; exists {
				continue
			}

			var node db.Node
			if err := s.db.Where("id = ?", monitor.NodeID).First(&node).Error; err != nil {
				continue
			}
			if node.InMaintenance(time.Now().UTC()) {
				continue
			}

			candidates = append(candidates, gin.H{
				"monitor_id":   monitor.ID,
				"monitor_name": monitor.Name,
				"monitor_type": monitor.Type,
				"health":       "stale",
				"issue_type":   "stale_data",
				"severity":     "high",
				"node_id":      monitor.NodeID,
				"node_name":    node.Name,
				"down_count":   0,
			})
			candidateMonitorIDs[monitor.ID] = struct{}{}
		}
	}

	dismissed, err := s.activeCandidateDismissals()
	if err != nil {
		s.logger.Error("Failed to load candidate dismissals", "error", err)
		utils.InternalError(c, "Failed to get incident candidates", err)
		return
	}
	candidates = s.enrichCandidates(filterDismissedCandidates(candidates, dismissed))

	utils.SuccessResponse(c, 200, "Incident candidates retrieved successfully", gin.H{
		"candidates": candidates,
		"count":      len(candidates),
	})
}
