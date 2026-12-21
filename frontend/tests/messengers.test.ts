// The Messengers card as logic: which forms are ready, the form Go takes, the
// code's time and the card's words; and that a messenger's roster entry is
// drawn on its own card, never in a grid.
import { test } from "node:test";
import assert from "node:assert/strict";
import { addTitle, codeWords, emptyDraft, messengerForm, messengerFormOK, pairingLine, removeWords } from "../src/messengers.ts";
import { cardIcon, configGrids } from "../src/configCards.ts";

const tg = "123456:" + "A".repeat(35);

test("a token kind needs a token of a size the CLI takes", () => {
  const d = emptyDraft("telegram");
  assert.equal(messengerFormOK("token", d), false);
  assert.equal(messengerFormOK("token", { ...d, token: "short" }), false);
  assert.equal(messengerFormOK("token", { ...d, token: tg + "\n" + tg }), false);
  assert.equal(messengerFormOK("token", { ...d, token: ` ${tg} ` }), true);
  assert.deepEqual(messengerForm("token", { ...d, token: ` ${tg} `, password: "left over" }), { kind: "telegram", token: tg });
});

test("a Slack app needs both its tokens, each of its own prefix", () => {
  const d = emptyDraft("slack");
  const app = "xapp-1-" + "a".repeat(20);
  const bot = "xoxb-1-2-" + "b".repeat(20);
  assert.equal(messengerFormOK("slack", { ...d, appToken: app }), false);
  assert.equal(messengerFormOK("slack", { ...d, appToken: bot, botToken: app }), false);
  assert.equal(messengerFormOK("slack", { ...d, appToken: app, botToken: bot }), true);
  assert.deepEqual(messengerForm("slack", { ...d, appToken: app, botToken: bot, token: "ignored" }), { kind: "slack", appToken: app, botToken: bot });
});

test("a Matrix account needs a public https homeserver and a password with its user, or a token", () => {
  const d = { ...emptyDraft("matrix"), homeserver: "https://matrix.example.org" };
  assert.equal(messengerFormOK("matrix", d), false);
  assert.equal(messengerFormOK("matrix", { ...d, user: "@agent:example.org", password: "pw" }), true);
  assert.equal(messengerFormOK("matrix", { ...d, user: "agent", password: "pw" }), false);
  assert.equal(messengerFormOK("matrix", { ...d, homeserver: "http://matrix.example.org", user: "@a:b.org", password: "pw" }), false);
  assert.equal(messengerFormOK("matrix", { ...d, homeserver: "https://matrix.example.org/path", user: "@a:b.org", password: "pw" }), false);
  assert.equal(messengerFormOK("matrix", { ...d, signIn: false, token: "syt_" + "a".repeat(20) }), true);
  assert.deepEqual(messengerForm("matrix", { ...d, user: " @agent:example.org ", password: "pw", token: "ignored" }), { kind: "matrix", homeserver: "https://matrix.example.org", user: "@agent:example.org", password: "pw" });
  assert.deepEqual(messengerForm("matrix", { ...d, signIn: false, token: " syt_x " }), { kind: "matrix", homeserver: "https://matrix.example.org", token: "syt_x" });
});

test("the code's time reads in minutes, and ends", () => {
  const now = Date.parse("2026-12-20T10:00:00Z");
  assert.equal(codeWords("2026-12-20T10:10:00Z", now), "10 minutes");
  assert.equal(codeWords("2026-12-20T10:01:00Z", now), "1 minute");
  assert.equal(codeWords("2026-12-20T10:00:30Z", now), "under a minute");
  assert.equal(codeWords("2026-12-20T09:59:59Z", now), null);
  assert.equal(codeWords("", now), null);
});

test("the pairing line follows pairing, the code and the end of the code", () => {
  const now = Date.parse("2026-12-20T10:00:00Z");
  assert.equal(pairingLine({ paired: true, pairing: false, pairingUntil: "" }, now), "Paired: your account reaches the agent");
  assert.equal(pairingLine({ paired: false, pairing: true, pairingUntil: "2026-12-20T10:05:00Z" }, now), "Waiting for the code, 5 minutes left");
  assert.equal(pairingLine({ paired: false, pairing: true, pairingUntil: "2026-12-20T09:00:00Z" }, now), "Not paired");
  assert.equal(pairingLine({ paired: false, pairing: false, pairingUntil: "" }, now), "Not paired");
});

test("the words say what stays on the service and what adding a kept one does", () => {
  assert.equal(addTitle({ title: "Slack", added: false }), "Slack");
  assert.equal(addTitle({ title: "Slack", added: true }), "Slack: set its credential again");
  assert.match(removeWords({ title: "Telegram" }, "bot"), /bot itself is still yours on Telegram/);
});

test("a messenger's entry is on the Messengers card, in no grid, with the chat glyph", () => {
  const entry = { id: "messenger:telegram", kind: "messenger", name: "Telegram: @helper_bot", grantedBy: "you", state: "on", on: true, line: "" };
  const share = { id: "share", kind: "files", name: "Share folder", grantedBy: "built-in", state: "on", on: true, line: "" };
  const agent = { roster: [share, entry], keepsSecrets: true, takesSkills: true, codes: false, mailProviders: [] } as never;
  const ids = configGrids(agent).flatMap((g) => g.entries.map((e) => e.id));
  assert.deepEqual(ids, ["share"]);
  assert.deepEqual(cardIcon(entry as never), { kind: "glyph", key: "chat" });
});
