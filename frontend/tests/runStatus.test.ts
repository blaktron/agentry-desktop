// The line a run under way shows of what it is doing: the fields its
// harness reported, in order, none for one it did not, and a screen reader
// told it no more often than the interval, over a recorded run's events.
import { window } from "./dom.ts";
import { afterEach, mock, test } from "node:test";
import assert from "node:assert/strict";
import { ANNOUNCE_EVERY_MS, announceAfter, statusLine, tokensShort, type RunStatus } from "../src/runStatus.ts";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
(globalThis as any).IS_REACT_ACT_ENVIRONMENT = true;
const React = await import("react");
const { createRoot } = await import("react-dom/client");
const { RunStatusLine } = await import("../src/progress.tsx");

// The status Go sent over a recorded run, report by report.
const recorded: RunStatus[] = [
  {},
  { calling: "fs_list" },
  { step: "Read the code", stepsOpen: 2, steps: 3, calling: "fs_read", contextTokens: 41_200, contextLimit: 200_000, costUsd: 0.314 },
  { step: "Read the code", stepsOpen: 2, steps: 3, calling: "fs_read", more: 1, contextTokens: 48_900, contextLimit: 200_000, costUsd: 0.4 },
  { stepsOpen: 0, steps: 3, contextTokens: 1_250_000, costUsd: 1.5 },
];

test("each field the harness reported is in the line, and none it did not", () => {
  assert.deepEqual(recorded.map((s) => statusLine(s)), [
    "",
    "Calling fs_list",
    "Step: Read the code (2 of 3 open) · calling fs_read · context 41k of 200k (20%) · $0.31",
    "Step: Read the code (2 of 3 open) · calling fs_read (+1) · context 49k of 200k (24%) · $0.40",
    "Checklist: all 3 steps done · context 1.3M · $1.50",
  ]);
  assert.equal(statusLine(null), "");
  assert.equal(statusLine(undefined), "");
  assert.equal(statusLine({ steps: 4, stepsOpen: 4 }), "Checklist: 4 of 4 steps open");
});

test("token counts read in thousands and millions", () => {
  assert.deepEqual([999, 1000, 41_200, 1_000_000, 1_250_000].map(tokensShort), ["999", "1k", "41k", "1M", "1.3M"]);
});

test("a line that changed is announced at once the first time, then no sooner than the interval", () => {
  assert.equal(announceAfter(null, 5000), 0);
  assert.equal(announceAfter(1000, 4000), ANNOUNCE_EVERY_MS - 3000);
  assert.equal(announceAfter(1000, 1000 + ANNOUNCE_EVERY_MS), 0);
  assert.equal(announceAfter(1000, 1000 + 3 * ANNOUNCE_EVERY_MS), 0);
});

let root: ReturnType<typeof createRoot> | null = null;
let el: HTMLElement | null = null;
afterEach(async () => {
  mock.timers.reset();
  if (root) await React.act(async () => root?.unmount());
  el?.remove();
  root = null;
  el = null;
});

test("the visible line follows every report; the live region says the first at once and later ones once per interval", async () => {
  // The clock moves only when the test moves it, however long a render takes.
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: 1_000_000 });
  el = window.document.createElement("div");
  window.document.body.appendChild(el);
  root = createRoot(el);
  const show = (s: RunStatus) => React.act(async () => root?.render(React.createElement(RunStatusLine, { status: s })));
  const pass = (ms: number) => React.act(async () => mock.timers.tick(ms));
  const said = () => el?.querySelector("[data-run-status-said]")?.textContent;
  const shown = () => el?.querySelector("[data-run-status]")?.textContent;

  await show(recorded[0]);
  assert.equal(el.querySelector("[data-run-status]"), null, "a run that reported nothing drew a line");
  await show(recorded[1]);
  assert.equal(shown(), "Calling fs_list");
  assert.equal(said(), "Calling fs_list");
  assert.equal(el.querySelector("[data-run-status]")?.getAttribute("aria-live"), "off", "the visible line is announced itself");
  await pass(ANNOUNCE_EVERY_MS / 2);
  await show(recorded[2]);
  await show(recorded[3]);
  assert.match(shown() ?? "", /calling fs_read \(\+1\)/, "the visible line lagged the reports");
  await pass(ANNOUNCE_EVERY_MS / 2 - 1);
  assert.equal(said(), "Calling fs_list", "a line was said again inside the interval");
  await pass(1);
  assert.equal(said(), statusLine(recorded[3]), "the newest line was not said when the interval was over");
  await show(recorded[4]);
  assert.equal(said(), statusLine(recorded[3]), "the next interval did not start when the line was said");
  await pass(ANNOUNCE_EVERY_MS);
  assert.equal(said(), statusLine(recorded[4]));
});
