# Upgrade notes: automatic incident and alert defaults

This change adds two switches to every monitor, "Create an incident" and "Send an alert", both on by default.
It also makes the "Fail after" setting of server monitors real, and gives every server a default disk-space
monitor. Core has one migration (`000063`). The Node has no change.

## Core

- Take a backup first ([SQLite backup and restore](../sqlite-backup-restore.md)), as for any upgrade. The
  migration adds columns and one set of rows; going back to the previous Core is safe, the new columns are
  ignored.
- **Existing monitors keep today's behaviour.** Both switches migrate to on, which is what every monitor did
  before, so no page is dropped.
- **Fail after is now enforced for server monitors.** Before, a Console-configured server monitor (disk,
  memory, process, port, service, container, pm2) opened an incident on its first failed report even though
  the card said "Fail after 3". Core now waits for that many failed reports in a row (an up report resets the
  count). After the upgrade, existing server monitors with a fail-after above 1 open their incident later than
  before: by `(fail_after - 1)` check intervals. To keep the old behaviour for one release, set
  `ORION_NODE_FAIL_AFTER_ENFORCE=false` on the API container (that is where Node reports are processed; set it on the Worker too). Monitors declared in a Node's own config file have no
  definition in Core and still open on the first failure.
- **Default disk monitor.** The migration adds a `Disk /` monitor (90 percent, every 60 seconds, fail after 3)
  to every existing server that has no disk monitor and no monitor named `Disk /`. On macOS it watches
  `/System/Volumes/Data`. Each Node picks it up at its next sync, within about a minute. New servers get it at
  registration. If you delete it, it stays deleted. Servers that already monitor a disk are untouched.
- **No alert channel.** If monitors send alerts and no alert channel is enabled, the Console shows a banner on
  Overview and Monitors. Alerts are still suppressed and logged in the delivery log, as before.
- **Alerts off.** A monitor with "Send an alert" off still opens its incident; the delivery log records one
  suppressed row, "alerts turned off for this monitor", for the opening and for the recovery.

## Nodes

No change is needed. A Node on any current version keeps working with this Core.
