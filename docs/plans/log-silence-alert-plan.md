# Log silence alert plan

Status: **done**, implemented and released in 0.6.0 (2026-12-13). Design record; the shipped behaviour, decisions and review verdicts are in [M7: Alerting and email](../milestones/m7-alerting-and-email.md) and the user-facing guide is [upgrade notes 0.6.0](../deployment/upgrade-notes-0.6.0.md). Where this plan and the shipped behaviour differ, the milestone and the notes win. Decisions are in D-066.

## Goal

From an app, add an alert that fires when the app's logs stop arriving for a chosen time and recovers
when they resume. Quiet apps must not page, so it is opt-in per app.

## Current state (verified in code)

- **A silence rule already exists in the backend.** `db.LogAlertRule` (`apps/core/internal/db/app-models.go:51`)
  has `Mode` `threshold` or `absence`. `LogAlertService.Evaluate`
  (`apps/core/internal/service/log-alert-service.go`) counts matching log lines in `window_seconds` and,
  in absence mode, fires when the count is 0. It already reports through a per-rule Core monitor
  ("Log alert: name", type `log-alert`, `ensureMonitor`) into `ReportService.StoreMonitorReport`, so
  incident, grouping, alert outbox and recovery all work like any monitor. `Retire` resolves the
  incident when a rule is disabled or deleted.
- **API:** `GET|POST /v1/logs/alerts`, `PATCH|DELETE /v1/logs/alerts/:id`
  (`apps/core/internal/api/logs_routes.go`, `log_alerts_handlers.go`, `log_alerts_impl.go`;
  `validateLogAlertRule` accepts window 60 to 86400 s and mode `absence`).
- **Console:** no code under `apps/console/src` references the log alert endpoints, so users cannot
  create these rules from the UI today. This is the real gap.
- **Last-log tracking:** `App.LastIngestAt` (`db/app-models.go:21`) is set on every ingest batch by
  `logstore/ingester.go:227` (`Update("last_ingest_at", now)`) and read for the Apps list status
  (`api/apps_impl.go:95`, 5 minute "live" rule) and the service catalog. It is cleared by
  `apps_extras_impl.go:70`. Per-minute counts live in `logstore/minute-counts.go`. Note `last_ingest_at`
  advances on batch arrival, including entries later dropped by redaction or rate limit, and is one
  signal for logs only.
- **Absence quirks today:** a new rule gets one full window of grace
  (`rule.CreatedAt.After(now.Add(-window))`); an app that never sent a log fires after that window; the
  count query hits the log store every evaluation (a COUNT over the window), which is wasteful for a
  pure silence check.
- **Heartbeat monitors** (`CoreMonitorConfig.Kind == "heartbeat"`) alert when no ping arrives:
  `worker/heartbeat-reconcile.go` (`heartbeatSignalIsMissed`: `LastSignalAt` or `CreatedAt` plus
  interval plus grace). That is the closest model of "silence".
- **Metrics and traces** have their own stores (`metricstore` has `series.last_seen`;
  `tracestore` has `traces.db`) but no per-app last-signal column; `App.LastIngestAt` covers logs only.

## Recommendation: a rule on the app, built on the existing absence rule

Do not add a new monitor kind. Reuse `LogAlertRule` mode `absence`, and add a thin per-app "Silence
alert" wrapper on top of it, because the rule already produces the monitor, incident, alert and
recovery. A separate monitor kind would duplicate that and fragment the Alerts view.

### Make silence cheap and correct

Add a distinct rule mode `silence` (rather than overloading `absence`, which counts filtered lines):

- Evaluation uses `App.LastIngestAt` (a single indexed row read, no log COUNT):
  `firing = now - reference > silence_threshold`, where `reference = LastIngestAt`, or, if the app
  never sent a log, the rule's `CreatedAt` (the heartbeat model). This gives the "never sent" behaviour:
  it fires one threshold after the rule is created, with a message "No logs have ever arrived".
- Recovery: the next evaluation with `now - LastIngestAt <= threshold` reports `up`, resolving the
  incident through the normal path. Evaluation runs where `EvaluateAll` runs today (Worker,
  `worker/background-jobs.go`); cadence about 60 s.
- Keep `absence` for filtered silence (for example "no `payment.completed` events").

### Defaults and limits

- Opt-in per app: off unless the user turns it on; no rules are created automatically.
- Threshold choices in the UI: 5 min, 15 min, 1 h (default), 6 h, 24 h, custom. Allowed 5 min to 7
  days (the current 86400 s cap is lifted for `silence`, since `LastIngestAt` needs no window scan).
  Default 1 hour; the form warns when the app's observed gaps exceed the threshold (use
  `logstore.MinuteCounts` to show the longest quiet stretch in the last 7 days).
- Grace after enable: one full threshold (existing behaviour); after upgrade or ingest-key rotation
  nothing fires on its own because the reference is `LastIngestAt`.
- One silence rule per app (unique on `app_id` where `mode = 'silence'`).
- Maintenance windows already suppress incidents on the owner node/monitor; log-alert monitors are
  owned by `node_core`, so also honour an app-level snooze (decision 4).
- Clearing logs (`apps_extras_impl.go:70` nulls `last_ingest_at`) must not turn into an instant "never
  sent": reset the rule's reference by treating a cleared app like a new rule (`CreatedAt` bumped to
  `now` in the same handler).

### Metrics and traces

Phase 1 covers logs only, matching the user wording. Phase 2 adds a `signals` list
(`logs`, `metrics`, `traces`) on the rule: add `last_metric_at` and `last_trace_at` on `apps`,
updated by `metricstore` and `tracestore` writers on the same pattern as logs, and fire when all chosen
signals are silent (or any, an option). Do not derive from `series.last_seen`: it is per series and
would mask a half-dead app. See decision 3.

### Incident and alert integration

Unchanged and free: the rule's monitor feeds `ReconcileMonitorReport`, so
`QueueIncidentNotifications`, routes, grouping, recovery messages and the `auto_incident` /
`auto_alert` toggles from `auto-incident-alert-defaults-plan.md` apply. Incident title:
"No logs from <app> for 1h". Link back to the app's Logs view. Fail-after does not apply (the
threshold is the confirmation).

## Data model, migration, API, OpenAPI

- No new table. Migration `000064_log_silence_alert.up.sql`:
  `log_alert_rules.silence_seconds INTEGER NOT NULL DEFAULT 0` (or reuse `window_seconds`; recommend
  reuse and only widen validation), plus `last_state_change_at` if the UI wants "silent since". Optional
  unique partial index `(app_id) WHERE mode='silence'`.
- Validation: new mode constant `LogAlertModeSilence` in `log-alert-service.go`; update
  `validateLogAlertRule` (`log_alerts_impl.go`) for the wider window when mode is `silence`.
- API: no new routes needed. Optionally add convenience `PUT /v1/logs/apps/{id}/silence-alert`
  (`{enabled, threshold_seconds}`) so the app page does not manage a rule list. Annotate and run
  `make generate-openapi` and `make generate-sdk`.
- Response gains `last_ingest_at` and `silent_for_seconds` for the UI.

## Console changes (apps/console)

- App detail page (Logs, Apps, one app): a "Silence alert" card with a toggle, threshold select, current
  state ("Receiving logs, last 12 s ago" or "Silent for 2 h"), and a link to the open incident.
- Alerts area: list silence rules with the other log alert rules (a rules table following the
  OpenStatus data-table pattern in AGENTS.md if it is log-like; a short settings list otherwise).
- Empty-state hint on apps that never sent a log: "Silence alerts start counting after the first log
  or one threshold after you enable the rule".

## Test plan

- Service tests beside `log-alert-service_test.go`: silence fires after threshold; recovers on next
  ingest; never-sent app fires one threshold after creation, not before; disabled or deleted rule
  retires the incident; clear-logs does not instantly fire; threshold bounds validated.
- API tests for create, update, validation of the widened window.
- Console tests for the card states.
- Perf: confirm evaluation does no log-store COUNT (`query-plan_test.go` style).
- `cd apps/core && go test ./...`, `cd apps/console && npm run build`, `make code-line-limit`.

## PR-sized tasks

1. **apps/core**: `silence` mode in `LogAlertService` using `LastIngestAt`, validation, tests.
2. **apps/core**: clear-logs handling, optional `PUT /v1/logs/apps/{id}/silence-alert` route, OpenAPI,
   SDK.
3. **apps/console**: Silence alert card on the app page.
4. **apps/console**: list silence rules under Alerts.
5. **docs**: `docs/product-logs.md` section, getting-started note.
6. **apps/core** (phase 2): `last_metric_at` / `last_trace_at`, `signals` on the rule.

## Decisions needed from the owner

1. New `silence` mode on the existing rule, or reuse `absence` with an empty filter? Recommend a new
   `silence` mode (cheap evaluation, clear intent).
2. Default threshold (recommend 1 hour) and maximum (recommend 7 days).
3. Cover metrics and traces in the first release? Recommend logs only, then phase 2 with `signals`.
4. Snooze or maintenance for a silence rule? Recommend reuse of existing monitor maintenance on the
   rule's monitor, no new concept.
5. Never-sent apps: fire one threshold after enabling (recommended), or never fire until the first
   log arrives?
6. Create the Console UI for the already-shipped threshold and absence log rules in the same effort?
   Recommend yes, since they share the API and the UI is missing.
