# M7: Alerting and Email

## Goal

Make Core tell you something is wrong even when it is itself in trouble, give every monitor and app sensible automatic incident and alert behaviour, and send alert and status page mail through one configured provider (Resend) with built-in templates. Shipped as release 0.6.0.

## Scope

Five changes developed on separate branches from the same base, each independently reviewed, then merged on `integration/alerting-and-email` and reviewed again as a whole. All of it is in `apps/core/` and `apps/console/`, with deploy and docs updates. The Node has no change.

1. Backups: a lockfile and one kept copy, so backups stop fighting each other and filling the disk.
2. Core self-monitors: "Core storage" and "Core worker" system monitors, a direct webhook fallback, an alert quota and removal semantics.
3. Automatic incident and alert switches, real fail-after for server monitors, and a default `Disk /` monitor.
4. Per-app log silence alert with a Console Alerts tab.
5. Email through Resend with built-in templates, Settings-overrides-environment precedence and a generated link secret.

The design records are [auto-incident-alert-defaults-plan.md](../plans/auto-incident-alert-defaults-plan.md), [log-silence-alert-plan.md](../plans/log-silence-alert-plan.md) and [resend-email-plan.md](../plans/resend-email-plan.md). The user-facing guide is [Upgrade notes: 0.6.0](../deployment/upgrade-notes-0.6.0.md). Decisions are D-060 to D-067 in [the decision log](../plans/decision-log.md).

## Completed

- **Backups.** One pre-migration copy of `orion.db` by default (`ORION_MIGRATION_BACKUPS_KEEP`), written to a temporary file and swapped in only when complete, skipped with a loud warning when free disk space is smaller than the database. A lockfile in `backups/` serializes backup, migrate and prune across the API and the Worker (a stale lock is taken over). Identical storage-error log lines print once and are summarized once a minute. The shipped compose files cap each container's Docker log at 3 files of 10 MB.
- **Core self-monitors.** "Core storage" checks the `ORION_DATA_DIR` volume every 30 seconds (Degraded at 80 percent, Down at 90 percent or below 500 MB free, 5 point hysteresis, zero-size filesystems treated as unknown). "Core worker" stays Down when the Worker stops, even after its status row is pruned. When Core cannot store a report, or its self-check fails twice in a row, it sends a direct webhook alert that needs no database write, capped by `ORION_ALERT_MAX_REPEATS` and `ORION_ALERT_REPEAT_INTERVAL` and spent only when an enabled webhook channel exists. Either monitor can be deleted and stays deleted; `ORION_WORKER_EXPECTED=false` covers setups without a Worker. Disk and self-check state appear on `GET /v1/diagnostics/core`. Webhook error logs no longer include URL paths or query strings.
- **Automatic incident and alert switches.** "Create an incident" and "Send an alert" on every monitor, both on by default, with server-level defaults for new monitors; alerts off records one suppressed delivery row for opening and recovery. Fail after is enforced for Console-managed server monitors (`ORION_NODE_FAIL_AFTER_ENFORCE=false` keeps the old behaviour for a release). Every new server gets `Disk /` (90 percent, every 60 seconds, fail after 3), and migration 000063 adds it to existing servers without a disk monitor. A silent server still raises its offline incident when a monitor has incidents off. The Console shows a banner when monitors send alerts and no channel is enabled.
- **Log silence alert.** One opt-in rule per app, 5 minutes to 7 days, from the Alerts tab or `GET|PUT /v1/apps/{id}/silence-alert`. It reads the app's last-ingest time, recovers when logs resume and gives one threshold of grace after enabling or a purge. Migration 000064 adds the unique index; the generic `PATCH /v1/logs/alerts/{id}` refuses to convert a rule to or from silence. See [Send logs from your apps](../product-logs.md).
- **Resend email.** Alert mail, alert opt-in, status page confirmation, incident and maintenance mail go through Resend as HTML plus plain text with monochrome built-in templates. A value saved in Settings, Email overrides the `ORION_RESEND_API_KEY`, `ORION_EMAIL_FROM`, `ORION_EMAIL_FROM_NAME` and `ORION_EMAIL_REPLY_TO` defaults, and clearing it falls back to the variable. SMTP keeps working until a Resend key is set. The link secret is generated into the database when neither `ORION_ALERT_EMAIL_SECRET` nor `ORION_JWT_SECRET` is set. A saved key is stored encrypted with a key held in the same database, API tokens never see key masks, the test endpoint is rate limited and Resend sends fail fast after 20 seconds queued. Migrations 000065 and 000066.
- **Console session and health link.** Console sign-ins last 7 days by default (`ORION_SESSION_HOURS` 168, was 12; a value already in a deployment's `.env` still wins). JWT sessions are not revocable server-side, so changing `ORION_ADMIN_PASSWORD` or `ORION_JWT_SECRET` is how to force sign-out. The "session expired" notice and its `?session=expired` redirect parameter are removed, and the stale-server "What to check" card links to `/health` instead of `/v1/health`. Merged from branch `worktree-agent-acb05bee39f265c6f` (tip `ae4d6a8d`) in a no-fast-forward merge with no conflicts.
- **Integration.** Migrations were renumbered to 000063 to 000066 (each branch had picked 000063 to 000065), the email settings were hardened, and the unified change notes became [Upgrade notes: 0.6.0](../deployment/upgrade-notes-0.6.0.md).
- **Release prep.** Pinned Core image defaults moved to 0.6.0 in `deploy/docker-compose.yml`, `deploy/.env.example`, `deploy/scripts/setup-core.sh`, `install-core.mdx` and `getting-started.md`; the contract and environment docs were brought up to date, including the accurate wording about unparsable integer and boolean variables (which silently fall back to defaults, while out-of-range values stop startup).

## Decisions

- Settings overrides the environment for email values; the variables are defaults, never a lock (D-061).
- Direct alert quota defaults of 3 repeats and 6 hours, disk levels of 80 and 90 percent plus a 500 MB floor (D-062).
- Deleting a self-monitor keeps it deleted; no Worker on purpose is `ORION_WORKER_EXPECTED=false` (D-063).
- Fail-after is enforced with an environment escape hatch, and existing monitors migrate with both switches on (D-064).
- A default `Disk /` monitor for every server, added once to existing servers (D-065).
- One silence rule per app, with grace after enabling or a purge (D-066).
- One backup kept by default, serialized by a lockfile (D-067).
- Console sessions last 7 days by default; forcing sign-out means changing the admin password or JWT secret (D-068).
- Migration numbering is 000063 auto incident defaults, 000064 log silence, 000065 email settings, 000066 email sender name (D-060).

## Review verdicts

Each branch was reviewed by an independent staff engineer pass per `AGENTS.md`, and none of the reviewers was the implementation agent.

| Change | Commit | Verdict |
|---|---|---|
| Backups lockfile and one kept copy | `fd92b827` | APPROVED |
| Core self-monitors and alerts | `008f7f58` | APPROVED |
| Automatic incident and alert defaults | `debcd260` | APPROVED |
| Log silence alert | `a7d5acc0` | APPROVED |
| Resend email | `ed95fe1f` | APPROVED |
| Integration branch | `4c7f6a42` | APPROVED (independent staff review) |
| Integration branch final | `63b02d94` | APPROVED (independent staff review) |
| Console session length and health link (merged branch tip) | `ae4d6a8d` | APPROVED |

The approvals apply to those commits. The follow-up commits for release prep and the review cleanups (console format, a test that API tokens never see email key masks, docs) were made after the final approval and need a fresh review before push or PR creation.

## Verification

- `go build ./...`, `go vet ./...` and `gofmt -l` clean in `apps/core/` and `apps/node/`; `go test ./...` passes in both except the known base failure below.
- `make generate-openapi` produces no diff; `make repository-smoke` passes.
- Console: `pnpm build`, `pnpm test` (175 tests), `pnpm lint` and `pnpm format:check` pass.
- Not verified: a real send through Resend, which needs the owner's Resend account (use **Send test email** after adding the key).

## Known base failures

These exist on `main` before this work and are not caused by it.

- `scripts/seed-demo-data` `TestSeedPublicPagesCoverEveryStateAndTokens` fails ("seed-public-maintenance history spans 2 months, want at least 3").
- `make code-line-limit` reports three files over 500 lines: `apps/core/internal/service/report-service.go` (690), `apps/core/internal/service/runtime-diagnostics-service.go` (528) and `apps/core/internal/api/status_page_history_test.go` (508). See [App code breakdown](../plans/app-code-breakdown.md).

## Open Risks

- The Resend path has only been exercised against a fake Resend endpoint in tests.
- A key saved in Settings is recoverable by anyone who can read the database file; the data volume must be protected.
- Fail-after enforcement delays incidents on existing monitors by `(fail_after - 1)` intervals; operators who notice can set `ORION_NODE_FAIL_AFTER_ENFORCE=false` for a release.
- The direct alert quota lives in memory, so a Core restart resets it.
- Integer and boolean environment variables that cannot be parsed fall back to defaults silently (existing behaviour, now documented).

## Next

- Push and PR once the staff review of the follow-up commits is recorded.
- Tag and publish 0.6.0 and the images after merge.
- Consider rejecting unparsable integer and boolean variables at startup, which would change existing behaviour and so needs its own decision.
