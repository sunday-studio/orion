# Upgrade notes: 0.6.0

0.6.0 is a minor release that changes how Core tells you something is wrong. It adds Core self-monitoring,
automatic incident and alert switches, an app log silence alert and Resend email, and it makes backups safer.
Core gets four new migrations, `000063` to `000066`, and some behaviour changes (see
[Behaviour changes on upgrade](#behaviour-changes-on-upgrade)). The Node has no change and keeps working
with this Core.

```sh
ORION_CORE_IMAGE=ghcr.io/sunday-studio/orion-core:0.6.0 docker compose up -d
```

Take a backup first ([SQLite backup and restore](../sqlite-backup-restore.md)). Migrations run on start, in
the API process, and Core also makes its own pre-migration copy of `orion.db` (see the backups section).
Going back to 0.5.2 is safe ([Rollback](#rollback)).

## Behaviour changes on upgrade

Read this list before you upgrade. Everything else in these notes is new and opt-in.

1. **Fail after is now enforced for server monitors.** A Console-configured server monitor (disk, memory,
   process, port, service, container, pm2) used to open an incident on its first failed report, whatever the
   card said. Core now waits for `fail_after` failed reports in a row (an up report resets the count). Existing
   monitors with `fail_after` above 1 open their incident later, by `(fail_after - 1)` check intervals. To keep
   the old behaviour for one release, set `ORION_NODE_FAIL_AFTER_ENFORCE=false` on **both** the API and the
   Worker container. Monitors declared in a Node's own config file have no definition in Core and still open
   on the first failure.
2. **New `Disk /` monitor on existing servers.** The migration adds `Disk /` (90 percent, every 60 seconds,
   fail after 3; the data volume on macOS) to every server that has no disk monitor and no monitor named
   `Disk /`. Nodes pick it up at their next sync, within about a minute. If you delete it, it stays deleted.
3. **Only one pre-upgrade database copy is kept.** `ORION_MIGRATION_BACKUPS_KEEP` defaults to `1`, so older
   copies in `backups/` are pruned the next time a backup runs. Copy any you want to keep elsewhere first.
4. **A backup is skipped on a nearly full disk.** If free space is smaller than the database, Core logs a loud
   warning and migrates without a copy. Your own backup is then the only safety net.
5. **Two new system monitors appear: "Core storage" and "Core worker".** They can open incidents and send
   alerts. "Core storage" goes Degraded at 80 percent disk used and Down at 90 percent or below 500 MB free.
   Expect an incident right after the upgrade if your data volume is already above those levels.
6. **Email prefers Resend once a key is set.** SMTP variables keep working until you add a Resend key, then
   mail switches to Resend for good. Mail is now multipart (HTML plus text) on both transports.
7. **The email link secret may now live in the database.** If neither `ORION_ALERT_EMAIL_SECRET` nor
   `ORION_JWT_SECRET` is set, Core generates one and stores it in `orion.db`. Installs that set one keep it,
   and existing links stay valid.
8. **A server that goes silent still raises an offline incident**, even when a monitor on it has incidents
   turned off.
9. **Webhook error logs no longer include URL paths or query strings.**
10. **Console sessions now last 7 days by default** (`ORION_SESSION_HOURS` default 168, was 12). An
    `ORION_SESSION_HOURS` already set in your `.env` or compose file still wins, so set it back to `12` if you
    want the old length. Sessions are signed tokens and cannot be revoked server-side; to force everyone to sign
    in again, change `ORION_ADMIN_PASSWORD` or `ORION_JWT_SECRET` and restart. The "session expired" notice on
    the sign-in page is gone: an expired session simply returns to sign-in.

Existing monitors migrate with both new switches ("Create an incident", "Send an alert") on, which is what they
did before, so no page is dropped.

## Security updates

The 0.6.0 images and Node binaries are built with Go 1.26.12 (from 1.26.11), Core uses `golang.org/x/net` 0.64.0, and the Core image is rebased on a patched Alpine 3.23 (OpenSSL and BusyBox fixes).

## What is new

### Console fixes

- The "What to check" card on a stale server now links to the correct health URL (`/health`, not `/v1/health`).
- Console session length and sign-out: see behaviour change 10.

### Backups no longer fight each other or fill the disk

- Core keeps one pre-upgrade copy of `orion.db` by default (`ORION_MIGRATION_BACKUPS_KEEP`; `0` turns backups
  off, `3` keeps three).
- The copy is written to a temporary file first and the older copy is removed only after the new one is
  complete, so a failed backup never costs you the previous one.
- A lockfile in the `backups/` directory serializes backup, migrate and prune across the API and the Worker
  (a stale lock is taken over). Before, both could run at once and flooded the logs with "database or disk is
  full" errors.
- Identical storage-error log lines are printed once and then summarized once a minute.
- The shipped compose files cap each container's Docker log at 3 files of 10 MB. If you run your own compose
  file, add the same `logging` block.

### Core watches its own storage and worker

- A **Core storage** system monitor checks the volume that holds `ORION_DATA_DIR` every 30 seconds. It goes
  Degraded at `ORION_DISK_WARN_PERCENT` (80) and Down at `ORION_DISK_CRITICAL_PERCENT` (90) or below
  `ORION_DISK_MIN_FREE_MB` (500); `0` disables a level. A level clears only when usage is 5 points below the
  threshold. A filesystem that reports zero size is treated as unknown, not critical.
- A **Core worker** monitor stays Down when the Worker stops, even after its status row is pruned. API-only
  setups stay quiet.
- A full disk stops Core from writing incidents, which is when you most need the page. When Core cannot store
  the report, or its own self-check fails twice in a row, it sends a **direct webhook alert** that needs no
  database write. Disk and self-check state appear on `GET /v1/diagnostics/core`.
- **Alert quota.** Direct alerts are capped per incident: `ORION_ALERT_MAX_REPEATS` (3) notifications, at
  least `ORION_ALERT_REPEAT_INTERVAL` (`6h`) apart. The quota is spent only when an enabled webhook alert
  channel exists. Configure at least one webhook channel.
- **Removal.** You can delete the "Core worker" or "Core storage" monitor; it stays deleted and its incident
  is resolved. If you run no Worker on purpose, set `ORION_WORKER_EXPECTED=false` on the API container and Core
  stops creating the "Core worker" monitor.
- Optionally set `ORION_DEADMAN_URL` (a healthchecks.io style URL) so an outside service alerts you if Core
  stops entirely.

### Automatic incident and alert switches, fail-after, default disk monitor

- Every monitor has two switches, **Create an incident** and **Send an alert**, both on by default. An alert
  needs an incident, so turning the incident off turns the alert off. With alerts off, the delivery log records
  one suppressed row ("alerts turned off for this monitor") for opening and one for recovery. Servers can set
  defaults for new monitors.
- Fail after is enforced (see behaviour change 1) and every new server gets the `Disk /` monitor at
  registration.
- The Console shows a banner on Overview and Monitors when monitors send alerts but no alert channel is
  enabled. Alerts are still suppressed and logged in the delivery log.

### Log silence alert

- Each app can have one opt-in rule that fires when it sends no logs for a chosen time (5 minutes to 7 days).
  Set it from the new **Alerts** tab on the app page or with `GET` and `PUT /v1/apps/{id}/silence-alert`.
- The rule reads the app's last-ingest time, so it needs no log scan. It recovers when logs resume. An app that
  never sent a log, and an app whose logs were just purged, get one full threshold of grace instead of firing at once.
- Migration `000064` adds a unique index, so an app has at most one silence rule. The generic
  `PATCH /v1/logs/alerts/{id}` refuses to convert a rule to or from silence.

### Email through Resend

- Alert mail, alert opt-in, status page confirmation, incident and maintenance mail go through
  [Resend](https://resend.com) by default, as HTML plus plain text, with built-in templates. Add a key and a
  sender on a verified domain in **Settings, Email**, then choose **Send test email**. The first real send
  needs your Resend account, so it is the one thing to check yourself after upgrading.
- **Precedence: Settings overrides the environment.** `ORION_RESEND_API_KEY` (or `_FILE`), `ORION_EMAIL_FROM`,
  `ORION_EMAIL_FROM_NAME` and `ORION_EMAIL_REPLY_TO` are defaults. A value saved in Settings wins over them;
  clearing it in Settings falls back to the variable. Settings, Email is never read-only.
  `GET /v1/settings/email` reports a per-field source (`settings`, `env` or `none`) and the environment
  defaults (the key only as a mask, hidden from API tokens). `PUT` accepts `from_name`, and an empty value
  clears a saved one.
- **Selection order:** a Resend key means Resend; otherwise the SMTP variables (`ORION_ALERT_SMTP_*` for
  alerts, `ORION_PUBLIC_STATUS_MAIL_*` for status pages) keep working; otherwise email is off.
- **Safety:** a key saved in Settings is stored encrypted with a key held in the same database. That keeps it
  out of log files and plain-text dumps, but anyone who can read the database file can recover it, so protect
  the data volume. If a database error occurs while the Worker refreshes the saved settings it keeps the
  previous ones instead of switching mail off, and an unreadable saved key logs a warning (never the key).
  The test email endpoint is rate limited (about 20 a minute), Resend sends queue for at most 20 seconds
  before failing fast, and API tokens see only `key_configured`, never the key mask.

## New environment variables

"Reads it" says which container acts on the variable. Set it on the container shown; where it says both, set it
on both. See [Core environment variables](core-environment.md) for the full table.

| Variable | Default | Reads it | Purpose |
|---|---|---|---|
| `ORION_SESSION_HOURS` | `168` (was `12`) | API | Console sign-in length in hours. A value already set in `.env` still wins. |
| `ORION_MIGRATION_BACKUPS_KEEP` | `1` | API and Worker | Pre-migration copies of `orion.db` kept; `0` turns them off. |
| `ORION_DISK_WARN_PERCENT` | `80` | API | Used percentage at which "Core storage" is Degraded; `0` disables. |
| `ORION_DISK_CRITICAL_PERCENT` | `90` | API | Used percentage at which it is Down; must exceed the warn level; `0` disables. |
| `ORION_DISK_MIN_FREE_MB` | `500` | API | Free-space floor in MB; `0` disables. |
| `ORION_ALERT_MAX_REPEATS` | `3` | API | Direct alerts per incident; 1 or more. |
| `ORION_ALERT_REPEAT_INTERVAL` | `6h` | API | Minimum gap between direct alerts, for example `30m` or `6h`. |
| `ORION_WORKER_EXPECTED` | `true` | API | `false` when you run no Worker on purpose. |
| `ORION_DEADMAN_URL` | empty | API | URL pinged on a timer while Core runs (not new, but now recommended). |
| `ORION_NODE_FAIL_AFTER_ENFORCE` | `true` | API and Worker | `false` restores the old first-failure incident for one release. |
| `ORION_RESEND_API_KEY` / `_FILE` | empty | API and Worker | Default Resend key; Settings overrides it. |
| `ORION_EMAIL_FROM` | empty | API and Worker | Default sender, for example `Orion <alerts@your-domain.com>`. |
| `ORION_EMAIL_FROM_NAME` | `Orion` | API and Worker | Sender name when the address has none. |
| `ORION_EMAIL_REPLY_TO` | empty | API and Worker | Optional Reply-To. |

**Invalid values.** Core refuses to start when a value parses but is out of range: a disk percentage outside 0
to 100, a negative `ORION_DISK_MIN_FREE_MB`, a warn level not below the critical level,
`ORION_ALERT_MAX_REPEATS` below 1, or an `ORION_ALERT_REPEAT_INTERVAL` that is zero, negative or not a duration.
A value that is not a number is different: for `ORION_ALERT_MAX_REPEATS`, `ORION_DISK_WARN_PERCENT`,
`ORION_DISK_CRITICAL_PERCENT`, `ORION_DISK_MIN_FREE_MB` and `ORION_MIGRATION_BACKUPS_KEEP`, Core silently uses the
default, and an unparsable boolean (`ORION_WORKER_EXPECTED`, `ORION_NODE_FAIL_AFTER_ENFORCE`) also falls back to
its default. Double-check these values by hand; do not rely on a startup error to catch a typo.

## Migrations

| Migration | Adds |
|---|---|
| `000063_auto_incident_alert_defaults` | The two automatic incident and alert switches (existing monitors migrate with both on), server-level defaults, and the default `Disk /` monitor on servers that have no disk monitor. |
| `000064_log_silence_alert` | A unique index so an app has at most one silence rule. |
| `000065_email_settings` | Four columns on `instance_settings`: sender, reply-to, the encrypted Resend key and a generated link secret. |
| `000066_email_from_name` | The saved sender name. |

Numbers 000063 to 000066 follow 000062 (trace retention). They run on start.

## Rollback

- Restore is not needed to go back: 0.5.2 ignores the new columns, rows and the new index, so you can run the
  0.5.2 image against the upgraded database. Set `ORION_CORE_IMAGE=ghcr.io/sunday-studio/orion-core:0.5.2` and
  run `docker compose up -d`.
- After rolling back, the new `Disk /` monitors and the "Core storage" and "Core worker" monitors remain in the
  database. 0.5.2 treats the extra monitors as ordinary ones. Incident-off and alert-off switches are ignored,
  so monitors behave as they did before.
- A Resend key saved in Settings stays in the database but 0.5.2 does not send through it; set the SMTP
  variables again if you need email while rolled back.
- If you must restore the database itself, use the pre-upgrade copy in `backups/` (or your own backup) and see
  [SQLite backup and restore](../sqlite-backup-restore.md). You lose everything written since the upgrade.

## Production guidance

- **Disk sizing.** Plan at least 20 GB of free disk for Core and more for busy log or trace volumes. A
  pre-migration copy is as large as `orion.db`, so keep that much free beside the live data. See
  [Core Docker deployment](core-docker.md#disk-space-and-sizing).
- **Webhook channel and dead-man switch.** Configure at least one enabled webhook alert channel (the direct
  alerts need one) and set `ORION_DEADMAN_URL` so an outside service pages you if Core stops entirely.
- **Retention.** Check the retention windows in Settings and per app (`logs.db`, `traces.db` and `orion.db`
  grow with your data) and Core's own log limits, `ORION_INTERNAL_LOG_RETENTION_DAYS` and
  `ORION_INTERNAL_LOG_MAX_STORAGE_MB`. Shorter retention is the main way to keep "Core storage" below 80
  percent.
- **Alert channels.** Open Overview after the upgrade; the new banner tells you if monitors send alerts and no
  channel is enabled.
- **Email.** Add the Resend key in Settings, Email, then send a test email.

## Nodes

No change is needed. A Node on any current version keeps working with this Core. New `Disk /` monitors reach
Nodes at their next sync.
