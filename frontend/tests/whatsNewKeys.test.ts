// What's new answers the keyboard from inside its dialog, which has keys of
// its own: Escape closes the screen, and a click beside the card does not.
import { window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
(globalThis as any).IS_REACT_ACT_ENVIRONMENT = true;

const React = await import("react");
const { createRoot } = await import("react-dom/client");
const { default: WhatsNew } = await import("../src/pages/WhatsNew.tsx");

const data = {
  current: "0.6.21", earlier: 0, releasesUrl: "https://example.com/releases",
  cards: ["0.6.21", "0.6.20"].map((version) => ({ version, highlights: [`What ${version} brings.`] })),
};

test("Escape closes the screen, and a click beside the card leaves it", async () => {
  let closed = 0;
  const el = window.document.body.appendChild(window.document.createElement("div"));
  const root = createRoot(el as unknown as HTMLElement);
  await React.act(async () => root.render(React.createElement(WhatsNew, { data, mode: "start", onClose: () => { closed++; }, onOpenReleases: () => {} })));
  await React.act(async () => { (el.querySelector(".modal-backdrop") as unknown as HTMLElement).click(); });
  assert.equal(closed, 0, "a click beside the card closed it");
  const next = Array.from(el.querySelectorAll("button")).find((b) => b.textContent === "Next");
  assert.ok(next);
  await React.act(async () => { next.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })); });
  assert.equal(closed, 1, "Escape did not close it once");
  await React.act(async () => root.unmount());
});
