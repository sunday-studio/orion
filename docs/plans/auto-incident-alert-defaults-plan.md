# Auto incident and alert defaults plan

Status: **done**, implemented and released in 0.6.0 (2026-12-13). Design record; the shipped behaviour, decisions and review verdicts are in [M7: Alerting and email](../milestones/m7-alerting-and-email.md) and the user-facing guide is [upgrade notes 0.6.0](../deployment/upgrade-notes-0.6.0.md). Where this plan and the shipped behaviour differ, the milestone and the notes win. The final design is as planned; the one operator-facing addition is `ORION_NODE_FAIL_AFTER_ENFORCE=false` as an escape hatch (D-064, D-065).

## Goal

When a server or monitor fails (after its fail-after threshold), two behaviours, each a toggle, both ON
by default for new servers and monitors:

1. automatically create an incident;
2. automatically send an alert message.

Also: every enrolled server gets a default disk-space monitor so a full disk alerts without setup.

## Current state (verified in code)

- **Incidents are always automatic.** `IncidentService.ReconcileMonitorReport`
  (`apps/core/internal/service/incident-service.go`) opens or updates an incident on a `down`,
  `degraded` or `stale` report and resolves it on `up`. `SweepSilentMonitors`
  (`incident-silent-sweep-service.go`) does the same for monitors that stop reporting, and
  `incident-node-offline-service.go` for offline servers. There is no per-monitor opt-out; the only
  suppressions are maintenance windows (node, monitor, status-page maintenance).
- **Alerts are always automatic once an incident opens or resolves.** `openOrUpdateIncident`
  (`incident-lifecycle-service.go:179`), `incident-state-service.go:112/165/270` and
  `incident-manual-service.go:108` all call `AlertService.QueueIncidentNotifications`
  (`alert-service.go:132`). Routing: alert routes, then label routes, then a legacy fallback to every
  enabled channel (`queueLegacyIncidentNotifications`). Recovery is `incident_resolved`, gated only by
  channel `SubscribedEvents` and `ORION_ALERT_RECOVERY_NOTIFICATIONS` (default true).
- **No channel configured:** `queueLegacyIncidentNotifications` writes a `suppressed` delivery with
  error "no alert channels configured". The user sees it only in the delivery log; nothing nudges them.
- **Fail-after, Core monitors:** `CoreMonitorConfig.ConfirmationCheckCount` and
  `ConfirmationPeriodSeconds` (`db/core-monitor-models.go`) are enforced by
  `coreMonitorFailureConfirmed` (`incident-service.go` ~line 205) using `currentFailureStreak`.
  Default 0 means the first failure opens the incident. Console: `core-monitor-dialog.tsx`.
- **Fail-after, Node (server) monitors:** `NodeMonitorDefinition.FailAfter` (default 3, 1 to 20,
  `node-monitor-definition-service.go` `validateTiming`) is sent to the Node and stored only as monitor
  meta (`apps/node/internal/remotemon/remotemon.go:54`). `docs/node-core-contract.md` states "Core does
  not enforce it yet", and a grep of `apps/node` finds no counting. So the Console card promises a
  threshold that nothing applies today. This is the biggest gap and the plan fixes it first.
- **Console card:** `node-monitor-setup.view.tsx` (~line 169) has "Check every" and "Fail after" only.
  `monitor-edit.view.tsx` and `node-monitor-timing.tsx` edit the same two values. There are no toggles.
- **Disk check exists:** `check_type: disk` with `path` (default `/`) and `threshold_percent` (default
  90, 1 to 100) in `node-monitor-definition-service.go`; `node-discovery-accept.go` maps a discovered
  disk to it (90 percent, interval 30 s, fail after 2). The Node runs it as `disk-usage` and reports
  down above the threshold. There is only one threshold, no warn level.
- **Servers:** nodes have no alert or incident settings; their monitors carry the behaviour. Node
  registration (`NodeService.createNewNode`, `node-service.go:138`) creates no definitions.

## Recommended design

### Two flags on the monitor (and a server default)

Add `auto_incident` and `auto_alert` booleans, default true, on both monitor kinds:
`core_monitor_configs` and `node_monitor_definitions`. Server (node) rows get the same two columns as a
default that new monitors inherit at creation time; changing it later does not rewrite existing monitors.
Rationale: one place per monitor to read at decision time, and the server card is just the default.

Semantics:

| auto_incident | auto_alert | Result after fail-after is reached |
|---|---|---|
| on | on | incident opens, alert queued (today's behaviour) |
| on | off | incident opens, `QueueIncidentNotifications` is skipped for it; a `suppressed` delivery row "alerts turned off for this monitor" is written so the log explains it |
| off | off | health turns red and history records it, no incident |
| off | on | not allowed: an alert is about an incident. UI disables "alert" when "incident" is off; the API rejects the combination |

Recovery follows the incident: if an incident was opened with alerts on, its resolve sends the recovery
message (subject to `SubscribedEvents` and `ORION_ALERT_RECOVERY_NOTIFICATIONS`). Snapshot the decision
on the incident (`alerting bool`) when it opens, so toggling mid-incident cannot orphan a recovery.

Enforcement points: gate in `ReconcileMonitorReport` before `openOrUpdateIncident` (auto_incident) and
in `AlertService.QueueIncidentNotifications` via the incident's snapshot (auto_alert). Manual incidents
(`incident-manual-service.go`) always alert as today.

### Make fail-after real for Node monitors

Enforce in Core, not in each Node: count consecutive non-up reports for the monitor and open the
incident only once `FailAfter` is reached. Reuse `currentFailureStreak`; extend
`coreMonitorFailureConfirmed` into a general `failureConfirmed(monitorID)` that reads the node
definition when no `CoreMonitorConfig` exists. Look-up key: definition name (the Node reports under the
same name; `UNIQUE(node_id, name)`). Rationale: one code path, works for older Nodes, no wire change.

### Defaults

- New Core and Node monitors: `auto_incident=true`, `auto_alert=true`, fail after 3 checks for Node
  monitors (existing default), Core monitors keep 0 in the API but the Console form pre-fills 3 (so
  API-created monitors do not change behaviour; Console-created ones get the safer default).
- Recovery messages follow the same toggle (no separate recovery switch). The global
  `ORION_ALERT_RECOVERY_NOTIFICATIONS` stays as an operator kill switch.

### When no alert channel exists

Do not block anything. Instead:

- show a persistent Console banner and a Home/Overview checklist item "No alert channel yet: alerts
  are being suppressed" whenever `auto_alert` monitors exist and zero enabled channels do;
- the Alerting card shows an inline link "Add a channel" when none exists;
- keep writing the `suppressed` delivery row (already done) and add an `alerts.no_channel` counter to
  the existing overview payload so the banner has data without scanning deliveries.

### Existing monitors (migration)

Migration adds both columns with `DEFAULT 1`. Existing behaviour already equals "both on", so nothing
changes for them. Not migrating to "off" avoids silently dropping pages. For Node monitors, enabling
real fail-after enforcement changes behaviour (rows with fail_after 2 or 3 now wait for N failures):
call this out in the upgrade note and ship it behind the same release as the UI; consider a one-release
`ORION_NODE_FAIL_AFTER_ENFORCE` env defaulting to true as an escape hatch.

### Default disk monitor per server

On first successful registration (`createNewNode`) and, for existing servers, a one-time backfill in
the migration step or lazily at first node sync, create a `NodeMonitorDefinition` named
`Disk /` with `check_type=disk`, `path=/`, `threshold_percent=90`, `interval_seconds=60`, `fail_after=3`,
`created_by=system:default`. Rules:

- Two levels as requested: a `warning` at 80 percent and `critical` at 90. Today one definition has one
  threshold and the Node reports a single down state. Cheapest honest option: ship one `Disk /`
  definition at 90 percent (critical) now, and add `warn_threshold_percent` (optional, reports
  `degraded` between warn and threshold) as a follow-up that touches the Node check and
  `validateTiming`/`number()` params. See decision 3.
- Idempotent: skip if any disk definition for path `/` exists (`UNIQUE(node_id, name)` protects the
  name; also check params). A user who deletes it must not see it return: store a
  `default_disk_monitor_dismissed` marker on the node row on delete of a `system:default` definition.
- macOS: root filesystem `/` works but is the read-only system volume; use `/System/Volumes/Data` on
  darwin (decision 4 lists this). Windows is not a supported Node platform.
- Node containers (`docs/deployment/node-container.md`): `/` inside the container is the overlay;
  skip the default when the Node reports it runs in a container, or use the mounted host path.

## Data model, migration, API, OpenAPI

- Migration `000063_auto_incident_alert_defaults.up.sql`: `auto_incident INTEGER NOT NULL DEFAULT 1`,
  `auto_alert INTEGER NOT NULL DEFAULT 1` on `core_monitor_configs`, `node_monitor_definitions`, and
  `nodes` (as `default_auto_incident` / `default_auto_alert`); `incidents.alerting INTEGER NOT NULL
  DEFAULT 1`; `nodes.default_disk_monitor_dismissed INTEGER NOT NULL DEFAULT 0`. Models in
  `db/alert-models.go`, `db/core-monitor-models.go`, `db/models.go` per ownership.
- API (annotate routes, then `make generate-openapi`, `make generate-sdk`): add the two booleans to
  create and update request/response of core monitors (`core_monitor_management.go`) and node monitor
  definitions (`node_monitor_definitions.go`, `node_monitor_definition_update.go`, batch update,
  discovery accept), and to node settings. Validation error for alert-without-incident. Overview
  response gains `no_alert_channel`.
- Contract doc: update `docs/node-core-contract.md` (fail_after now enforced by Core; default disk
  definition; new fields).

## Console changes (apps/console)

- Alerting card (`node-monitor-setup.view.tsx`, `monitor-edit.view.tsx`, `node-monitor-timing.tsx`,
  `core-monitor-dialog.tsx`, `monitor-create-dialog.tsx`): below "Fail after" add two switches
  "Create an incident" and "Send an alert", both on; alert switch disabled when incident is off; helper
  text when no channel exists with a link to Alerts, Channels.
- Server detail: same two switches as "Defaults for new monitors on this server".
- Bulk bar (`monitor-bulk-bar.tsx`) and import (`import-model.ts`): carry the fields.
- Delivery log: show the new suppression reason string.
- Files stay under 500 lines: split the card into a shared `alerting-card.tsx` component.

## Test plan

- Core unit: failure confirmation for Node monitors (streak below N does not open, N opens, an `up`
  resets); auto_incident off opens no incident; auto_alert off opens an incident and writes a
  suppressed delivery; recovery sends only if the incident snapshot was alerting; API rejects
  alert-without-incident.
- Migration test: existing rows read `1/1`; DB at `000062` upgrades cleanly (`migration_test.go`
  pattern).
- Default disk: registration creates exactly one definition; re-register does not duplicate; delete
  then re-sync does not recreate.
- Console: switch interaction and disabled state; no-channel banner (Vitest).
- Run `cd apps/core && go test ./...`, `cd apps/console && npm run build`, `make code-line-limit`.

## PR-sized tasks

1. **apps/core**: migration and models for the flags, snapshot on incidents. No behaviour change.
2. **apps/core**: enforce `fail_after` for Node monitors in Core, with tests and contract doc note.
3. **apps/core**: honour `auto_incident` and `auto_alert` in `ReconcileMonitorReport` and
   `QueueIncidentNotifications`; API fields, OpenAPI, SDK regeneration.
4. **apps/console**: shared Alerting card with switches on create, edit, bulk, import, server defaults.
5. **apps/core + apps/console**: no-channel overview flag and banner.
6. **apps/core**: default `Disk /` definition on registration plus backfill and dismissal marker.
7. **docs**: `docs/node-core-contract.md`, `docs/architecture/node-monitors.md`, upgrade note for the
   release (fail_after enforcement is a behaviour change), getting-started mention.
8. **apps/core + apps/node** (follow-up): optional warn threshold for disk.

## Decisions needed from the owner

1. Enforce `fail_after` for Node monitors in Core now (task 2), accepting that it changes today's
   behaviour for existing monitors? Recommend yes, called out in the upgrade note.
2. Disallow "alert on, incident off"? Recommend yes (alerts are about incidents).
3. Disk: ship a single 90 percent critical threshold now and add the 80 percent warning as a follow-up,
   or block the feature on warn plus critical? Recommend single threshold first.
4. Default disk path on macOS (`/System/Volumes/Data`) and for containerised Nodes (skip)? Recommend
   as written above.
5. Backfill the default disk monitor onto existing servers, or new enrollments only? Recommend
   backfill, since "disk full alerts by default" is the point, with a dismissal marker.
6. Existing monitors migrate to both ON (no behaviour change). Recommend yes.
7. Should "server" get its own toggles beyond defaults for new monitors (for example offline-server
   incidents)? Recommend no for now; node-offline incidents stay always on.
8. No channel: banner only, or also an enrollment or first-run prompt in the Add server wizard?
   Recommend banner plus one line in the wizard's last step.
