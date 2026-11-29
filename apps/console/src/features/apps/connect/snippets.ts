// Imports nothing from the app so the node test project (no path aliases) can load it.

/** The shape of a tab in the design system's CodeTabs. */
type CodeTab = { id: string; label: string; code: string };

/** One address an app can send to. `url` is what gets copied; `method` is shown in front of it. */
export type Endpoint = { label: string; url: string; method?: "POST"; hint?: string };

/** The OTLP/HTTP base. An OpenTelemetry exporter appends /v1/logs, /v1/metrics and /v1/traces to it. */
export const otlpBase = (origin: string) => `${origin}/v1/ingest/otlp`;

/** Where the opt-in OTLP/gRPC receiver listens by default (ORION_OTLP_GRPC_ADDR, port 4317). */
export const grpcEndpoint = (origin: string) => {
  try {
    const url = new URL(origin);
    return `${url.protocol}//${url.hostname}:4317`;
  } catch {
    return "http://<core-host>:4317";
  }
};

/** Everything an app can send to: its logs in Orion's own JSON, and logs, metrics and traces as OTLP. */
export const endpoints = (origin: string): Endpoint[] => [
  { label: "Native JSON (logs)", url: `${origin}/v1/ingest/logs`, method: "POST" },
  {
    label: "OpenTelemetry",
    url: otlpBase(origin),
    hint: "Base endpoint for logs, metrics and traces: the SDK adds the path",
  },
  { label: "OTLP logs", url: `${otlpBase(origin)}/v1/logs`, method: "POST" },
  { label: "OTLP metrics", url: `${otlpBase(origin)}/v1/metrics`, method: "POST" },
  { label: "OTLP traces", url: `${otlpBase(origin)}/v1/traces`, method: "POST" },
];

const quote = (value: string) => `"${value.replace(/(["\\$`])/g, "\\$1")}"`;

/**
 * OpenTelemetry over HTTP for all three signals, with the variables every SDK reads. The space in the
 * header is written as %20, as the specification says (the SDKs decode it).
 */
export const otelHttpSnippet = (origin: string, service: string) => `# logs, metrics and traces
export OTEL_SERVICE_NAME=${quote(service)}
export OTEL_EXPORTER_OTLP_ENDPOINT=${otlpBase(origin)}
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer%20$ORION_KEY"`;

/** The same over gRPC, which Core only serves when ORION_OTLP_GRPC_ADDR is set. */
export const otelGrpcSnippet = (
  origin: string,
  service: string,
) => `# Needs the OTLP/gRPC receiver on Core (ORION_OTLP_GRPC_ADDR). https:// when TLS is in front.
export OTEL_SERVICE_NAME=${quote(service)}
export OTEL_EXPORTER_OTLP_ENDPOINT=${grpcEndpoint(origin)}
export OTEL_EXPORTER_OTLP_PROTOCOL=grpc
export OTEL_EXPORTER_OTLP_HEADERS="authorization=Bearer%20$ORION_KEY"`;

/** "Send data" examples: a plain HTTP log, or OpenTelemetry. Orion has no SDKs. */
export const sendSnippets = (
  origin: string,
  service: string,
  payload = '{"body":"Hello from Orion"}',
): CodeTab[] => [
  {
    id: "curl",
    label: "curl",
    code: `curl -X POST ${origin}/v1/ingest/logs \\
  -H "Authorization: Bearer $ORION_KEY" \\
  -d '${payload}'`,
  },
  { id: "otel", label: "OpenTelemetry", code: otelHttpSnippet(origin, service) },
  { id: "otel-grpc", label: "OTel gRPC", code: otelGrpcSnippet(origin, service) },
];
