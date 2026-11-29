# Upgrade notes: 0.5.2

0.5.2 changes the Console only. The app Ingest tab now shows every address an app can send to and a matching
example for each, instead of the logs address alone. Core has no behavior, API or storage change, and there is
no migration. The Node has no change; it is rebuilt and released with the same version.

## Core

```sh
ORION_CORE_IMAGE=ghcr.io/sunday-studio/orion-core:0.5.2 docker compose up -d
```

- Take a backup first ([SQLite backup and restore](../sqlite-backup-restore.md)), as for any upgrade. Going
  back to 0.5.1 is safe.
- **Ingest tab.** An app's Ingest tab lists the native logs address, the OpenTelemetry base address (for SDKs
  and the Collector, which add `/v1/logs`, `/v1/metrics` and `/v1/traces` themselves), and the full OTLP logs,
  metrics and traces addresses, each with a copy button. The send examples are curl, OpenTelemetry over HTTP
  and OpenTelemetry over gRPC, with the app's name as the service name. The new app flow shows the same
  examples.
- The gRPC example uses port 4317 on the same host. That receiver is off unless you turn it on
  ([OTLP/gRPC](../otlp-grpc.md)), and it has no TLS of its own.
- The new app flow still waits for the app's first **log** before it says data arrived. An app that sends only
  metrics or traces keeps showing "listening" there, although its data is stored and visible.

## Nodes

No change is needed. A Node on 0.5.0 or 0.5.1 keeps working with this Core.
