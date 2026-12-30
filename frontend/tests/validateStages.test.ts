// A validation names the registry's stages that ran on this computer and the
// ones that did not, and lists the scaffold lines still in the folder: on the
// Validate page and on the Build tab's card, passed or failed.
import { window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const g = globalThis as any;
g.IS_REACT_ACT_ENVIRONMENT = true;

const React = await import("react");
const { createRoot } = await import("react-dom/client");
const { default: Validate } = await import("../src/pages/Validate.tsx");
const { ValidateCard } = await import("../src/pages/Build.tsx");

const stages = {
  ran: ["manifest rules V1-V5, V7-V11", "S1 inventory (binaries, nested archives, encoding)", "S3 hidden content", "S4 injection signatures (bundle 1.2.3)"],
  notRun: ["S2 secrets", "S5 AI Review"],
};
const result = {
  dir: "/tmp/demo", passed: true, errorCount: 0, warnCount: 0, inventoryFailing: 0, fileCount: 4, bundleVersion: "1.2.3", bundleSource: "embedded",
  issues: [], inventory: [], findings: [], unfinished: [], stages,
};
const scaffold = {
  ...result, passed: false,
  unfinished: [
    { file: "agent.yaml", marker: "TODO summary", message: "write one line saying what this QuickAgent does" },
    { file: "LICENSE", line: 1, marker: "placeholder licence note", message: "replace the note with the licence's full text" },
  ],
};

type View = { text: string; lists: string[][] };

async function rendered(node: React.ReactElement, act?: (el: HTMLElement) => void): Promise<View> {
  const el = window.document.body.appendChild(window.document.createElement("div")) as unknown as HTMLElement;
  const root = createRoot(el);
  await React.act(async () => { root.render(node); });
  if (act) await React.act(async () => { act(el); await new Promise((r) => setTimeout(r, 0)); });
  const view = {
    text: el.textContent ?? "",
    lists: Array.from(el.querySelectorAll(".validate-stages ul")).map((ul) => Array.from(ul.children).map((li) => li.textContent ?? "")),
  };
  await React.act(async () => root.unmount());
  return view;
}

const places: Record<string, (r: object) => Promise<View>> = {
  "the Validate page": (r) => {
    g.go = { app: { App: { ChooseDirectory: async () => "/tmp/demo" }, ValidateAPI: { Run: async () => r }, BuildAPI: { ReviewStatus: async () => ({ key: { ready: false }, modelName: "" }) } } };
    return rendered(React.createElement(Validate, { registry: "https://r.example" }), (el) => {
      const choose = Array.from(el.querySelectorAll("button")).find((b) => b.textContent === "Choose…");
      assert.ok(choose);
      choose.click();
    });
  },
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  "the Build tab's card": (r) => rendered(React.createElement(ValidateCard, { result: r as any })),
};

for (const [place, show] of Object.entries(places)) {
  test(`${place} names the stages beside a pass`, async () => {
    const v = await show(result);
    assert.match(v.text, /PASSED/);
    assert.deepEqual(v.lists, [stages.ran, stages.notRun]);
    assert.match(v.text, /its verdict decides/);
    assert.doesNotMatch(v.text, /scaffold line/);
  });

  test(`${place} lists the scaffold lines, with their places, beside a failure`, async () => {
    const v = await show(scaffold);
    assert.match(v.text, /FAILED/);
    assert.match(v.text, /2 scaffold lines to replace before publishing/);
    assert.match(v.text, /LICENSE:1placeholder licence notereplace the note with the licence's full text/);
    assert.match(v.text, /agent\.yamlTODO summary/);
    assert.deepEqual(v.lists, [stages.ran, stages.notRun]);
  });
}
