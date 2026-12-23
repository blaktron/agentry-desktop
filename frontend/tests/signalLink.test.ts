// Linking Signal from the Messengers card: the code is drawn from the modules
// Go sends, with a text alternative, and the link is copyable; state changes
// are said; and the link leaves the window when the link ends however it
// ends, and ends when the panel is left.
import { window } from "./dom.ts";
import { afterEach, test } from "node:test";
import assert from "node:assert/strict";
import { IDLE, QUIET, codeOK, codePath, onLinkEvent, outcomeWords, type SignalLinkEvent } from "../src/signalLink.ts";
import { addTitle, removeWords } from "../src/messengers.ts";
import { emit } from "./wails-mock.ts";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const g = globalThis as any;
g.IS_REACT_ACT_ENVIRONMENT = true;
const React = await import("react");
const { createRoot } = await import("react-dom/client");
const { SignalLink } = await import("../src/pages/SignalLink.tsx");

const LINK = "sgnl://linkdevice?uuid=DUMMY-UUID-0000&pub_key=DUMMY-KEY-0000";
// A 21 by 21 code: finder patterns in three corners, the rest light.
const finder = ["1111111", "1000001", "1011101", "1011101", "1011101", "1000001", "1111111"];
const blank = "0".repeat(21);
const CODE = Array.from({ length: 21 }, (_, y) => {
  const row = y < 7 ? finder[y] : y >= 14 ? finder[y - 14] : "0000000";
  const left = y < 7 || y >= 14 ? row : "0000000";
  return left + "0000000" + (y < 7 ? finder[y] : "0000000");
}).map((r) => (r.length === 21 ? r : blank));

let root: ReturnType<typeof createRoot> | null = null;
let el: HTMLElement | null = null;
afterEach(async () => {
  if (root) await React.act(async () => root?.unmount());
  el?.remove();
  root = null;
  el = null;
  delete g.go;
});

const agent = { name: "assistant" } as never;
const kind = { kind: "signal", title: "Signal", steps: ["One.", "Two."], note: "Signal encrypts the conversation end to end.", added: false, fields: "link" } as never;

/** The panel, with Go's LinkSignal held until the test ends it. */
async function mount() {
  const calls = { cancel: 0, link: [] as string[][], copied: [] as string[] };
  let end: (r: unknown) => void = () => {};
  g.go = {
    app: {
      PersistentAPI: {
        LinkSignal: (name: string, device: string) => { calls.link.push([name, device]); return new Promise((res) => { end = res; }); },
        CancelSignalLink: () => { calls.cancel++; return true; },
      },
    },
  };
  g.runtime = undefined;
  let done = 0;
  const act = async (f: () => Promise<unknown>) => { await f(); return true; };
  el = window.document.createElement("div");
  window.document.body.appendChild(el);
  root = createRoot(el);
  const node = () => React.createElement(SignalLink, { agent, kind, busy: false, act, onDone: () => { done++; }, onBack: () => {} });
  await React.act(async () => { root!.render(node()); });
  return { calls, finish: async (r: unknown) => { await React.act(async () => { end(r); await Promise.resolve(); }); }, done: () => done, el: el! };
}

const scan: SignalLinkEvent = { agent: "assistant", phase: "scan", link: LINK, code: CODE };
const fire = async (ev: SignalLinkEvent) => { await React.act(async () => { emit("persistent:signal-link", ev); }); };
const press = async (root: HTMLElement, label: string) => {
  const b = [...root.querySelectorAll("button")].find((x) => x.textContent === label);
  assert.ok(b, `no ${label} button`);
  await React.act(async () => { b!.click(); });
};

test("an event moves the link's state, ignores another agent's, and the end clears the code", () => {
  let v = onLinkEvent(IDLE, { agent: "assistant", phase: "preparing", message: "Checking…" }, "assistant");
  assert.deepEqual(v, { phase: "preparing", message: "Checking…" });
  assert.equal(onLinkEvent(v, { ...scan, agent: "coder" }, "assistant"), v);
  v = onLinkEvent(v, scan, "assistant");
  assert.equal(v.phase, "scan");
  assert.equal(onLinkEvent(v, { agent: "assistant", phase: "finishing" }, "assistant").phase, "finishing");
  assert.equal(onLinkEvent(v, { agent: "assistant", phase: "ended" }, "assistant"), IDLE);
  assert.equal(onLinkEvent(IDLE, { agent: "assistant", phase: "scan" }, "assistant"), IDLE, "a code with no link was drawn");
});

test("the code is a path of runs of dark modules inside a quiet border", () => {
  const { d, size } = codePath(["110", "010"], 2);
  assert.equal(size, 2 + 4);
  assert.equal(d, "M2 2h2v1h-2zM3 3h1v1h-1z");
  assert.equal(codeOK(CODE), true);
  assert.equal(codeOK(["101", "010"]), false);
  assert.equal(codeOK(CODE.map((r) => r.slice(1))), false);
  assert.equal(QUIET >= 4, true);
});

test("the words of each ending, and of removing the device", () => {
  assert.match(outcomeWords({ outcome: "timeout", message: "" }), /in time/);
  assert.match(outcomeWords({ outcome: "cancelled", message: "" }), /cancelled/);
  assert.equal(outcomeWords({ outcome: "linked", message: "Linked." }), "Linked.");
  assert.match(removeWords({ title: "Signal", kind: "signal" }, "x"), /container engine.*Linked devices/);
  assert.equal(addTitle({ title: "Signal", added: true, fields: "link" }), "Signal: link a device again");
});

test("the code has a text alternative with no link in it, and the link is text to copy", async () => {
  const m = await mount();
  await press(m.el, "Link a device");
  assert.deepEqual(m.calls.link, [["assistant", "Agentry"]]);
  await fire(scan);
  const svg = m.el.querySelector("svg")!;
  assert.equal(svg.getAttribute("role"), "img");
  assert.match(svg.getAttribute("aria-label") ?? "", /QR code/);
  assert.ok(!(svg.getAttribute("aria-label") ?? "").includes("sgnl"));
  assert.ok(svg.querySelector("path")?.getAttribute("d"));
  const box = m.el.querySelector("textarea")!;
  assert.equal(box.value, LINK);
  assert.equal(box.readOnly, true);
  assert.ok(box.closest(".field")?.querySelector("label"), "the link's text box has no label");
  const said = m.el.querySelector("[data-signal-said]")!;
  assert.equal(said.getAttribute("role"), "status");
  assert.ok(said.textContent!.length > 0 && !said.textContent!.includes("sgnl"), "the live region carries the link");
  await m.finish({ outcome: "cancelled", message: "The link was cancelled. Nothing was linked." });
});

test("every ending takes the code and the link out of the window", async () => {
  for (const outcome of [
    { outcome: "cancelled", message: "The link was cancelled. Nothing was linked." },
    { outcome: "timeout", message: "No one scanned the code in time. Nothing was linked: start again for a new code." },
    { outcome: "linked", message: "Linked Agentry to +15551230000.", agent: {} },
  ]) {
    const m = await mount();
    await press(m.el, "Link a device");
    await fire(scan);
    assert.ok(m.el.querySelector("svg"));
    await m.finish(outcome);
    assert.equal(m.el.querySelector("svg"), null, `${outcome.outcome}: the code is still drawn`);
    assert.equal(m.el.querySelector("textarea"), null);
    assert.ok(!m.el.innerHTML.includes("DUMMY") && !m.el.innerHTML.includes("sgnl://"), `${outcome.outcome}: the link is in the page`);
    assert.equal(m.done(), outcome.outcome === "linked" ? 1 : 0);
    await React.act(async () => root?.unmount());
    root = null;
    m.el.remove();
  }
});

test("a failure takes the code out too, and an end event does the same", async () => {
  const m = await mount();
  await press(m.el, "Link a device");
  await fire(scan);
  await fire({ agent: "assistant", phase: "ended" });
  assert.equal(m.el.querySelector("svg"), null);
  assert.ok(!m.el.innerHTML.includes("DUMMY"));
  await m.finish({ outcome: "cancelled", message: "" });
});

test("Cancel stops the link in Go, and leaving the panel does too", async () => {
  const m = await mount();
  await press(m.el, "Link a device");
  await fire(scan);
  await press(m.el, "Cancel the link");
  assert.equal(m.calls.cancel, 1);
  await React.act(async () => root?.unmount());
  root = null;
  assert.equal(m.calls.cancel, 2, "leaving the panel left the link running");
  m.el.remove();
});

test("Copy link says it copied, without showing the link a second time", async () => {
  const m = await mount();
  await press(m.el, "Link a device");
  await fire(scan);
  await press(m.el, "Copy link");
  const status = [...m.el.querySelectorAll("[role=status]")].find((n) => /copied/.test(n.textContent ?? ""));
  assert.ok(status, "copying was not said");
  assert.ok(!status!.textContent!.includes("sgnl"));
  await m.finish({ outcome: "cancelled", message: "" });
  assert.ok(![...m.el.querySelectorAll("[role=status]")].some((n) => /copied/.test(n.textContent ?? "")), "the copied note outlived the link");
});
