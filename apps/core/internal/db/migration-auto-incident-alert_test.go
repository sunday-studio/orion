package db

import (
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAutoIncidentAlertMigrationDefaultsToOnAndBackfillsDiskMonitors(t *testing.T) {
	database, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(database); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	nodes := []Node{
		{ID: "n-linux", MachineId: "m1", Name: "linux", OS: "linux", Arch: "amd64", Token: "t1", DefaultAutoIncident: true, DefaultAutoAlert: true},
		{ID: "n-mac", MachineId: "m2", Name: "mac", OS: "darwin", Arch: "arm64", Token: "t2", DefaultAutoIncident: true, DefaultAutoAlert: true},
		{ID: "n-has-disk", MachineId: "m3", Name: "has", OS: "linux", Arch: "amd64", Token: "t3", DefaultAutoIncident: true, DefaultAutoAlert: true},
		{ID: "n-system", MachineId: "m4", Name: "core", OS: "linux", Arch: "amd64", Token: "t4", System: true, DefaultAutoIncident: true, DefaultAutoAlert: true},
		{ID: "n-gone", MachineId: "m5", Name: "gone", OS: "linux", Arch: "amd64", Token: "t5", DeletedAt: now, DefaultAutoIncident: true, DefaultAutoAlert: true},
	}
	for _, n := range nodes {
		if err := database.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Create(&NodeMonitorDefinition{ID: "d-own", NodeID: "n-has-disk", Name: "/data", CheckType: "disk", Params: "{}", IntervalSeconds: 30, FailAfter: 2, CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile("migrations/000063_auto_incident_alert_defaults.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	backfill := string(raw)[strings.Index(string(raw), "INSERT INTO node_monitor_definitions"):]
	if err := database.Exec(backfill).Error; err != nil {
		t.Fatalf("backfill: %v", err)
	}

	var defs []NodeMonitorDefinition
	database.Order("node_id").Find(&defs)
	byNode := map[string]NodeMonitorDefinition{}
	for _, d := range defs {
		if d.Name == "Disk /" {
			byNode[d.NodeID] = d
		}
	}
	if len(byNode) != 2 || byNode["n-linux"].ID == "" || byNode["n-mac"].ID == "" {
		t.Fatalf("backfilled = %+v, want only the linux and mac servers", byNode)
	}
	if d := byNode["n-linux"]; d.Params != `{"path":"/","threshold_percent":90}` || d.IntervalSeconds != 60 || d.FailAfter != 3 || d.CreatedBy != "system:default" || !d.AutoIncident || !d.AutoAlert {
		t.Fatalf("linux default = %+v", d)
	}
	if d := byNode["n-mac"]; !strings.Contains(d.Params, "/System/Volumes/Data") {
		t.Fatalf("mac default = %+v, want the data volume", d)
	}
}
