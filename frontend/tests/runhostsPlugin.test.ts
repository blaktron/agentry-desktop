// Plugins → Runhosts: the card on Plugins, the Runhosts page, a runhost's
// own page in sections, and the link to them from Settings → Runs → Where
// to run.
import { renderHarness, report, violations, window } from "./a11y.ts";
import { test } from "node:test";
import assert from "node:assert/strict";

await renderHarness("pages", "", "runhosts=lab&settings=run-defaults");
const doc = window.document;
const text = (el: Element | null | undefined) => (el?.textContent ?? "").replace(/\s+/g, " ").trim();
const settle = async (f?: () => void) => {
  f?.();
  for (let i = 0; i < 20; i++) await new Promise((r) => setTimeout(r, 0));
};

test("Plugins has a Runhosts card that says how many runhosts this computer has", () => {
  const card = doc.querySelector('[data-preview="plugins"] [data-plugin="runhosts"]');
  assert.ok(card, "no Runhosts card");
  assert.equal(text(card.querySelector("button.settings-card-link")), "Runhosts");
  assert.equal(text(card.querySelector('[role="status"]')), "1 runhost.");
  (card.querySelector("button.settings-card-link") as HTMLButtonElement).click();
  assert.equal(doc.body.dataset.open, "runhosts");
});

test("the sidebar lists Runhosts under Plugins, lit on the Runhosts page and on a runhost's own page", () => {
  const onList = doc.querySelector('[data-preview="runhosts"] nav [data-nav="runhosts"]');
  assert.equal(onList?.getAttribute("aria-current"), "page");
  const onOne = doc.querySelector('[data-preview="runhost"] nav [data-nav="runhosts"]');
  assert.ok(onOne?.classList.contains("active"), "Runhosts is not lit on a runhost's page");
  assert.equal(onOne?.getAttribute("aria-current"), null);
  assert.equal(doc.querySelector('[data-preview="plugins"] nav [data-nav="runhosts"]')?.textContent, "Runhosts");
});

test("the Runhosts page lists this computer's runhosts, with Set up a runhost and Pair", () => {
  const page = doc.querySelector('[data-preview="runhosts"] [data-page="runhosts"]');
  assert.ok(page, "no Runhosts page");
  assert.equal(text(page.querySelector("h1")), "Runhosts");
  const lab = page.querySelector('[data-runhost="lab"]');
  assert.ok(lab, "lab is not listed");
  assert.match(text(lab), /203\.0\.113\.20:2222 · Debian 13 · CLI 0\.7\.78/);
  assert.equal(text(lab.querySelector('[role="status"]')), "Reached over this computer's key; 1 running; 2 waiting to be collected.");
  assert.equal(text(page.querySelector("[data-runhost-new]")), "Set up a runhost");
  assert.equal(text(page.querySelector("[data-runhost-pair-new]")), "Pair with a runhost set up on another computer");
  (lab.querySelector("button.settings-card-link") as HTMLButtonElement).click();
  assert.equal(doc.body.dataset.open, "runhost:lab");
});

test("Set up a runhost and Pair open the server form on the page", async () => {
  const page = doc.querySelector('[data-preview="runhosts"] [data-page="runhosts"]')!;
  await settle(() => (page.querySelector("[data-runhost-pair-new]") as HTMLButtonElement).click());
  assert.equal(text(page.querySelector("h2")), "Pair with a runhost");
  assert.ok(page.querySelector("[data-runhost-form] [data-runhost-pair]"), "no Pair this computer button");
  await settle(() => [...page.querySelectorAll("button")].find((b) => text(b) === "Close")!.click());
  await settle(() => (page.querySelector("[data-runhost-new]") as HTMLButtonElement).click());
  assert.equal(text(page.querySelector("h2")), "Set up a runhost");
  assert.ok(page.querySelector("[data-runhost-form] [data-runhost-add]"), "no Set it up button");
  await settle(() => [...page.querySelectorAll("button")].find((b) => text(b) === "Close")!.click());
  assert.equal(page.querySelector("[data-runhost-form]"), null);
});

test("a runhost's page has a section for its state, where runs go, its sign-ins and credits, Unsafe Mode, its schedules, its agents, and unpairing and removing it", () => {
  const page = doc.querySelector('[data-preview="runhost"] [data-page="runhost"]');
  assert.ok(page, "no page for lab");
  assert.equal(text(page.querySelector("h1")), "lab");
  assert.deepEqual([...page.querySelectorAll("section > h2")].map(text),
    ["Overview", "Where runs go", "Model sign-ins and credits", "Unsafe Mode", "Schedules", "Persistent agents", "Unpair and remove"]);
  const part = (id: string) => page.querySelector(`#runhost-part-${id}`)!;
  assert.match(text(part("overview")), /Host key SHA256:.* Owned by chris\./);
  assert.match(text(part("overview")), /Linked to this computer/);
  assert.match(text(part("overview")), /Reached over this computer's key; 1 running; 2 waiting to be collected\./);
  assert.match(text(part("overview")), /Updated from CLI 0\.7\.77 to 0\.7\.78\./);
  assert.ok(part("models").querySelector('[data-runhost-signins="lab"]'));
  assert.match(text(part("models")), /signed in as chris@example\.com/);
  assert.ok(part("models").querySelector('[data-runhost-credits="lab"]'));
  assert.equal(part("unsafe").querySelector("[data-runhost-unsafe]")?.getAttribute("data-runhost-unsafe"), "off");
  assert.match(text(part("schedules")), /weekly-report acme\/report@1\.2\.0/);
  assert.match(text(part("agents")), /Assistant running/);
  assert.ok(part("leave").querySelector("[data-runhost-unpair]"));
  assert.ok(part("leave").querySelector("[data-runhost-remove]"));
  assert.equal(text(page.querySelector(".settings-back button")), "← Runhosts");
});

test("no two buttons on a runhost's page are said the same", () => {
  const page = doc.querySelector('[data-preview="runhost"] [data-page="runhost"]')!;
  const names = [...page.querySelectorAll("button")].map(text);
  assert.deepEqual(names.filter((n, i) => names.indexOf(n) !== i), []);
  for (const want of ["Sign in: Your ChatGPT plan", "Sign out: Your Claude subscription", "Revoke the credits token", "Turn it on: Unsafe Mode",
    "Remove the schedule weekly-report", "Talk to Assistant", "Stop Assistant", "Unpair this computer from lab", "Remove lab"]) {
    assert.ok(names.includes(want), `no button is said "${want}": ${names.join(" | ")}`);
  }
});

test("Run here by default is on the runhost's page and says so once it is", async () => {
  const part = doc.querySelector('[data-preview="runhost"] #runhost-part-default')!;
  assert.equal(part.querySelector("[data-runhost-default]")?.getAttribute("data-runhost-default"), "no");
  await settle(() => [...part.querySelectorAll("button")].find((b) => text(b) === "Run here by default")!.click());
  assert.equal(part.querySelector("[data-runhost-default]")?.getAttribute("data-runhost-default"), "yes");
  assert.match(text(part.querySelector("[data-runhost-default]")), /^Runs go to lab unless a run's setup says otherwise\./);
});

test("Remove asks for the server's admin sign-in in its own section, and Unpair goes back to the Runhosts page", async () => {
  const part = doc.querySelector('[data-preview="runhost"] #runhost-part-leave')!;
  await settle(() => (part.querySelector("[data-runhost-remove]") as HTMLButtonElement).click());
  assert.match(text(part), /Removing lab takes Agentry off 203\.0\.113\.20 with its admin sign-in\./);
  assert.ok(part.querySelector('input[aria-label="Admin account"]'));
  // What is typed for one action is gone when the form is closed.
  const account = part.querySelector<HTMLInputElement>('input[aria-label="Admin account"]')!;
  await settle(() => {
    Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")!.set!.call(account, "root");
    account.dispatchEvent(new window.Event("input", { bubbles: true }));
  });
  assert.equal(part.querySelector<HTMLInputElement>('input[aria-label="Admin account"]')?.value, "root");
  await settle(() => [...part.querySelectorAll("button")].find((b) => text(b) === "Cancel")!.click());
  assert.equal(part.querySelector('input[aria-label="Admin account"]'), null);
  await settle(() => (part.querySelector("[data-runhost-remove]") as HTMLButtonElement).click());
  assert.equal(part.querySelector<HTMLInputElement>('input[aria-label="Admin account"]')?.value, "");
  await settle(() => [...part.querySelectorAll("button")].find((b) => text(b) === "Cancel")!.click());
  delete doc.body.dataset.open;
  await settle(() => (part.querySelector("[data-runhost-unpair]") as HTMLButtonElement).click());
  assert.equal(doc.body.dataset.runhost, "unpaired");
  assert.equal(doc.body.dataset.open, "runhosts");
});

test("Settings → Runs has no Runhosts part, and Where to run links to Plugins → Runhosts", () => {
  const runs = doc.querySelector('[data-preview="settings"] [data-settings-section="run-defaults"]');
  assert.ok(runs, "Settings → Runs is not open");
  assert.equal(runs.querySelector("#settings-part-runhosts"), null);
  assert.ok(![...runs.querySelectorAll("h2")].some((h) => text(h) === "Runhosts"));
  const where = runs.querySelector("#settings-part-where");
  assert.ok(where, "no Where to run part");
  assert.match(text(where.querySelector("[data-where-runhosts]")), /Your runhosts are in Plugins → Runhosts\.$/);
  delete doc.body.dataset.open;
  (where.querySelector("[data-open-runhosts]") as HTMLButtonElement).click();
  assert.equal(doc.body.dataset.open, "runhosts");
});

test("the Runhosts page and a runhost's page have no accessibility violations axe can find", async () => {
  for (const name of ["runhosts", "runhost"]) {
    const preview = doc.querySelector(`[data-preview="${name}"]`);
    assert.ok(preview, name);
    const vs = await violations(preview);
    assert.equal(vs.length, 0, `${name}: ${report(vs)}`);
  }
});
