// The install review's list of what a release declares names the skills it
// ships, in the words the consent dialog and the CLI use for them.
import { window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const g = globalThis as any;
g.IS_REACT_ACT_ENVIRONMENT = true;

const React = await import("react");
const { createRoot } = await import("react-dom/client");
const { default: InstallWizard } = await import("../src/pages/InstallWizard.tsx");

async function rows(plan: Record<string, unknown>): Promise<string[][]> {
  g.go = { app: { InstallAPI: {
    Prepare: async () => ({
      id: "p1", version: "1.2.0", digest: "sha256:9c356fd0d20fef07", attestation: { state: "verified", keyId: "a1b2c3d4" },
      paths: { dest: "/tmp/skills/demo" }, capabilities: {}, diff: {}, declaredSecrets: [], optionalSecrets: [], ...plan,
    }),
    Cancel: async () => {},
  } } };
  const el = window.document.body.appendChild(window.document.createElement("div"));
  const root = createRoot(el);
  await React.act(async () => {
    root.render(React.createElement(InstallWizard, { registry: "https://r.example", agentRef: "demo1/demo@1.2.0", presetTarget: "claude-skill", startAtReview: true, onClose: () => {} }));
    await new Promise((r) => setTimeout(r, 0));
  });
  const found = Array.from(el.querySelectorAll(".caps-table tr")).map((tr) => Array.from(tr.children).map((c) => c.textContent ?? ""));
  await React.act(async () => root.unmount());
  return found;
}

test("the skills a release ships are a line of what it declares, after its knowledge", async () => {
  assert.deepEqual(await rows({ shipsSkills: true, capabilities: { knowledge: ["notes"] } }), [["knowledge", "ships notes"], ["skills", "the skills it ships"]]);
});

test("a release that ships no skills has no such line", async () => {
  assert.deepEqual(await rows({ shipsSkills: false, capabilities: { knowledge: ["notes"] } }), [["knowledge", "ships notes"]]);
});
