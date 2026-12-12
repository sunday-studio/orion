-- Per-monitor switches: open an incident when the monitor fails, and send an alert for it.
-- Existing monitors already behave as "both on", so both default to 1 and nothing changes for them.
ALTER TABLE core_monitor_configs ADD COLUMN auto_incident INTEGER NOT NULL DEFAULT 1;
ALTER TABLE core_monitor_configs ADD COLUMN auto_alert INTEGER NOT NULL DEFAULT 1;
ALTER TABLE node_monitor_definitions ADD COLUMN auto_incident INTEGER NOT NULL DEFAULT 1;
ALTER TABLE node_monitor_definitions ADD COLUMN auto_alert INTEGER NOT NULL DEFAULT 1;

-- A server's defaults for the monitors created on it later; they are copied at creation time.
ALTER TABLE nodes ADD COLUMN default_auto_incident INTEGER NOT NULL DEFAULT 1;
ALTER TABLE nodes ADD COLUMN default_auto_alert INTEGER NOT NULL DEFAULT 1;
ALTER TABLE nodes ADD COLUMN default_disk_monitor_dismissed INTEGER NOT NULL DEFAULT 0;

-- Whether the incident sends alerts, decided when it opens so a later toggle cannot orphan a recovery message.
ALTER TABLE incidents ADD COLUMN alerting INTEGER NOT NULL DEFAULT 1;

-- Every existing server without a disk check gets the default "Disk /" monitor (90 percent, every 60 s,
-- fail after 3). macOS uses the data volume because "/" is the read-only system volume.
INSERT INTO node_monitor_definitions (id, node_id, name, check_type, params, interval_seconds, fail_after, created_by, created_at, failure_reason, auto_incident, auto_alert)
SELECT 'node_monitor_def_' || lower(hex(randomblob(8))), n.id, 'Disk /', 'disk',
       CASE WHEN lower(n.os) = 'darwin' THEN '{"path":"/System/Volumes/Data","threshold_percent":90}' ELSE '{"path":"/","threshold_percent":90}' END,
       60, 3, 'system:default', CURRENT_TIMESTAMP, '', 1, 1
FROM nodes n
WHERE n.system = 0
  AND (n.deleted_at IS NULL OR n.deleted_at = '' OR n.deleted_at < '0002-01-01')
  AND NOT EXISTS (SELECT 1 FROM node_monitor_definitions d WHERE d.node_id = n.id AND (d.check_type = 'disk' OR d.name = 'Disk /'));
