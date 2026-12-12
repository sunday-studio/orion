# Alerting and email: change notes (next release)

This release bundles five changes that all touch how Core tells you something is wrong. Core has three new
migrations: `000063` (automatic incident and alert defaults), `000064` (log silence alert) and `000065` (email
settings). They run on start. Take a backup first, as for any upgrade; going back to the previous Core is safe,
because the new columns and the new index are ignored by older code. The Node needs no change.

## Backups no longer fight each other or fill the disk

- **What:** Core keeps one pre-upgrade copy of `orion.db` by default (`ORION_MIGRATION_BACKUPS_KEEP`, `0` turns
  backups off), skips the copy with a loud warning when the disk has less free space than the database, and
  writes the copy to a temporary file first so the older copy is only removed after the new one is complete.
- **Why:** The API and the Worker used to be able to back up and migrate at the same time, and repeated
  "database or disk is full" errors flooded the logs. A lockfile in the backups directory now serializes
  backup, migrate and prune across both processes (a stale lock is taken over), and identical storage-error
  log lines are printed once and then summarized once a minute.
- The shipped compose files cap each container's Docker log at 3 files of 10 MB.

## Core watches its own storage and worker

- **What:** A "Core storage" system monitor checks the volume that holds `ORION_DATA_DIR` every 30 seconds.
  It goes Degraded at 80 percent used (`ORION_DISK_WARN_PERCENT`) and Down at 90 percent
  (`ORION_DISK_CRITICAL_PERCENT`) or below 500 MB free (`ORION_DISK_MIN_FREE_MB`); `0` disables a level. A
  level clears only when usage is 5 points below the threshold. A filesystem that reports zero size is treated
  as unknown, not critical. The "Core worker" monitor stays Down when the worker stops, even after its status
  row is pruned; API-only setups stay quiet.
- **Why:** A full disk stops Core from writing incidents, which is exactly when you need the page. Core now
  sends a direct webhook alert that needs no database write when it cannot store the report, or when its own
  self-check fails twice in a row. Disk and self-check state appear on `GET /v1/diagnostics/core`.
- **Alert quota:** Those direct alerts are capped per incident: `ORION_ALERT_MAX_REPEATS` (default 3, must be
  1 or more) and `ORION_ALERT_REPEAT_INTERVAL` (default `6h`). Invalid values stop startup. The quota is spent
  only when an enabled webhook alert channel exists. Configure at least one webhook channel, and
  optionally `ORION_DEADMAN_URL` so an outside service notices if Core stops entirely.
- **Removal:** You can delete the "Core worker" or "Core storage" monitor and it stays deleted; the incident
  is resolved. If you run no Worker on purpose, set `ORION_WORKER_EXPECTED=false` and Core stops creating the
  "Core worker" monitor.
- Webhook error logs no longer include URL paths or query strings.

## Automatic incident and alert switches, fail-after, default disk monitor

- **What:** Every monitor gets two switches, "Create an incident" and "Send an alert", both on by default.
  An alert needs an incident, so turning the incident off turns the alert off. With alerts off, the delivery
  log records one suppressed row ("alerts turned off for this monitor") for opening and recovery. Servers can
  set defaults for new monitors.
- **Fail after is now real for server monitors.** Core waits for that many failed reports in a row before it
  opens an incident (an up report resets the count). Existing monitors with fail-after above 1 open their
  incident later than before, by `(fail_after - 1)` check intervals. Set `ORION_NODE_FAIL_AFTER_ENFORCE=false`
  on the API and the Worker to keep the old behaviour for a release. Monitors declared in a Node's own config
  file are unchanged.
- **Default disk monitor:** Every new server gets `Disk /` (90 percent, every 60 seconds, fail after 3; the
  data volume on macOS), and the migration adds it to existing servers that have no disk monitor. A deleted
  one stays deleted.
- A server that goes silent still raises an offline incident, even if a monitor on it has incidents off. The
  Console shows a banner when monitors send alerts but no alert channel is enabled.
- **Upgrade behaviour:** existing monitors migrate with both switches on, which is what they did before.

## Log silence alert

- **What:** Each app can have one opt-in rule that fires when it sends no logs for a chosen time (5 minutes to
  7 days), set from the new Alerts tab on the app page or `GET/PUT /v1/apps/{id}/silence-alert`.
- **Why:** The existing log alerts only count matching lines, so they cannot say "this app went quiet". The
  rule reads the app's last-ingest time, so it needs no log scan. It recovers when logs resume. An app that
  never sent a log, and an app whose logs were just purged, get a grace period instead of firing.
- Migration `000064` adds a unique index, one silence rule per app. The generic `PATCH /v1/logs/alerts/{id}`
  refuses to convert a rule to or from silence.

## Email through Resend

- **What:** Alert mail, alert opt-in, status page confirmation, incident and maintenance mail go through
  Resend by default, as HTML plus plain text, with built-in templates. Add a key and a sender on a verified
  domain in Settings, Email, then choose Send test email. Existing SMTP settings (`ORION_ALERT_SMTP_*`,
  `ORION_PUBLIC_STATUS_MAIL_*`) keep working until a Resend key is set.
- **Variables:** `ORION_RESEND_API_KEY` (or `_FILE`), `ORION_EMAIL_FROM`, `ORION_EMAIL_FROM_NAME`,
  `ORION_EMAIL_REPLY_TO`. The variables are defaults: a value saved in Settings overrides them, clearing it falls back to the variable, and Settings, Email is never read-only. `GET /v1/settings/email` reports a per-field source (`settings`, `env` or `none`) and the environment defaults (the key only as a mask, hidden from API tokens); `PUT` accepts `from_name` too and an empty value clears a saved one. A new migration (`000066`) adds the saved sender name.
- **Link secret:** the email link-signing secret no longer has to be set; Core generates one in its database
  when neither `ORION_ALERT_EMAIL_SECRET` nor `ORION_JWT_SECRET` is set. Installs that set one keep it.
- **Safety:** a key saved in Settings is stored encrypted with a key held in the same database, so protect the
  data volume. If a database error occurs while the Worker refreshes the saved settings it keeps the previous
  ones instead of switching mail off, and an unreadable saved key logs a warning (never the key). The test
  email endpoint is rate limited (about 20 a minute), Resend sends queue for at most 20 seconds before failing
  fast, and API tokens see only `key_configured`, not the key suffix mask. Migration `000065` adds four
  columns to `instance_settings`.

## Environment variables added

| Variable | Default |
|---|---|
| `ORION_MIGRATION_BACKUPS_KEEP` | `1` |
| `ORION_DISK_WARN_PERCENT` / `ORION_DISK_CRITICAL_PERCENT` / `ORION_DISK_MIN_FREE_MB` | `80` / `90` / `500` |
| `ORION_ALERT_MAX_REPEATS` / `ORION_ALERT_REPEAT_INTERVAL` | `3` / `6h` |
| `ORION_WORKER_EXPECTED` | `true` |
| `ORION_NODE_FAIL_AFTER_ENFORCE` | `true` |
| `ORION_RESEND_API_KEY`, `ORION_EMAIL_FROM`, `ORION_EMAIL_FROM_NAME`, `ORION_EMAIL_REPLY_TO` | empty |

See [Core environment](../deployment/core-environment.md) for the full table.
