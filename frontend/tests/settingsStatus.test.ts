// The status line of Settings' Models and keys card: it names a provider only
// once the person chose one, and says of the AI Review key where it is and
// never what it is.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import type { app } from "../bindings";

const { providerStatus } = await import("../src/pages/Settings.tsx");

const setup = (s: Partial<app.SetupStatusView>) => ({ policyExists: true, providerSetUp: true, provider: "anthropic", model: "claude-sonnet-5-5", ...s }) as app.SetupStatusView;
const noKey = { stored: false, envSet: false, envName: "AGENTRY_JEV_API_KEY" } as unknown as app.JevKeyView;

test("a runner policy written from its defaults names no provider the person never chose", () => {
  assert.equal(providerStatus(setup({ providerSetUp: false }), null), "No provider chosen yet.");
});

test("no runner policy at all says the same", () => {
  assert.equal(providerStatus(setup({ policyExists: false, providerSetUp: false }), null), "No provider chosen yet.");
});

test("a chosen provider is named with its model", () => {
  assert.equal(providerStatus(setup({}), null), "Anthropic (Claude), claude-sonnet-5-5.");
});

test("runs paid with the account's credits say so", () => {
  assert.equal(providerStatus(setup({ provider: "agentry", model: "" }), null), "Paid with your Agentry credits.");
});

test("each half stands alone when the other's read failed", () => {
  assert.equal(providerStatus(null, noKey), "No AI Review key.");
  assert.equal(providerStatus(setup({ providerSetUp: false }), noKey), "No provider chosen yet · No AI Review key.");
});
