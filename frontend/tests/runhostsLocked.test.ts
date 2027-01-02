// Plugins → Runhosts under an organization's lock on where runs may go that
// leaves runhosts out: each page says so, and offers neither a new runhost
// nor a runhost as the default.
import { renderHarness, report, violations, window } from "./a11y.ts";
import { test } from "node:test";
import assert from "node:assert/strict";

await renderHarness("pages", "", "runhosts=locked");
const doc = window.document;
const text = (el: Element | null | undefined) => (el?.textContent ?? "").replace(/\s+/g, " ").trim();

test("the Runhosts page says the lock and offers neither Set up a runhost nor Pair", () => {
  const page = doc.querySelector('[data-preview="runhosts"] [data-page="runhosts"]')!;
  assert.match(text(page), /Where runs may go: this computer and In Agentry\./);
  assert.equal(page.querySelector<HTMLButtonElement>("[data-runhost-new]")?.disabled, true);
  assert.equal(page.querySelector<HTMLButtonElement>("[data-runhost-pair-new]")?.disabled, true);
  // The runhosts already here are still listed and still open.
  assert.ok(page.querySelector('[data-runhost="lab"] button.settings-card-link'));
});

test("a runhost's page says the lock beside Run here by default, which is not offered", () => {
  const part = doc.querySelector('[data-preview="runhost"] #runhost-part-default')!;
  assert.match(text(part), /Where runs may go: this computer and In Agentry\./);
  const button = [...part.querySelectorAll("button")].find((b) => text(b) === "Run here by default");
  assert.ok(button, "no Run here by default button");
  assert.equal(button.disabled, true);
});

test("the locked pages have no accessibility violations axe can find", async () => {
  for (const name of ["runhosts", "runhost"]) {
    const vs = await violations(doc.querySelector(`[data-preview="${name}"]`)!);
    assert.equal(vs.length, 0, `${name}: ${report(vs)}`);
  }
});
