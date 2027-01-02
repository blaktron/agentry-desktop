// Home's Runhost card and Get started's runhost rows open the page of the
// runhost runs go to.
import { renderHarness, window } from "./a11y.ts";
import { test } from "node:test";
import assert from "node:assert/strict";

await renderHarness("pages", "#home-start-remote-down");
const doc = window.document;
const text = (el: Element | null | undefined) => (el?.textContent ?? "").replace(/\s+/g, " ").trim();
const home = doc.querySelector('[data-preview="home"]')!;

test("Home's Runhost card opens the page of the runhost it shows", () => {
  const card = home.querySelector('[data-home-card="runhost"]');
  assert.ok(card, "no Runhost card");
  assert.match(text(card), /box does not answer/);
  delete doc.body.dataset.open;
  (card.querySelector("button.build-way-main") as HTMLButtonElement).click();
  assert.equal(doc.body.dataset.open, "runhost:box");
});

test("Get started's row for a runhost that does not answer opens that runhost's page", () => {
  const row = [...home.querySelectorAll('[data-home-card="get-started"] button.home-check-button')].find((b) => text(b) === "Check it");
  assert.ok(row, "no Check it row");
  delete doc.body.dataset.open;
  (row as HTMLButtonElement).click();
  assert.equal(doc.body.dataset.open, "runhost:box");
});
