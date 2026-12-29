// The Scheduled page and the run setup's When step.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  byDay, defaultWhen, gridRange, hostedGapHeading, hostedReasonWords, mergeFires, monthGrid, nextWholeHour, outcomeLabel, outcomeTone, sameWhen,
  scheduleState, signedOutUnavailable, whenForm, whenProblem, whenSpec, whenUnavailable, zoneChoices,
} from "../src/scheduled.ts";
import { whereRan } from "../src/recentRuns.ts";

const now = new Date(2026, 9, 9, 14, 37); // Friday 9 October 2026, 14:37 local
const ready = { available: true, zone: "Europe/London", signedOut: { available: true }, lingerOn: false };

test("When starts on Now; Schedule a new run starts on Repeat, every day at the next whole hour", () => {
  assert.equal(defaultWhen(now, "Europe/London").choice, "now");
  const w = defaultWhen(now, "Europe/London", "repeat");
  assert.deepEqual([w.choice, w.repeat, w.time, w.zone, w.end, w.signedOut], ["repeat", "daily", "15:00", "Europe/London", "never", false]);
  assert.equal(nextWholeHour(new Date(2026, 9, 9, 23, 5)).getDate(), 10);
  assert.equal(whenSpec(defaultWhen(now, "UTC")), null);
});

test("When's answers become what Go takes", () => {
  const base = defaultWhen(now, "Europe/London", "repeat");
  assert.deepEqual(whenSpec({ ...base, choice: "later", date: "2026-10-20", time: "08:00" }), { kind: "once", date: "2026-10-20", time: "08:00", zone: "Europe/London" });
  assert.deepEqual(whenSpec(base), { kind: "daily", time: "15:00", zone: "Europe/London", end: "never" });
  assert.deepEqual(whenSpec({ ...base, repeat: "weekly", days: ["thu", "tue"], end: "after", times: 4 }),
    { kind: "weekly", time: "15:00", zone: "Europe/London", end: "after", days: ["tue", "thu"], times: 4 });
  assert.deepEqual(whenSpec({ ...base, repeat: "monthly", monthDay: 31, end: "on", until: "2027-01-31" }),
    { kind: "monthly", time: "15:00", zone: "Europe/London", end: "on", monthDay: 31, until: "2027-01-31" });
});

test("a When that cannot be scheduled says what is missing", () => {
  const base = defaultWhen(now, "UTC", "repeat");
  assert.equal(whenProblem(defaultWhen(now, "UTC")), null);
  assert.equal(whenProblem(base), null);
  assert.equal(whenProblem({ ...base, time: "" }), "Choose a time.");
  assert.equal(whenProblem({ ...base, choice: "later", date: "" }), "Choose a day.");
  assert.equal(whenProblem({ ...base, repeat: "weekly", days: [] }), "Choose at least one day of the week.");
  assert.equal(whenProblem({ ...base, repeat: "monthly", monthDay: 0 }), "Choose a day of the month, 1 to 31.");
  assert.equal(whenProblem({ ...base, end: "on", until: "" }), "Choose the last day it runs.");
  assert.equal(whenProblem({ ...base, end: "after", times: 0 }), "Choose how many runs, one or more.");
  assert.equal(whenProblem({ ...base, zone: "" }), "Choose a time zone.");
});

test("When is offered only for an autonomous run on this computer of a registry release, with the command installed", () => {
  const s = { modes: ["autonomous"], mode: "autonomous", inAgentry: false, local: false, availability: ready };
  assert.equal(whenUnavailable(s), null);
  assert.match(whenUnavailable({ ...s, modes: ["interactive"] })!, /^Needs you there to answer/);
  assert.match(whenUnavailable({ ...s, modes: ["autonomous", "interactive"], mode: "interactive" })!, /runs autonomous/);
  assert.match(whenUnavailable({ ...s, inAgentry: true })!, /does not schedule runs In Agentry/);
  assert.match(whenUnavailable({ ...s, local: true })!, /agentry schedule add --local/);
  assert.match(whenUnavailable({ ...s, availability: null })!, /^Checking/);
  assert.equal(whenUnavailable({ ...s, availability: { ...ready, available: false, reason: "the agentry command was not found" } }), "the agentry command was not found");
});

test("In Agentry, When follows the registry's offer and the plan, and never a session", () => {
  const s = { modes: ["autonomous"], mode: "hosted", inAgentry: true, local: false, availability: null };
  const pro = { available: true };
  assert.equal(whenUnavailable({ ...s, hostedOffer: pro }), null);
  // This computer's command is no part of a schedule In Agentry.
  assert.equal(whenUnavailable({ ...s, hostedOffer: pro, availability: { available: false, reason: "no agentry command" } }), null);
  assert.match(whenUnavailable({ ...s, hostedOffer: null })!, /does not schedule runs In Agentry/);
  assert.equal(whenUnavailable({ ...s, hostedOffer: { available: false, reason: "Scheduling runs In Agentry is part of Pro, Business and Enterprise.", remedy: "Or upgrade to Pro." } }),
    "Scheduling runs In Agentry is part of Pro, Business and Enterprise. Or upgrade to Pro.");
  assert.match(whenUnavailable({ ...s, mode: "hosted-session", session: true, hostedOffer: pro })!, /needs you there/);
  assert.match(whenUnavailable({ ...s, modes: ["interactive"], hostedOffer: pro })!, /^Needs you there to answer/);
});

test("the signed-out box says why it is off", () => {
  assert.equal(signedOutUnavailable(ready), null);
  assert.equal(signedOutUnavailable({ signedOut: { available: false, reason: "--signed-out is not available on windows: Docker Desktop stops when you sign out" } }),
    "Docker Desktop stops when you sign out.");
  assert.equal(signedOutUnavailable({ signedOut: { available: false, reason: "running while signed out needs Docker Engine: Docker Desktop stops when you sign out" } }),
    "Needs Docker Engine: Docker Desktop stops when you sign out.");
  assert.match(signedOutUnavailable({ signedOut: { available: false, reason: "running while signed out needs systemd 256 or later" } })!, /systemd 256/);
  assert.match(signedOutUnavailable(null)!, /^Checking/);
});

test("a stored repeat opens in Edit as it was", () => {
  const f = whenForm({ kind: "weekly", time: "22:00", days: ["tue"], end: "after", times: 3, zone: "America/New_York" }, true, now, "UTC");
  assert.deepEqual([f.choice, f.repeat, f.days, f.time, f.end, f.times, f.zone, f.signedOut], ["repeat", "weekly", ["tue"], "22:00", "after", 3, "America/New_York", true]);
  const once = whenForm({ kind: "once", date: "2026-10-20", time: "08:00", zone: "UTC" }, false, now, "UTC");
  assert.deepEqual([once.choice, once.date, once.time], ["later", "2026-10-20", "08:00"]);
  assert.deepEqual(whenSpec(f), { kind: "weekly", time: "22:00", zone: "America/New_York", end: "after", days: ["tue"], times: 3 });
});

test("a past occurrence says what happened, and nothing reads as done when nothing ran", () => {
  assert.equal(outcomeLabel({ outcome: "ran" }), "Ran");
  assert.equal(outcomeLabel({ outcome: "ran", manual: true }), "Ran (Run now)");
  assert.equal(outcomeLabel({ outcome: "failed", exitCode: 13, exitClass: "docker" }), "Failed (docker, exit 13)");
  assert.equal(outcomeLabel({ outcome: "failed" }), "Failed");
  assert.match(outcomeLabel({ outcome: "missed" }), /^Missed: the computer was off/);
  assert.equal(outcomeLabel({ outcome: "due" }), "Due");
  assert.deepEqual(["ran", "failed", "missed", "due"].map(outcomeTone), ["ok", "bad", "warn", "due"]);
});

test("an occurrence In Agentry says a run started, never that it is done, and why nothing ran", () => {
  assert.equal(outcomeLabel({ outcome: "ran", hosted: true }), "Run started");
  assert.equal(outcomeLabel({ outcome: "due", hosted: true }), "Due");
  assert.equal(outcomeLabel({ outcome: "pending", hosted: true }), "Starting");
  assert.equal(outcomeLabel({ outcome: "pending", hosted: true, reason: "run-active" }), "Not started yet: a run of yours was still going after an hour of tries");
  assert.equal(outcomeLabel({ outcome: "skipped", hosted: true, reason: "credits" }), "Skipped: there were not enough credits. Nothing ran.");
  assert.equal(outcomeLabel({ outcome: "failed", hosted: true, reason: "secret" }), "Failed: a secret it needs is missing. Nothing ran.");
  // A code this app does not know is shown as it is, never guessed.
  assert.equal(hostedReasonWords("something-new"), "something-new");
  assert.deepEqual(["skipped", "pending"].map(outcomeTone), ["warn", "due"]);
});

test("the calendars of this computer and In Agentry merge by time", () => {
  const a = [{ at: "2026-10-02T09:00:00Z", n: "here" }, { at: "2026-10-04T09:00:00Z", n: "here" }];
  const b = [{ at: "2026-10-03T08:00:00Z", n: "there" }];
  assert.deepEqual(mergeFires(a, b).map((r) => r.at), ["2026-10-02T09:00:00Z", "2026-10-03T08:00:00Z", "2026-10-04T09:00:00Z"]);
  assert.deepEqual(mergeFires(a, b, true).map((r) => r.n), ["here", "there", "here"]);
});

test("a schedule held by managed settings says why, and says it before Paused", () => {
  const why = "Unsafe Mode is forbidden by acme's managed settings (run.unsafeMode)";
  assert.equal(scheduleState({ held: why }), `Held: ${why}. Its consents were given in Unsafe Mode, so it does not run until they stop forbidding it`);
  assert.match(scheduleState({ held: why, paused: true }), /^Held: /);
  assert.equal(scheduleState({ held: why, ended: true }), "Ended");
  assert.equal(scheduleState({ held: "" }), "Runs while you are signed in");
});

test("a schedule In Agentry says who paused it, and the gaps have headings", () => {
  assert.match(scheduleState({ hosted: true }), /^Runs In Agentry/);
  assert.equal(scheduleState({ hosted: true, paused: true, pausedReason: "owner" }), "Paused");
  assert.match(scheduleState({ hosted: true, paused: true, pausedReason: "refusals" }), /three refused runs/);
  assert.match(scheduleState({ hosted: true, paused: true, pausedReason: "entitlement" }), /plan no longer/);
  assert.equal(scheduleState({ hosted: true, ended: true }), "Ended");
  assert.match(hostedGapHeading("schedule-tier"), /not part of this plan/);
  assert.match(hostedGapHeading("secret-not-kept"), /secrets your account keeps/);
  assert.equal(hostedGapHeading("anything-else"), "Agentry did not make the schedule.");
});

test("the month grid starts on Monday and covers whole weeks", () => {
  const weeks = monthGrid(2026, 9, now); // October 2026: the 1st is a Thursday
  assert.equal(weeks[0][0].date, "2026-09-28");
  assert.equal(weeks[0][3].date, "2026-10-01");
  assert.equal(weeks[0][3].inMonth, true);
  assert.equal(weeks[0][0].inMonth, false);
  assert.equal(weeks.length, 5);
  assert.equal(weeks[weeks.length - 1][6].date, "2026-11-01");
  assert.ok(weeks.flat().some((d) => d.today && d.date === "2026-10-09"));
  const r = gridRange(weeks);
  assert.ok(new Date(r.from) <= new Date(2026, 8, 28) && new Date(r.to) > new Date(2026, 10, 1));
});

test("fires fall on their local day", () => {
  const at = new Date(2026, 9, 9, 9, 0).toISOString();
  const m = byDay([{ scheduleId: "a", name: "digest", ref: "acme/digest@1.0.0", at, outcome: "ran" }, { scheduleId: "a", name: "digest", ref: "", at: "nonsense", outcome: "ran" }]);
  assert.equal(m.get("2026-10-09")?.length, 1);
  assert.equal(m.size, 1);
});

test("a schedule's state, and a run it fired marked Scheduled", () => {
  assert.equal(scheduleState({ paused: true }), "Paused");
  assert.equal(scheduleState({ ended: true, paused: true }), "Ended");
  assert.match(scheduleState({ signedOut: true }), /^Keys not sealed/);
  assert.equal(scheduleState({ signedOut: true, keysSealed: true }), "Runs while you are signed out too");
  assert.equal(scheduleState({}), "Runs while you are signed in");
  assert.equal(whereRan({ where: "here", scheduled: true }), "Scheduled, on this computer");
  assert.equal(whereRan({ where: "here" }), "On this computer");
});

test("this computer's zone is offered first", () => {
  assert.deepEqual(zoneChoices("Europe/London", ["America/New_York", "Europe/London"]), ["Europe/London", "America/New_York"]);
  assert.deepEqual(zoneChoices("", ["UTC"]), ["UTC"]);
});

test("Edit sends When only when it changed, since a changed repeat starts afresh", () => {
  const stored = { kind: "weekly", time: "22:00", days: ["tue", "thu"], end: "after", times: 3, zone: "Europe/London" };
  const f = whenForm(stored, false, now, "UTC");
  assert.equal(sameWhen(whenSpec(f), stored), true);
  assert.equal(sameWhen(whenSpec({ ...f, days: ["thu", "tue"] }), stored), true);
  assert.equal(sameWhen(whenSpec({ ...f, time: "21:00" }), stored), false);
  assert.equal(sameWhen(whenSpec({ ...f, times: 4 }), stored), false);
  const daily = { kind: "daily", time: "09:00", zone: "UTC", end: "never" };
  assert.equal(sameWhen(whenSpec(whenForm(daily, false, now, "UTC")), daily), true);
  assert.equal(sameWhen(null, daily), false);
});

// Home's Scheduled card.
import { asSentence, collectedFolderLine, offersOutputFolder, offersSignedOut, schedulePlaceLine, scheduledCardStatus } from "../src/scheduled.ts";

test("the Scheduled card's line counts the schedules, or says why there is none to count", () => {
  assert.equal(scheduledCardStatus(null, null), "Reading the schedules…");
  assert.equal(scheduledCardStatus(null, "boom"), "The schedules could not be read.");
  assert.equal(scheduledCardStatus({ schedules: 0 }, null), "Nothing is scheduled on this computer yet.");
  assert.equal(scheduledCardStatus({ schedules: 1 }, null), "1 schedule on this computer.");
  assert.equal(scheduledCardStatus({ schedules: 3 }, null), "3 schedules on this computer.");
  assert.equal(scheduledCardStatus({ schedules: 0, hostedSchedules: 0 }, null), "Nothing is scheduled on this computer yet.");
  assert.equal(scheduledCardStatus({ schedules: 0, hostedSchedules: 1 }, null), "1 schedule In Agentry.");
  assert.equal(scheduledCardStatus({ schedules: 2, hostedSchedules: 3 }, null), "2 schedules on this computer, 3 In Agentry.");
});

test("Go's reason reads as a sentence on the card", () => {
  assert.equal(asSentence("scheduling a run on this computer needs the agentry command, which was not found"),
    "Scheduling a run on this computer needs the agentry command, which was not found.");
  assert.equal(asSentence("Already a sentence."), "Already a sentence.");
  assert.equal(asSentence(" "), "");
});

test("the signed-out choice is offered for a schedule on this computer and never for one on a runhost", () => {
  assert.equal(offersSignedOut(null), true);
  assert.equal(offersSignedOut(""), true);
  assert.equal(offersSignedOut("lab"), false);
  const there = schedulePlaceLine("lab", true);
  assert.match(there, /^A schedule on lab runs this exact version, autonomous, on that server with nobody present/);
  assert.doesNotMatch(there, /signed in,|while you are signed in|output folder below/);
  assert.match(schedulePlaceLine(null, false), /on this computer, while you are signed in; it never wakes the computer/);
  assert.match(schedulePlaceLine(null, true), /on this computer, whether or not you are signed in;/);
});

test("a schedule on a runhost asks for no output folder and says where its runs are collected", () => {
  assert.equal(offersOutputFolder(null), true);
  assert.equal(offersOutputFolder(""), true);
  assert.equal(offersOutputFolder("lab"), false);
  assert.equal(collectedFolderLine("lab", "/home/me/agentry-runs"),
    "Each run collected from lab gets its own folder in /home/me/agentry-runs, the Output folder in Settings → Runs.");
  assert.equal(collectedFolderLine("lab", ""),
    "Each run collected from lab gets its own folder in ~/Downloads/agentry-out. Settings → Runs → Output folder sets another.");
});
