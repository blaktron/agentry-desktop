// A signature a retired key made: the words are the CLI's, and both places
// that describe a release's signature, its provenance and the install
// review, show them.
import { renderHarness, window } from "./a11y.ts";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { retiredNote } from "../src/attestation.ts";

const note = "signed by a retired key (retired 2026-09-20)";
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setTimeout(r, 0)); };

// The words the CLI prints for each retirement date a registry may give,
// written by the app's Go tests from the CLI it pins.
const cases = JSON.parse(readFileSync(new URL("./fixtures/retiredNotes.json", import.meta.url), "utf8")) as { retiredAt: string; note: string }[];

test("a signature by a retired key is described in the CLI's words", () => {
  assert.ok(cases.length > 5);
  for (const c of cases) assert.equal(retiredNote({ keyRetired: true, keyRetiredAt: c.retiredAt }), c.note, JSON.stringify(c.retiredAt));
  assert.equal(retiredNote({ keyRetired: true }), "signed by a retired key (the registry gives no retirement date)");
});

test("a key in use says nothing", () => {
  assert.equal(retiredNote({ keyRetiredAt: "2026-09-20T10:00:00Z" }), null);
  assert.equal(retiredNote(null), null);
  assert.equal(retiredNote(undefined), null);
});

test("a release's provenance says a retired key signed it", async () => {
  const root = await renderHarness("pages", "agent-retired-key");
  const page = root.querySelector('[data-preview="agent"]');
  const tab = Array.from(page?.querySelectorAll("button") ?? []).find((b) => /provenance/i.test(b.textContent ?? ""));
  assert.ok(page && tab, "the agent page has no provenance tab");
  tab.dispatchEvent(new window.MouseEvent("click", { bubbles: true }));
  await settle();
  assert.match(page.textContent ?? "", /signing key/);
  assert.ok(page.textContent?.includes(note), page.textContent ?? "");
});

test("the install review says a retired key signed the release", async () => {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const w = window as any;
  const attestation = { state: "verified", keyId: "a1b2c3d4", detail: "DSSE verified", keyRetired: true, keyRetiredAt: "2026-09-20T10:00:00Z" };
  w.go.app.InstallAPI = {
    ...w.go.app.InstallAPI,
    Prepare: async () => ({ id: "p1", version: "1.2.0", digest: "sha256:9c356fd0d20fef07", attestation, paths: { dest: "/tmp/skills/demo" }, capabilities: {}, diff: {} }),
  };
  const React = await import("react");
  const { createRoot } = await import("react-dom/client");
  const { default: InstallWizard } = await import("../src/pages/InstallWizard.tsx");
  const el = window.document.body.appendChild(window.document.createElement("div"));
  createRoot(el).render(React.createElement(InstallWizard, { registry: "https://r.example", agentRef: "demo1/demo@1.2.0", presetTarget: "claude-skill", startAtReview: true, onClose: () => {} }));
  await settle();
  assert.match(el.textContent ?? "", /DSSE signature valid/);
  assert.ok(el.textContent?.includes(note), el.textContent ?? "");
});
