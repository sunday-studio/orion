package service

import (
	"errors"
	"orion/core/internal/db"

	"gorm.io/gorm"
)

// errAutoAlertNeedsIncident is returned when a monitor asks for an alert without an incident.
var errAutoAlertNeedsIncident = errors.New("auto_alert needs auto_incident, because an alert is about an incident")

// monitorAutoSettings reads the incident and alert switches that apply to a monitor: a Core monitor
// reads its own config, a Node monitor reads its definition (matched by node and name). Anything else,
// including Core's own self-monitoring, keeps both on.
func monitorAutoSettings(database *gorm.DB, monitor db.Monitor) (autoIncident bool, autoAlert bool) {
	var config db.CoreMonitorConfig
	if err := database.Select("auto_incident", "auto_alert").Where("monitor_id = ?", monitor.ID).Limit(1).Find(&config).Error; err == nil {
		var found int64
		database.Model(&db.CoreMonitorConfig{}).Where("monitor_id = ?", monitor.ID).Count(&found)
		if found > 0 {
			return config.AutoIncident, config.AutoAlert && config.AutoIncident
		}
	}
	var def db.NodeMonitorDefinition
	res := database.Select("auto_incident", "auto_alert").Where("node_id = ? AND name = ?", monitor.NodeID, monitor.Name).Limit(1).Find(&def)
	if res.Error == nil && res.RowsAffected > 0 {
		return def.AutoIncident, def.AutoAlert && def.AutoIncident
	}
	return true, true
}

// resolveAutoFlags turns optional request values into the two stored switches. A missing value keeps
// the current one (the default for a new monitor); turning the incident off also turns the alert off
// unless the request says otherwise, and an alert without an incident is rejected.
func resolveAutoFlags(incident, alert *bool, currentIncident, currentAlert bool) (bool, bool, error) {
	nextIncident, nextAlert := currentIncident, currentAlert
	if incident != nil {
		nextIncident = *incident
		if !nextIncident && alert == nil {
			nextAlert = false
		}
	}
	if alert != nil {
		nextAlert = *alert
	}
	if nextAlert && !nextIncident {
		return false, false, errAutoAlertNeedsIncident
	}
	return nextIncident, nextAlert, nil
}

// storeAutoFlags writes the switches with an explicit update, because GORM would turn a false on
// create into the column default (true).
func storeAutoFlags(tx *gorm.DB, model any, where string, id string, autoIncident, autoAlert bool) error {
	if autoIncident && autoAlert {
		return nil
	}
	err := tx.Model(model).Where(where, id).Updates(map[string]any{"auto_incident": autoIncident, "auto_alert": autoAlert}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return err
}
