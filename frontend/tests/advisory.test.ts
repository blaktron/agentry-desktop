import { test } from "node:test";
import assert from "node:assert/strict";
import { advisoryWords, serverCheck } from "../src/advisory.ts";
import { REMOTE_CHECK } from "../src/remoteServers.ts";

test("an advisory the gate rates as it reads names its own word and score", () => {
  assert.equal(advisoryWords({ severity: "high", rating: "high", cvssScore: 8.7 }), "high (CVSS 8.7)");
  assert.equal(advisoryWords({ severity: "critical", rating: "critical" }), "critical");
});

test("a High the gate rates medium reads as both", () => {
  assert.equal(advisoryWords({ severity: "high", rating: "medium", cvssScore: 7.1 }), "high (CVSS 7.1), which the gate rates medium");
});

test("a registry that serves no rating shows the advisory's own word", () => {
  assert.equal(advisoryWords({ severity: "high" }), "high");
});

// The registry's check of a declared server, in words: never the status word
// on the wire, whatever it is.
const at = "2026-09-25T11:13:42Z";
const ghsa = { id: "GHSA-1111-2222-3333", severity: "high", rating: "high", cvssScore: 8.7 };
const cve = { id: "CVE-2026-1", severity: "low", rating: "low" };

test("no advisory reads as none known at a date", () => {
  for (const status of ["not_affected", "safe"]) {
    assert.deepEqual(serverCheck({ status, advisories: [], checkedAt: at }), { tone: "muted", text: "No known advisories as of 2026-09-25 11:13 UTC." }, status);
    assert.equal(serverCheck({ status }).text, "No known advisories.", status);
  }
});

test("known advisories are counted and named, high only when a run refuses them", () => {
  assert.deepEqual(serverCheck({ status: "vulnerable", advisories: [ghsa, cve], checkedAt: at, refuses: true }), {
    tone: "high",
    text: "2 known advisories: GHSA-1111-2222-3333 high (CVSS 8.7), CVE-2026-1 low. A run of a release that declares it is refused, except in Unsafe Mode with your consent.",
  });
  assert.deepEqual(serverCheck({ status: "vulnerable", advisories: [cve], refuses: false }), { tone: "muted", text: "1 known advisory: CVE-2026-1 low." });
});

test("a page that lists the advisories itself gets the count alone", () => {
  assert.equal(serverCheck({ status: "vulnerable", advisories: [ghsa, cve], checkedAt: at, refuses: true }, true).text, "2 known advisories as of 2026-09-25 11:13 UTC.");
  assert.equal(serverCheck({ status: "error", advisories: [ghsa], checkedAt: at }, true).text,
    "The registry's last check of this version failed; it last knew 1 advisory. It tries again on its next sweep.");
});

test("a record that names no advisory says there are some", () => {
  assert.equal(serverCheck({ status: "vulnerable", checkedAt: at }).text, "Known advisories as of 2026-09-25 11:13 UTC.");
});

test("a failed check, none yet and no answer each say so, with the reason where one came", () => {
  assert.equal(serverCheck({ status: "error" }).text, "The registry's last check of this version failed; it tries again on its next sweep.");
  assert.equal(serverCheck({ status: "error", error: "OSV answered 503" }).text, "The registry's last check of this version failed (OSV answered 503); it tries again on its next sweep.");
  assert.equal(serverCheck({ status: "error", advisories: [ghsa] }).text,
    "The registry's last check of this version failed; it last knew 1 advisory: GHSA-1111-2222-3333 high (CVSS 8.7). It tries again on its next sweep.");
  assert.equal(serverCheck({ status: "unknown" }).text, "No check on record yet. The registry checks this version once a submission declares it.");
  assert.equal(serverCheck({ status: "unreachable", error: "registry answered 502" }).text, "The registry did not answer (registry answered 502).");
});

test("a remote server has no package to check", () => {
  assert.equal(serverCheck({ status: "remote" }).text, REMOTE_CHECK);
});

test("a status this app does not know is said to be one, and not shown", () => {
  for (const status of ["trusted", "Safe", "not-affected", "constructor", ""]) {
    for (const listed of [true, false]) {
      const said = serverCheck({ status, advisories: [], checkedAt: at }, listed);
      assert.equal(said.text, "The registry gave an answer this version of Agentry Desktop does not know.", status);
      assert.doesNotMatch(said.text, /no known advisor/i);
    }
  }
});
