import assert from "node:assert/strict";
import { describe, it } from "node:test";
import {
  customThresholdSeconds,
  formatSilence,
  silenceStatus,
  thresholdChoice,
} from "./silence-alert-model.ts";

describe("silence alert model", () => {
  it("formats durations compactly", () => {
    assert.equal(formatSilence(12), "12 s");
    assert.equal(formatSilence(720), "12 min");
    assert.equal(formatSilence(7500), "2 h 5 min");
    assert.equal(formatSilence(7200), "2 h");
    assert.equal(formatSilence(3 * 86400 + 4 * 3600), "3 d 4 h");
  });

  it("maps stored thresholds to presets or custom", () => {
    assert.equal(thresholdChoice(3600), "3600");
    assert.equal(thresholdChoice(1200), "custom");
  });

  it("accepts custom minutes only between 5 minutes and 7 days", () => {
    assert.equal(customThresholdSeconds("10"), 600);
    assert.equal(customThresholdSeconds("4"), null);
    assert.equal(customThresholdSeconds("10081"), null);
    assert.equal(customThresholdSeconds("10080"), 604800);
    assert.equal(customThresholdSeconds("abc"), null);
  });

  it("describes the four card states", () => {
    assert.deepEqual(silenceStatus({ enabled: false }), {
      tone: "unknown",
      text: "Off",
    });
    assert.deepEqual(
      silenceStatus({
        enabled: true,
        state: "ok",
        silent_for_seconds: 12,
        last_ingest_at: "x",
      }),
      { tone: "up", text: "Receiving logs, last 12 s ago" },
    );
    assert.deepEqual(
      silenceStatus({
        enabled: true,
        state: "firing",
        silent_for_seconds: 7200,
        last_ingest_at: "x",
      }),
      { tone: "down", text: "Silent for 2 h" },
    );
    assert.match(
      silenceStatus({ enabled: true, state: "ok", silent_for_seconds: 0 }).text,
      /first log/,
    );
  });
});
