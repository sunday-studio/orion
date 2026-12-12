package service

import (
	"encoding/json"
	"orion/core/internal/db"
	"orion/core/internal/utils"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	defaultDiskMonitorActor    = "system:default"
	defaultDiskMonitorName     = "Disk /"
	defaultDiskThresholdPct    = 90
	defaultDiskIntervalSeconds = 60
	defaultDiskFailAfter       = 3
)

// defaultDiskPath is the filesystem the default disk monitor watches. On macOS "/" is the read-only
// system volume, so the data volume is the one that fills up.
func defaultDiskPath(osName string) string {
	if strings.EqualFold(strings.TrimSpace(osName), "darwin") {
		return "/System/Volumes/Data"
	}
	return "/"
}

// ensureDefaultDiskMonitor gives a server the default "Disk /" monitor so a full disk raises an incident
// without any setup. It does nothing when the server already has a disk monitor or when the default was
// deleted before, so a monitor the operator removed never comes back. Failure is logged, never fatal.
func ensureDefaultDiskMonitor(database *gorm.DB, logger *utils.Logger, node db.Node) {
	if node.System || node.DefaultDiskMonitorDismissed {
		return
	}
	var existing int64
	if err := database.Model(&db.NodeMonitorDefinition{}).Where("node_id = ? AND (check_type = ? OR name = ?)", node.ID, "disk", defaultDiskMonitorName).Count(&existing).Error; err != nil || existing > 0 {
		return
	}
	params, _ := json.Marshal(map[string]any{"path": defaultDiskPath(node.OS), "threshold_percent": defaultDiskThresholdPct})
	def := db.NodeMonitorDefinition{
		ID: utils.GenerateID("node_monitor_def"), NodeID: node.ID, Name: defaultDiskMonitorName, CheckType: "disk", Params: string(params),
		IntervalSeconds: defaultDiskIntervalSeconds, FailAfter: defaultDiskFailAfter, AutoIncident: node.DefaultAutoIncident, AutoAlert: node.DefaultAutoAlert,
		CreatedBy: defaultDiskMonitorActor, CreatedAt: time.Now().UTC(),
	}
	if err := database.Create(&def).Error; err != nil {
		logger.Warn("Could not create the default disk monitor", "node_id", node.ID, "error", err)
		return
	}
	_ = storeAutoFlags(database, &db.NodeMonitorDefinition{}, "id = ?", def.ID, def.AutoIncident, def.AutoAlert)
}
