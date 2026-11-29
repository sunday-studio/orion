import assert from "node:assert/strict";
import { test } from "node:test";
import {
  endpoints,
  grpcEndpoint,
  otelGrpcSnippet,
  otelHttpSnippet,
  otlpBase,
  sendSnippets,
} from "./snippets.ts";

const origin = "https://orion.example.com";

test("the endpoints list covers native logs, the OTLP base and each OTLP signal", () => {
  const list = endpoints(origin);
  assert.deepEqual(
    list.map((e) => [e.label, e.method, e.url]),
    [
      ["Native JSON (logs)", "POST", "https://orion.example.com/v1/ingest/logs"],
      ["OpenTelemetry", undefined, "https://orion.example.com/v1/ingest/otlp"],
      ["OTLP logs", "POST", "https://orion.example.com/v1/ingest/otlp/v1/logs"],
      ["OTLP metrics", "POST", "https://orion.example.com/v1/ingest/otlp/v1/metrics"],
      ["OTLP traces", "POST", "https://orion.example.com/v1/ingest/otlp/v1/traces"],
    ],
  );
  assert.ok(list[1].hint, "the base endpoint explains that the SDK adds the path");
});

test("each OTLP signal address is the base plus the path an exporter appends", () => {
  const base = otlpBase(origin);
  for (const signal of ["logs", "metrics", "traces"]) {
    assert.ok(
      endpoints(origin).some((e) => e.url === `${base}/v1/${signal}`),
      signal,
    );
  }
});

test("the HTTP snippet uses the base endpoint, protobuf and a percent-encoded header space", () => {
  const code = otelHttpSnippet(origin, "adwen");
  assert.match(
    code,
    /OTEL_EXPORTER_OTLP_ENDPOINT=https:\/\/orion\.example\.com\/v1\/ingest\/otlp\n/,
  );
  assert.match(code, /OTEL_EXPORTER_OTLP_PROTOCOL=http\/protobuf/);
  assert.match(code, /OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer%20\$ORION_KEY"/);
  assert.match(code, /OTEL_SERVICE_NAME="adwen"/);
  assert.doesNotMatch(code, /v1\/logs|LOGS_ENDPOINT/);
});

test("the gRPC snippet points at port 4317 on the same host and says it is opt-in", () => {
  const code = otelGrpcSnippet(origin, "adwen");
  assert.match(code, /OTEL_EXPORTER_OTLP_ENDPOINT=https:\/\/orion\.example\.com:4317\n/);
  assert.match(code, /OTEL_EXPORTER_OTLP_PROTOCOL=grpc/);
  assert.match(code, /authorization=Bearer%20\$ORION_KEY/);
  assert.match(code, /ORION_OTLP_GRPC_ADDR/);
  assert.equal(grpcEndpoint("http://100.100.108.49:8999"), "http://100.100.108.49:4317");
  assert.equal(grpcEndpoint("not a url"), "http://<core-host>:4317");
});

test("a service name with spaces or shell characters is quoted", () => {
  assert.match(otelHttpSnippet(origin, 'my "app" $1'), /OTEL_SERVICE_NAME="my \\"app\\" \\\$1"/);
});

test("curl keeps a real space in its header, as curl sends it as written", () => {
  const [curl, otel, grpc] = sendSnippets(origin, "adwen");
  assert.equal(curl.id, "curl");
  assert.match(curl.code, /-H "Authorization: Bearer \$ORION_KEY"/);
  assert.doesNotMatch(curl.code, /%20/);
  assert.deepEqual([otel.id, grpc.id], ["otel", "otel-grpc"]);
  assert.match(sendSnippets(origin, "x", '{"body":"hi"}')[0].code, /-d '\{"body":"hi"\}'/);
});
