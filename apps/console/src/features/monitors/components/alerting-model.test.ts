import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { DEFAULT_ALERTING, nextAlerting } from "./alerting-model.ts";

describe("alerting switches", () => {
  it("starts with an incident and an alert", () => {
    assert.deepEqual(DEFAULT_ALERTING, { autoIncident: true, autoAlert: true });
  });

  it("turns the alert off when the incident is turned off", () => {
    assert.deepEqual(nextAlerting(DEFAULT_ALERTING, { autoIncident: false }), {
      autoIncident: false,
      autoAlert: false,
    });
  });

  it("never allows an alert without an incident", () => {
    const off = { autoIncident: false, autoAlert: false };
    assert.deepEqual(nextAlerting(off, { autoAlert: true }), off);
  });

  it("keeps the alert choice when only the alert changes", () => {
    assert.deepEqual(nextAlerting(DEFAULT_ALERTING, { autoAlert: false }), {
      autoIncident: true,
      autoAlert: false,
    });
  });
});
