# Core environment variables

Every `ORION_*` variable Core reads. Core is two programs sharing one `/data` volume: the **API** (`orion-core`: Console, API, public status pages) and the **Worker** (`orion-core-worker`: monitor checks and alert delivery). The "Used by" column says which one reads the variable, so you know which container needs it.

A new install needs only the three required variables below. Everything else has a safe default.

## Required

| Variable | Used by | What it does |
|---|---|---|
| `ORION_ADMIN_USERNAME` | API | Console sign-in name. |
| `ORION_ADMIN_PASSWORD` | API | Console password. At least 12 characters; placeholders such as `change-me` are refused. |
| `ORION_JWT_SECRET` | API | Signs Console sessions. At least 32 random characters. `openssl rand -base64 32` makes one. |

The three must be set together. With `ORION_REQUIRE_FRONTEND_AUTH=true` (the Compose files set it) Core refuses to start if any is missing or weak. With none of them and no opt-out Core refuses to start at all.

## Server and security

| Variable | Default | Used by | What it does |
|---|---|---|---|
| `ORION_DATA_DIR` | `data` (`/data` in Docker) | both | Where `orion.db`, `logs.db`, `metrics.db`, `traces.db`, the report archive and `backups/` live. |
| `ORION_PORT` | `8999` | API | Listen port. |
| `ORION_LISTEN_HOST` | empty (all interfaces) | API | Bind address. Ignored, and forced to `127.0.0.1`, when Core runs without authentication. |
| `ORION_OTLP_GRPC_ADDR` | empty (off) | API | Turns on the OTLP/gRPC receiver for logs, metrics and traces, for example `:4317`. It takes the same app ingest keys, limits and rate limits as OTLP/HTTP, and the port is not covered by `ORION_LISTEN_HOST` or the loopback rule above. The receiver is plaintext: terminate TLS in front of it and do not expose the port publicly without that. In Docker, `deploy/docker-compose.otlp-grpc.yml` sets it and publishes the port. See [OTLP over gRPC](../otlp-grpc.md). |
| `ORION_REQUIRE_FRONTEND_AUTH` | `false` (`true` in Compose) | both | Refuse to start unless sign-in is configured and strong. |
| `ORION_ALLOW_INSECURE_NO_AUTH` | `false` | API | Run with every admin route open. Loopback only. For local experiments. |
| `ORION_SESSION_HOURS` | `168` (7 days; was 12) | API | How long a Console sign-in lasts. Sessions are signed tokens and cannot be revoked server-side: to sign everyone out now, change `ORION_ADMIN_PASSWORD` or `ORION_JWT_SECRET` and restart. A value already set in your `.env` still wins over the new default. |
| `ORION_TRUSTED_PROXIES` | empty | API | Comma-separated proxy addresses whose `X-Forwarded-For` Core trusts. Set it behind a reverse proxy, otherwise rate limits see the proxy. |
| `ORION_CORS_ORIGINS` | `http://localhost:5173,http://127.0.0.1:5173` | API | Browser origins allowed to call the API. The bundled Console is same-origin and needs none. |
| `ORION_ENABLE_SWAGGER` | `false` | API | Serve the Swagger UI. |
| `ORION_METRICS_TOKEN` | empty | API | A Prometheus-style bearer token for `/metrics`. Empty means `/metrics` needs a normal admin sign-in, which scrapers cannot do, so set it if you scrape. |
| `ORION_LOGIN_RATE_LIMIT_ATTEMPTS` | `5` | API | Failed sign-ins allowed per window and client. `0` turns the limit off. |
| `ORION_LOGIN_RATE_LIMIT_WINDOW_SECONDS` | `60` | API | The window for the limit above. |
| `ORION_REGISTER_RATE_LIMIT_PER_MINUTE` | `30` | API | Node registrations per minute and client IP. `0` turns the limit off. |
| `ORION_ENROLLMENT_TOKEN` | empty | API | Shared registration secret for nodes. Empty means any caller that can reach `/v1/register` may register a node (rate limited). Set it, or only hand out the Console's one-time Add server commands, on any Core that is reachable from the internet. A token saved in Settings wins over this variable. |
| `ORION_PUBLIC_URL` | empty | both | The address nodes and email links use to reach Core, for example `https://orion.example.com`. Also settable in Settings, where it wins. Needed for Add server commands and email links on anything but `localhost`. |
| `ORION_DEADMAN_URL` | empty | API | A URL (healthchecks.io style) Core pings on a timer while it runs, so an outside service alerts you when the pings stop. |
| `ORION_DISK_WARN_PERCENT` | `80` | API | Core checks free space on `ORION_DATA_DIR` every 30 seconds. At or above this used percentage the system monitor "Core storage" goes Degraded, opens an incident and pages. `0` disables this level. |
| `ORION_DISK_CRITICAL_PERCENT` | `90` | API | At or above this used percentage "Core storage" goes Down. Must be higher than the warn level. `0` disables this level. Once raised, the level only clears when usage is 5 percentage points below the threshold (and 10% above the MB floor). A filesystem that reports zero size (some network or virtual mounts) is treated as unknown and never alerts. |
| `ORION_DISK_MIN_FREE_MB` | `500` | API | Free-space floor for small disks: below this many MB free, "Core storage" is Down whatever the percentage. `0` disables the floor. |
| `ORION_ALERT_MAX_REPEATS` | `3` | API | Quota for Core's own direct alerts (the no-database fallback used when Core cannot record "Core storage", "Core worker" or a failing self-check): at most this many notifications per incident. Must be 1 or more (0 is rejected at startup; a value that is not a whole number silently falls back to 3). Only recovery (or a new incident) resets the count, so conditions already notified do not keep sending. The count is kept in memory, so a Core restart resets it; nothing is counted while no enabled webhook channel exists. |
| `ORION_ALERT_REPEAT_INTERVAL` | `6h` | API | Minimum gap between two direct alerts for the same condition, as a duration such as `30m` or `6h`; zero, negative or unparsable values are rejected at startup. |
| `ORION_WORKER_EXPECTED` | `true` | API | Set `false` if you run no Core worker on purpose. Core then does not create or update the "Core worker" monitor, resolves any open incident for it, and keeps delivering alerts itself. You can also delete the "Core worker" or "Core storage" system monitor; Core will not recreate it. |
| `ORION_DB_LOG_LEVEL` | `warn` | both | SQL logging: `silent`, `error`, `warn` (slow queries and errors) or `info`. Values are never logged. |

**Invalid values.** Core refuses to start when a new alerting variable parses but is out of range (a disk percentage outside 0 to 100, a negative `ORION_DISK_MIN_FREE_MB`, a warn level that is not below the critical level, `ORION_ALERT_MAX_REPEATS` below 1) and when `ORION_ALERT_REPEAT_INTERVAL` is not a positive duration. Integers and booleans that cannot be parsed at all (for example `ORION_ALERT_MAX_REPEATS=three`, `ORION_DISK_WARN_PERCENT=high`, `ORION_MIGRATION_BACKUPS_KEEP=x` or `ORION_WORKER_EXPECTED=maybe`) are not an error: Core silently uses the default. Check spelling and units before relying on a value.

## Worker and monitors

| Variable | Default | Used by | What it does |
|---|---|---|---|
| `ORION_WORKER_ID` | `core-monitor-worker` | Worker | Name the Worker reports under. |
| `ORION_WORKER_HEARTBEAT_SECONDS` | `15` | Worker | How often it reports it is alive. |
| `ORION_WORKER_STALE_SECONDS` | `60` | both | After this long without a heartbeat the Worker counts as stale. |
| `ORION_WORKER_CONCURRENCY` | `16` | Worker | Checks run at once (0 to 256). |
| `ORION_CORE_MONITOR_ALLOW_PRIVATE_TARGETS` | `false` | both | Let Core-run monitors reach localhost and private networks. The API needs the same value as the Worker because Console "Test now" runs inside the API. Cloud metadata and link-local addresses stay blocked. |
| `ORION_PLAYWRIGHT_RUNNER` | empty | Worker | Path to a trusted Playwright runner executable. Empty makes browser monitors fail with `runtime_unavailable`; every other monitor type is unaffected. |
| `ORION_DATA_LIFECYCLE_SCHEDULER_SECONDS` | `3600` | API | How often retention and archiving jobs run. |
| `ORION_INTERNAL_LOG_RETENTION_DAYS` | `7` | API | How long Core keeps its own log lines. |
| `ORION_INTERNAL_LOG_MAX_STORAGE_MB` | `200` | API | Size cap for Core's own log lines. |
| `ORION_MIGRATION_BACKUPS_KEEP` | `1` | both | Pre-migration copies of `orion.db` kept in `$ORION_DATA_DIR/backups` (each is as large as the database). `0` turns them off, `3` keeps three. Skipped with a warning when free disk space is smaller than the database. |
| `ORION_LOGS_QUEUE_MAX` | `50000` | both | Product log lines buffered before the oldest are dropped. |
| `ORION_LOGS_APP_RATE_PER_SECOND` | `1000` | API | Default ingest limit per app (each app can override it). |

## Email (Resend)

Orion sends alert mail and status page subscriber mail through [Resend](https://resend.com) and ships all the templates (HTML and plain text). The only thing you configure is a Resend API key and a sender address on a domain you verified in Resend (DNS records in the Resend dashboard). Set them here, or in **Settings, Email** in the Console, which saves the key encrypted in Core's database and applies it to the API and the Worker without a restart. The environment variables below are defaults: a value saved in Settings overrides the matching variable, clearing it in Settings falls back to the variable, and every field in Settings, Email stays editable even when a variable is set (Settings shows the variable's value as the default; the key only as a mask). Precedence per field: Settings, then environment, then none.

| Variable | Default | Used by | What it does |
|---|---|---|---|
| `ORION_RESEND_API_KEY` | empty | both | Resend API key (`re_...`). `ORION_RESEND_API_KEY_FILE` reads it from a file (Docker or Kubernetes secrets). Default for the key; a key saved in Settings, Email overrides it. Not needed when you save the key in Settings. When set in the environment, give it to both the API and the Worker. |
| `ORION_EMAIL_FROM` | empty | both | Sender, `Name <alerts@your-verified-domain.com>`. Required before Resend can send; Resend rejects unverified domains. Default for the sender; Settings, Email overrides it. |
| `ORION_EMAIL_FROM_NAME` | `Orion` | both | Sender name used when `ORION_EMAIL_FROM` has none. Status page mail uses the page title when neither this nor Settings, Email sets a name. Settings overrides it. |
| `ORION_EMAIL_REPLY_TO` | empty | both | Optional Reply-To address; Settings, Email overrides it. |

Selection order: a Resend key means Resend; otherwise the SMTP variables below (`ORION_ALERT_SMTP_*` for alerts, `ORION_PUBLIC_STATUS_MAIL_*` for status pages) keep working as a fallback; otherwise email is off. Use **Send test email** in Settings, Email to check the setup; it shows Resend's own error, for example an unverified domain. Email links need the Public Core URL (Settings, General or `ORION_PUBLIC_URL`). The link-signing secret is generated and stored automatically; `ORION_ALERT_EMAIL_SECRET` or `ORION_JWT_SECRET` still override it.

## Alerts

| Variable | Default | Used by | What it does |
|---|---|---|---|
| `ORION_ALERT_ALLOW_PRIVATE_WEBHOOKS` | `false` | both | Let webhook alerts reach LAN or loopback receivers such as ntfy or Home Assistant. |
| `ORION_ALERT_COOLDOWN_SECONDS` | `300` | Worker | Minimum gap between repeats of the same alert for one incident. A rule can override it. |
| `ORION_ALERT_RECOVERY_NOTIFICATIONS` | `true` | Worker | Also notify when an incident resolves. |
| `ORION_NODE_FAIL_AFTER_ENFORCE` | `true` | API, Worker | Wait for a Node monitor's `fail_after` failed checks in a row before opening an incident. Node reports arrive at the API, so it must be set on the API container (and on the Worker for consistency). Set `false` to open an incident on the first failure, as before fail-after was enforced. |
| `ORION_ALERT_TLS_EXPIRY_DAYS` | `14` | Worker | Warn this many days before a certificate expires. |
| `ORION_ALERT_SMTP_HOST` | empty | both | Fallback only: SMTP server for email alert channels, used when no Resend key is set. |
| `ORION_ALERT_SMTP_PORT` | `587` | both | SMTP port. |
| `ORION_ALERT_SMTP_USERNAME` | empty | both | SMTP login. |
| `ORION_ALERT_SMTP_PASSWORD` | empty | both | SMTP password. `ORION_ALERT_SMTP_PASSWORD_FILE` reads it from a file instead (Docker or Kubernetes secrets). |
| `ORION_ALERT_SMTP_FROM` | empty | both | Sender address. |
| `ORION_ALERT_SMTP_TLS` | `starttls` | both | `starttls`, `tls` or `none`. |
| `ORION_ALERT_EMAIL_SECRET` | empty | both | Signs the confirm and unsubscribe links in alert email. `ORION_ALERT_EMAIL_SECRET_FILE` reads it from a file. Optional now: when neither this nor `ORION_JWT_SECRET` is set, Core generates a secret once, stores it in its database and shares it between the API and the Worker. Set it explicitly (the same value on both) to keep links valid across a database restore into a new install. The Public Core URL is needed too. |

## Public status pages

Public status page subscriber mail is off by default. Pages, badges and feeds work without it. To turn it on with Resend, set `ORION_PUBLIC_STATUS_MAIL_ENABLED=true`, `ORION_PUBLIC_STATUS_URL_ORIGIN` and `ORION_PUBLIC_STATUS_SUBSCRIBER_SECRET`, and add the Resend key and sender above; the SMTP rows below are then not needed. They remain as the fallback when no Resend key is set.

| Variable | Default | Used by | What it does |
|---|---|---|---|
| `ORION_PUBLIC_STATUS_MAIL_ENABLED` | `false` | API | Send subscriber confirmation, incident and maintenance mail. Needs the origin and subscriber secret below, plus a Resend key and sender (or, as the fallback, the SMTP host and from address). |
| `ORION_PUBLIC_STATUS_MAIL_HOST` | empty | API | SMTP server. |
| `ORION_PUBLIC_STATUS_MAIL_PORT` | `587` | API | SMTP port. |
| `ORION_PUBLIC_STATUS_MAIL_USERNAME` | empty | API | SMTP login. |
| `ORION_PUBLIC_STATUS_MAIL_PASSWORD` | empty | API | SMTP password. |
| `ORION_PUBLIC_STATUS_MAIL_FROM_EMAIL` | empty | API | Sender address. |
| `ORION_PUBLIC_STATUS_MAIL_FROM_NAME` | `Orion Status` | API | Sender name. |
| `ORION_PUBLIC_STATUS_MAIL_REPLY_TO` | empty | API | Reply-To address. |
| `ORION_PUBLIC_STATUS_URL_ORIGIN` | empty | API | Public origin of the status pages, for example `https://status.example.com`, used in email links. |
| `ORION_PUBLIC_STATUS_SUBSCRIBER_SECRET` | empty | API | Encrypts subscriber addresses. Without it Core stores only hashes, so operators cannot see, export or import full addresses. |
| `ORION_STATUS_PAGES_CNAME_TARGET` | the host of the status origin, then of `ORION_PUBLIC_URL` | API | The host or IP address custom status page domains must point at (a `CNAME` for a hostname, an `A` or `AAAA` record for an IP address). |

## Update checks

Core asks the GitHub releases of `sunday-studio/orion` for the newest release about once a day. It sends
no credentials and nothing about your installation. It is on by default, including on installs upgraded
from earlier releases. Turn it off under Settings, System (or `PUT /v1/settings/updates` with
`auto_check: false`) on a host that must not reach `api.github.com`.

## Image-level

`GIN_MODE=release` is set in the image. Docker Compose also reads `ORION_CORE_IMAGE`, `ORION_HTTP_PORT` and the `ORION_CORE_*` and `ORION_WORKER_*` memory and CPU limits; those are Compose settings, not Core settings. See [Core Docker deployment](core-docker.md).
