# Send logs to Orion

Status: **live**: apps, ingest keys, `POST /v1/ingest/logs` (JSON, array, NDJSON, optionally gzip), OTLP/HTTP ingest (protobuf and JSON) and an opt-in OTLP/gRPC receiver, `GET /v1/logs`, `GET /v1/logs/{id}`, the volume histogram, the field catalog, saved views and the live stream. Log-based alerts and incident linking come next; everything is specified in `apps/core/openapi.yaml`. Design: [plans/product-logs-plan.md](plans/product-logs-plan.md).

Orion collects *product logs*: what your app says about itself ("user signed up", "payment failed", "export finished", errors with context). There is no required schema. A plain message is a valid log; richer data gets richer filtering automatically.

## 1. Get an ingest key

In Orion: Logs, Apps, create an app, then create an ingest key. The key looks like `orion_ik_...`, is shown **once**, and can only write logs for that one app (it cannot read logs or touch monitors). To rotate: create a second key, deploy it, revoke the old one.

Over the API (admin login required): `POST /v1/apps`, then `POST /v1/apps/{id}/keys`.

## 2. Send a log

```sh
curl -X POST "$ORION_URL/v1/ingest/logs" \
  -H "Authorization: Bearer $ORION_INGEST_KEY" \
  -H "Content-Type: application/json" \
  -d '{"severity":"error","event":"payment.failed","body":"payment failed for order 8841","attributes":{"order_id":8841,"amount":4200,"currency":"EUR"}}'
```

Response `202 Accepted`:

```json
{"accepted": 1, "rejected": 0}
```

`202` means queued. Entries become searchable within about a second. The smallest valid request is `{"body":"hello"}`.

### Batching

Send an array, or newline-delimited JSON with `Content-Type: application/x-ndjson`:

```sh
printf '%s\n' '{"body":"job started","attributes":{"job":"export"}}' '{"body":"job finished","attributes":{"job":"export","rows":120}}' |
curl -X POST "$ORION_URL/v1/ingest/logs" -H "Authorization: Bearer $ORION_INGEST_KEY" -H "Content-Type: application/x-ndjson" --data-binary @-
```

Entries are checked one by one. A bad entry is reported in `errors` (with its `index` and a `code`) and the rest are still accepted:

```json
{"accepted": 98, "rejected": 2, "errors": [{"index": 3, "code": "entry_too_large", "message": "entry exceeds 65536 bytes"}]}
```

## 3. The entry format

Every field is optional, but each entry needs a `body` or an `event`.

| Field | Type | Meaning |
|---|---|---|
| `body` | string, or any JSON | The message. Structured bodies are kept and searchable as text. |
| `event` | string | Short stable name for product events, for example `payment.failed`. Lets you filter and alert on an event. |
| `severity` | string or number | `trace`, `debug`, `info`, `warn`, `error`, `fatal`. Also accepts OpenTelemetry numbers 1-24 and aliases (`warning`, `err`, `critical`, ...). Unknown values become `info`. |
| `timestamp` | string or number | RFC 3339 text, or Unix seconds, milliseconds or nanoseconds. Defaults to the time Orion receives it. |
| `attributes` | object | Anything, any shape. Limits: depth 8, 128 keys. |
| `resource` | object | Who emitted it: `service.name`, `service.version`, `deployment.environment`, `host.name`. |
| `trace_id`, `span_id`, `request_id` | string | Correlation ids. Clicking one filters to related logs. |
| `id` | string | Your own unique id (per app). Re-sending the same id is ignored, so retries are safe. |

Any other top-level field is stored as an attribute, so you can send the JSON your logger already produces.

Well-known attribute names get special treatment in the UI when present: `error.message`, `error.stack`, `user.id`, `http.method`, `http.status_code`, `http.route`, `request.id`.

## 4. Use OpenTelemetry instead

Apps that already use an OpenTelemetry SDK (or the OTel Collector) need no Orion code. The whole setup for all three signals, with examples for Node.js, Python, Go, Java and the Collector, is in [opentelemetry.md](opentelemetry.md). For logs alone, point the OTLP/HTTP logs exporter at Orion:

```sh
export OTEL_EXPORTER_OTLP_LOGS_ENDPOINT="$ORION_URL/v1/ingest/otlp/v1/logs"
export OTEL_EXPORTER_OTLP_LOGS_HEADERS="Authorization=Bearer%20$ORION_INGEST_KEY"
export OTEL_EXPORTER_OTLP_LOGS_PROTOCOL="http/json"   # http/protobuf also works
export OTEL_SERVICE_NAME="checkout-api"
```

Over gRPC (the default of many SDKs) use the opt-in receiver on port 4317: `OTEL_EXPORTER_OTLP_ENDPOINT=http://host:4317`, `OTEL_EXPORTER_OTLP_PROTOCOL=grpc` and `OTEL_EXPORTER_OTLP_HEADERS="authorization=Bearer%20<ingest key>"`. It shares the parsing, limits, redaction and rate limit below; see [otlp-grpc.md](otlp-grpc.md) for setup and the gRPC status codes.

OTLP log records map to Orion entries (a successful response mirrors the request encoding and reports rejected records in `partial_success`; error responses (400, 401, 413, 415, 429) are Orion JSON envelopes rather than OTLP `Status` messages, which collectors handle by status code and `Retry-After`): `body`, `severityNumber`/`severityText`, `timeUnixNano`, `attributes`, `traceId`, `spanId`; the `resource` attributes become `resource`. In OTLP/JSON the ids are hex strings, as the OTLP specification says; Core also reads base64.

Apps can also send metrics and traces over OTLP with the same key: see [product-metrics.md](product-metrics.md) and [product-traces.md](product-traces.md). Log records that carry a `traceId` link to the trace: `GET /v1/traces/{trace_id}` reports how many log entries share it, and `GET /v1/logs?trace_id=` lists them.

## 5. Limits, errors and retries

| Limit | Value |
|---|---|
| Entry size | 64 KiB |
| Request size | 1 MiB (JSON), 5 MiB (NDJSON), at most 10,000 entries (413 beyond that) |
| Attributes | depth 8, 128 keys per entry |
| Retention | 14 days by default, per app; also capped by a per-app storage limit |

| Status | Meaning | What to do |
|---|---|---|
| `202` | Accepted (check `rejected`/`errors` for per-entry problems) | nothing |
| `400` | Request is not valid JSON/NDJSON | fix the payload |
| `401` | Missing, wrong or revoked ingest key | check the key |
| `413` | Request too large | send smaller batches |
| `415` | Unsupported content type | use JSON, NDJSON or OTLP |
| `429` | App rate limit or ingest queue full; has `Retry-After` | wait that many seconds, then retry the same batch |
| `5xx` | Orion is unavailable | retry with exponential backoff |

Retry only on `429` and `5xx`. `debug_sample_rate` per app keeps that fraction of `trace` and `debug` entries (0 drops them all, 1 keeps all); sampled-out entries still count as accepted. Set a client `id` on entries if duplicates would matter.

## 6. Secrets

Orion redacts the values of common secret keys before storing anything: `password`, `passwd`, `secret`, `token`, `authorization`, `api_key`, `apikey`, `cookie`, `set-cookie`, `private_key`, `credit_card` (case-insensitive, at any depth, in attributes and structured bodies). Add more key names per app in its redaction settings. Redaction is a safety net; do not log secrets on purpose. Know its limits:

- It matches **key names** by substring, so harmless keys such as `tokens_used` or `max_tokens` are redacted too; rename them or turn the defaults off per app (`redaction.disable_defaults`) and list your own keys.
- It does not scan plain-text message bodies. A secret inside `"body": "login with password hunter2"` is stored as sent.
- Storage caps are approximate: an entry's size is counted from the bytes received, not the bytes stored.

## 7. Reading logs (Console and API)

These need an admin login, not an ingest key:

| Endpoint | Purpose |
|---|---|
| `GET /v1/logs` | Search across apps and node service logs. Filters: `app_id`, `source`, `severity`, `event`, `q` (full text), `from`, `to`, `trace_id`, `request_id`, `attr=key:value`. Cursor pagination. |
| `GET /v1/logs/{id}` | One entry |
| `GET /v1/logs/histogram` | Volume over time by severity |
| `GET /v1/logs/fields?app_id=` | Attribute keys seen for an app, with types and cardinality (powers facets) |
| `GET /v1/logs/stream` | Live tail (Server-Sent Events) |
| `GET/POST/DELETE /v1/logs/views` | Saved filter sets |
| `/v1/apps`, `/v1/apps/{id}`, `/v1/apps/{id}/keys`, `/v1/apps/{id}/test-log` | Manage apps, keys, send a test log |

Notes: `GET /v1/logs` searches product logs by default; `source=node` lists node service logs in the same shape (`severity`, `q`, `from`, `to`, `node_id`). A request body may be gzip-compressed (`Content-Encoding: gzip`, as OpenTelemetry exporters send by default); the decompressed size obeys the same limits. The live stream (`GET /v1/logs/stream`) is Server-Sent Events: each `log` event carries one entry as JSON, a comment heartbeat arrives every 15 s, and reconnecting with `Last-Event-ID` replays up to 500 missed entries before going live (entries are ordered by their receive-time id, so one received at the same moment as the last replayed entry can be skipped); shutting Core down ends open streams; slow consumers lose entries rather than slowing ingest. Search `q` is a substring match over the body, event and attributes (ranked full-text search is a later improvement).

The stored lines and bytes per app (the Apps list, an app's page, and the storage figure in `GET /v1/logs/ingest-status`) come from a snapshot, not a count taken on each request: counting means reading the whole log table, which takes seconds to minutes on millions of lines. Core scans in the background, adds what it stores as it goes, keeps the snapshot in `logs.db` so a restart answers at once, and rescans after deletes or when the snapshot is old (ten times the last scan's duration, 15 seconds to 10 minutes). Figures can be slightly behind, by about the ingest rate times the scan time. On the first start after an upgrade, when there is no saved snapshot yet, the Apps pages show an estimate for the minutes the first scan takes.

Operational notes: logs live in their own `logs.db` next to `orion.db` (WAL, owner-only). Ingest is asynchronous: `202` means queued in memory (up to `ORION_LOGS_QUEUE_MAX` entries) and written within about a second; a hard crash can lose entries still in the queue. Retention (default 14 days, plus an optional per-app storage cap) is pruned hourly in small batches.

## 8. Alert on your logs

A log alert rule watches one app and opens a normal Orion incident when its logs match, so Webhook and Email alerts follow your existing alert routes, an error burst pages once, and the incident resolves when the condition clears. The Worker evaluates rules about every 30 seconds and needs the Worker process to be running.

| Mode | Fires when | Example |
|---|---|---|
| `threshold` | more than `threshold` matching entries arrive inside `window_seconds` | `severity >=error`, threshold 20, 5 minutes |
| `absence` | no matching entry arrives inside the window (a new rule gets one full window first) | `event export.finished`, 1 hour |
| `silence` | the app sent no logs at all for `window_seconds` (5 minutes to 7 days; filters are not allowed) | the app's **Alerts** tab, default 1 hour |

Create rules with `POST /v1/logs/alerts` (`name`, `app_id`, `mode`, `severity`, `event`, `q`, `threshold`, `window_seconds`); list, change or delete them under `/v1/logs/alerts`. Disabling or deleting a rule resolves its open incident. Each rule is grouped on its own, so two rules firing at once page separately.

To see logs around an incident use `GET /v1/incidents/{id}/logs` (the node's service logs, plus the app's logs when `app_id` is given or the incident came from a log alert rule): the window runs from 15 minutes before the incident opened to 5 minutes after it resolved.

### Silence alert (no logs received)

Open an app, then its **Alerts** tab, to turn on the opt-in silence alert and pick a threshold (5 minutes, 15 minutes, 1 hour, 6 hours, 24 hours, or a custom value up to 7 days). It is off by default and never created automatically. The API is `GET` and `PUT /v1/apps/{id}/silence-alert` (`enabled`, `threshold_seconds`); an app has at most one silence rule.

- It reads the app's last ingest time, so it costs one row read per evaluation and works at any log volume.
- Turning it on gives one full threshold of grace. An app that has never sent a log fires one threshold after you enable it, not before. Deleting an app's logs restarts that grace period instead of firing.
- It recovers on the next evaluation after a log arrives, resolving the incident. Disabling or deleting the rule also resolves it.
- Maintenance windows on the rule's monitor apply as for any monitor. Only logs are covered; metrics and traces are not.
