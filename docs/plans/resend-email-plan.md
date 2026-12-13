# Resend as the default email system plan

Status: **done**, implemented and released in 0.6.0 (2026-12-13). Design record; the shipped behaviour, decisions and review verdicts are in [M7: Alerting and email](../milestones/m7-alerting-and-email.md) and the user-facing guide is [upgrade notes 0.6.0](../deployment/upgrade-notes-0.6.0.md). Where this plan and the shipped behaviour differ, the milestone and the notes win. One deliberate change: this plan says the environment wins over Settings; as shipped, a value saved in Settings wins over the environment (D-061).

## Goal

The user configures one Resend API key and Orion ships all the email templates. Alert mail and public
status page subscriber mail both go through it.

## Current state (verified in code)

Two unrelated raw-SMTP senders:

- **Alerts** (Worker, delivery loop): `apps/core/internal/service/alert-email-mailer.go`
  (`AlertEmailConfigured`, `SendAlertEmail`, `alertEmailBytes`; plain text only, own TLS/STARTTLS
  handling) and `alert-email-delivery.go` (`deliverEmailPayload`: per-recipient send, records
  `AlertDeliveryRecipient` so retries do not double send; subject and body from `alertEmailSubject` /
  `alertEmailBody`; `List-Unsubscribe` headers). Confirmation mail:
  `alert-email-recipients.go:81` (`AddRecipient`). Links are signed by `alert-email-token.go` using
  `ORION_ALERT_EMAIL_SECRET` (or `ORION_JWT_SECRET`). Config: `ORION_ALERT_SMTP_HOST/PORT/USERNAME/
  PASSWORD/FROM/TLS` and `ORION_ALERT_EMAIL_SECRET` (`config.go:142-148`, password and secret support
  `_FILE` via `getEnvOrFile`). Validation of a channel: `api/alert_route_rule_validation.go:249`.
- **Status page subscribers** (API process): `apps/core/internal/api/status_page_public_mailer.go`
  (`sendStatusPageSubscriberConfirmation`, `sendStatusPageIncidentUpdateMail`, `deliverPublicStatusMail`
  over `net/smtp`; plain text only; test seam `Server.publicStatusMailSend` in `routes.go:45`). Config:
  `ORION_PUBLIC_STATUS_MAIL_*` (`config.go:129-136`; the password has no `_FILE` support) plus
  `ORION_PUBLIC_STATUS_SUBSCRIBER_SECRET` and `ORION_PUBLIC_STATUS_URL_ORIGIN`, enforced by
  `ValidateConfig` (`config.go:299-369`).
- **Docs:** `docs/deployment/core-environment.md` (lines ~64-85) documents both blocks;
  `docs/getting-started.md:115` says email needs SMTP settings in `.env`.
- **No templates and no HTML** exist; there is no "send test email" for the email channel type
  distinct from the webhook-style alert test.
- Nothing references Resend in code (grep of `apps/` finds only the unrelated word "resend" for
  confirmation links).

## Recommended design

### Resend as default, SMTP kept as fallback

Add a transport abstraction with two implementations and make Resend preferred when a key is present:

```go
// apps/core/internal/mail/mailer.go (new package, lowercase kebab file names)
type Message struct { To []string; Subject, HTML, Text string; Headers map[string]string; ReplyTo string; Tags map[string]string; IdempotencyKey string }
type Mailer interface { Send(ctx context.Context, m Message) (id string, err error); Configured() error }
```

Selection order: `ORION_RESEND_API_KEY` set means Resend; else the existing SMTP variables (alert or
status) mean SMTP; else mail is off. Rationale for keeping SMTP: self-hosters behind firewalls, existing
installs must not break on upgrade, and the code is already tested. Removing it is a later decision.
Existing `ORION_ALERT_SMTP_*` and `ORION_PUBLIC_STATUS_MAIL_*` keep working unchanged.

### One key for both paths

New env vars read once into `config.Config`, used by both the Worker (alerts) and the API (status
pages):

| Variable | Default | Notes |
|---|---|---|
| `ORION_RESEND_API_KEY` | empty | Secret; `ORION_RESEND_API_KEY_FILE` supported through `getEnvOrFile` like `ORION_ALERT_SMTP_PASSWORD` |
| `ORION_EMAIL_FROM` | empty | Required with the key; `Name <addr@verified-domain>` |
| `ORION_EMAIL_FROM_NAME` | `Orion` | Display name; status pages may override per page title |
| `ORION_EMAIL_REPLY_TO` | empty | Optional |

The status page mail keeps `ORION_PUBLIC_STATUS_MAIL_ENABLED` as its on switch (so operators can
disable subscriber mail even with a key), but with Resend it no longer needs host, port, username,
password or from. `ValidateConfig` must relax those requirements when a Resend key is set while still
requiring `ORION_PUBLIC_STATUS_SUBSCRIBER_SECRET` and `ORION_PUBLIC_STATUS_URL_ORIGIN`. The alert email
link-signing secret (`ORION_ALERT_EMAIL_SECRET` or JWT secret) is not an SMTP concern and stays
required for confirmation and unsubscribe links; recommend defaulting it to a value derived and
persisted in the database at first run so the user really only sets the Resend key (decision 4).

### Sender address and verified domain

Resend only sends from addresses on a domain verified in the Resend dashboard (DNS records), except
its shared test sender `onboarding@resend.dev`, which may deliver only to the account owner's own
address (to verify against current Resend docs). So:

- No auto-default sender: require `ORION_EMAIL_FROM`, validate the format with `net/mail`, and show the
  domain in the Settings page with a hint "must be verified in Resend".
- Provide a "Send test email" check (below) that surfaces Resend's own error text for an unverified
  domain, which is the failure users will hit first.
- Do not call the Resend domains API in v1 (needs a broader key scope); optionally later.

### Where the key is set

Recommend both, env wins:

- **Env var** (`ORION_RESEND_API_KEY` or `_FILE`): the documented path for Docker and Kubernetes
  secrets; works on API and Worker (both containers need it, as with `ORION_ALERT_EMAIL_SECRET`, see
  `docs/deployment/core-environment.md` line 70).
- **Settings page** (Settings, Email): writes to `instance_settings` like `RegistrationToken` and
  `PublicURL` (`db/instance-models.go`), and `SavedPublicURL` already shows the Worker reading Settings
  from SQLite, so no env duplication on the Worker is needed. Store encrypted at rest with a key
  derived from the instance secret rather than plaintext, return only a masked value
  (`re_****abcd`) from the API, never log it, redact it in audit entries (`audit_log_exempt.go`
  pattern), and rotate by overwrite. If env and Settings are both set, env wins and the UI says so
  read-only. (Note: `RegistrationToken` is stored plain today; do not copy that for an API key that can
  send mail as the operator.)

### Built-in templates

Package `apps/core/internal/mail/templates/` with Go `html/template` plus `text/template` (stdlib, no new
dependency), embedded via `go:embed`. One shared layout (header, footer, unsubscribe line) and a
plain-text twin for every template. Inline CSS only, table layout, light and dark safe, under 100 KB.

| Key | Used by | Replaces |
|---|---|---|
| `alert-fired` | alert delivery, `incident_opened` | `alertEmailBody` / `alertEmailSubject` |
| `alert-recovered` | `incident_resolved` | same |
| `alert-test` | channel "Send test" (`event_type: test`) | same |
| `alert-recipient-confirm` | `AddRecipient` / resend confirmation | text at `alert-email-recipients.go:81` |
| `incident-update` | status page incident update | `sendStatusPageIncidentUpdateMail` |
| `status-subscribe-confirm` | status page subscribe | `sendStatusPageSubscriberConfirmation` |
| `status-unsubscribed` (optional) | after unsubscribe | none today |
| `email-test` | Settings, Email "Send test" | none |

Rendering fits the existing code: build a typed view model from the existing `AlertPayload`
(`alert-payload.go`) and the status page structs, render to `Message{HTML, Text}`, and send through the
`Mailer`. Subjects stay as they are today (`[Orion] ALERT: ...`) plus `EmailSubjectPrefix`. Escape all
user-controlled fields via `html/template` (incident titles, monitor names, update messages).

### Sending behaviour

- Resend client: `net/http` POST with timeout 15 s, no SDK. Retries stay in the existing delivery
  retry (`alert-delivery-retry.go`); map HTTP 429 and 5xx to retryable errors and 4xx (bad key,
  unverified domain) to a clear `configure` stage error, as `deliverEmailPayload` already does for
  SMTP configuration errors.
- Per-recipient sends with `AlertDeliveryRecipient` bookkeeping stay as is (one email per recipient so
  an unsubscribe link is personal). Use an idempotency key `deliveryID:recipientID` so a retry after a
  timeout cannot double send (if Resend supports it; verify).
- Respect Resend rate limits: a small token bucket (default 2 requests per second, to verify) in the
  Resend mailer. A digest or batch endpoint is out of scope.
- Keep `List-Unsubscribe` and `List-Unsubscribe-Post` headers via the message `Headers`.
- Never log the API key or response bodies containing recipient lists.

### Resend API shape (not verified here)

From memory, to be checked against the current Resend documentation before implementation: `POST
https://api.resend.com/emails` with `Authorization: Bearer <key>`, JSON `from`, `to` (array),
`subject`, `html`, `text`, `reply_to`, `headers`, `tags`; success returns `{ "id": "..." }`; errors
return a JSON object with a `message` and a status code; an `Idempotency-Key` header and a default
rate limit of about 2 requests per second exist. This could not be verified in this environment, so the
implementation task starts with a check of the live docs and a recorded fixture for tests.

## Data model, migration, API, OpenAPI

- Migration: `instance_settings.email_provider`, `email_from`, `email_reply_to`,
  `email_resend_key_enc` (all `NOT NULL DEFAULT ''`). No change to alert tables.
- API: `GET|PUT /v1/settings/email` (masked key, provider in use, source `env` or `settings`, from
  address, whether SMTP fallback is active) and `POST /v1/settings/email/test` (`{to}` sends the
  `email-test` template, returns the provider message id or Resend's error). Annotate routes, run
  `make generate-openapi` and `make generate-sdk`. Add the two routes to audit logging, redacting the
  key.
- Config: new fields in `config.go`; `ValidateConfig` rules described above.
- Status endpoint: expose `mail_provider` in the existing health or runtime diagnostics so the Console
  can show "Email: Resend" or "Email: SMTP (fallback)" or "off".

## Console changes (apps/console)

- Settings, Email page: key field (masked), from, reply-to, "Send test email", state badge, a note when
  env is overriding.
- Alerts, Channels, Email: remove "needs SMTP in .env" copy; show a warning link to Settings, Email when
  mail is not configured; keep the recipient confirmation flow.
- Status page subscriber settings: same warning when mail is off.
- Delivery log: show "resend" as the transport and the error stage.

## Docs changes

- `docs/getting-started.md` Alerts step (line ~115): "add an Email channel; set a Resend API key in
  Settings, Email (or `ORION_RESEND_API_KEY`) and verify a sending domain in Resend; Send test".
- `docs/deployment/core-environment.md`: new rows above; mark SMTP variables as the fallback; note both
  API and Worker need the key when set by env.
- `docs/node-core-contract.md` is unaffected. Add `docs/deployment` upgrade note for the release.
- Deployment files under `deploy/` (Compose env passthrough for the new variables, plus `.env.example`
  if present) change in the same release.

## Test plan

- Unit: template rendering (HTML escapes hostile titles, text twin matches), subject builders,
  `Mailer` selection order, `ValidateConfig` matrix (Resend only, SMTP only, both, none).
- Resend client tests against `httptest.Server`: success, 401, 422 unverified domain, 429 with retry,
  5xx, timeout; assert the key never appears in logs or errors.
- Delivery tests: extend `alert-email_test.go` so retries after a partial failure do not double send
  and idempotency keys are stable; keep the SMTP tests as the fallback suite.
- Status page: `publicStatusMailSend` seam test for subscribe and update with the new mailer.
- Manual (by the owner): one real "Send test email" with a verified domain; this cannot be automated
  without a live key.
- `cd apps/core && go test ./...`, `cd apps/console && npm run build`, `make code-line-limit`.

## PR-sized tasks

1. **apps/core**: `mail` package: `Mailer` interface, SMTP adapter wrapping the current code, Resend
   client, selection from config, tests. No call sites change.
2. **apps/core**: template package with embedded HTML and text templates plus golden tests.
3. **apps/core**: move alert delivery and recipient confirmation to the `Mailer` and templates.
4. **apps/core**: move status page subscriber mail to the `Mailer` and templates; relax
   `ValidateConfig`.
5. **apps/core**: settings migration, encrypted key storage, `GET|PUT /v1/settings/email`,
   `POST /v1/settings/email/test`, OpenAPI, SDK.
6. **apps/console**: Settings, Email page; channel and status page warnings.
7. **deploy + docs**: Compose env passthrough, `core-environment.md`, getting-started, upgrade note.

## Decisions needed from the owner

1. Keep SMTP as a fallback (recommended) or remove it in this release?
2. One shared key and sender for alerts and status pages (recommended), or separate senders so status
   mail can come from a customer-facing domain? Recommend shared by default with an optional
   per-status-page from later.
3. Key location: env only, or env plus Settings page (recommended, encrypted, env wins)?
4. Derive and persist the link-signing secret automatically so users never set
   `ORION_ALERT_EMAIL_SECRET` (recommended), or keep it explicit?
5. Sender: require the user's verified domain (recommended) and allow `onboarding@resend.dev` only for
   the test email?
6. Template customisation: ship fixed templates (recommended for v1), or allow brand overrides (logo,
   footer text) in Settings?
7. HTML plus text for everything (recommended) or text only for alert mail to keep pages readable in
   pagers?
8. Confirm the Resend API details (endpoint, idempotency header, rate limit, onboarding sender rules)
   against the live docs before implementation; these were not verified in this plan.
