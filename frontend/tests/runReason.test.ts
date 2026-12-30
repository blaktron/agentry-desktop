// Why a failed run stopped, in a sentence. That every code and detail of the
// CLI's closed list has one is held by the Go side
// (internal/app/run_reason_test.go), which has the list.
import { test } from "node:test";
import assert from "node:assert/strict";
import { reasonLine } from "../src/runReason.ts";

test("the names are the release's own, each set apart as code", () => {
  assert.equal(reasonLine({ code: "exec-not-provided", names: ["git"] }), "This QuickAgent needs `git`, which runs on this computer do not provide.");
  assert.equal(reasonLine({ code: "exec-not-provided", names: ["git", "jq", "make"] }, "In Agentry"), "This QuickAgent needs `git`, `jq` and `make`, which runs In Agentry do not provide.");
  assert.equal(reasonLine({ code: "secret-missing", names: ["PAGER_TOKEN"] }), "This QuickAgent needs `PAGER_TOKEN`, and the run was given no value for it.");
  assert.equal(reasonLine({ code: "secret-missing", names: ["A_KEY", "B_KEY"] }), "This QuickAgent needs `A_KEY` and `B_KEY`, and the run was given no value for them.");
  assert.equal(reasonLine({ code: "mcp-start-failed", names: ["npm:@acme/tickets"] }), "`npm:@acme/tickets`, an MCP server this QuickAgent declares, could not be started.");
  assert.equal(reasonLine({ code: "mcp-install-failed", names: ["pypi:notes"], detail: "builder" }), "`pypi:notes`, an MCP server this QuickAgent declares, could not be installed: its install ran and failed.");
  assert.equal(reasonLine({ code: "input-refused", names: ["repo"], detail: "source-cap" }), "The input source for `repo` was past its size cap, so the run did not start.");
  assert.equal(reasonLine({ code: "host-refused", names: ["target"], detail: "host-auth" }), "The host given for `target` did not accept the sign-in.");
});

test("a reason that names nothing still reads as a sentence", () => {
  assert.equal(reasonLine({ code: "exec-not-provided" }), "This QuickAgent needs a command, which runs on this computer do not provide.");
  assert.equal(reasonLine({ code: "mcp-not-resolved", names: null }), "An MCP server this QuickAgent declares was not found at its pinned version, or its package registry could not be read, so the run did not start.");
  assert.equal(reasonLine({ code: "input-refused", detail: "source-fetch" }), "An input source could not be fetched, so the run did not start.");
});

test("an application the person chose, and their whole computer, are said in words", () => {
  assert.equal(reasonLine({ code: "desktop-refused", names: ["blender"], detail: "desktop-stopped" }), "The QuickAgent could not use `blender`: you stopped its use of your computer.");
  assert.equal(reasonLine({ code: "desktop-refused", names: ["chosen"], detail: "desktop-declined" }), "The QuickAgent could not use the application you chose: you declined what it asked to do.");
  assert.equal(reasonLine({ code: "desktop-refused", names: ["computer"], detail: "hosted" }), "The QuickAgent could not use your screen, mouse and keyboard: a run In Agentry never reaches your computer.");
});

test("a refused reply names the area only where the provider did", () => {
  assert.equal(reasonLine({ code: "model-refused" }), "The model declined to answer, or its provider withheld the reply.");
  assert.equal(reasonLine({ code: "model-refused", detail: "cyber" }), "The model declined to answer, or its provider withheld the reply, naming computer security.");
});

test("no reason, a code this app does not know, and a step it does not know have no sentence", () => {
  assert.equal(reasonLine(undefined), null);
  assert.equal(reasonLine(null), null);
  assert.equal(reasonLine({ code: "a-later-code", names: ["git"] }), null);
  for (const code of ["mcp-install-failed", "input-refused", "inputs-not-decoded", "runner-blocked", "org-policy", "host-refused", "desktop-refused"]) {
    assert.equal(reasonLine({ code }), null, code);
    assert.equal(reasonLine({ code, detail: "constructor" }), null, code);
  }
});
