// The Messengers card as logic: whether an Add form holds what its kind needs,
// how the pairing code's time reads, and the card's actions' words. Pure, so
// the component and its tests share it. Every name, account and state is data
// the service or the runner wrote, drawn as text.
import type * as app from "../bindings/github.com/blaktron/agentry-desktop/internal/app/models";
import { secretValueOK } from "./configCards.ts";
import { SIGNAL_REMOVE_WORDS } from "./signalLink.ts";

/** The form the Add panel holds, by what the kind asks for. */
export type MessengerDraft = {
  kind: string;
  token: string;
  appToken: string;
  botToken: string;
  homeserver: string;
  user: string;
  password: string;
  /** Matrix: sign in with a password (true) or paste an access token. */
  signIn: boolean;
};

export const emptyDraft = (kind: string): MessengerDraft => ({ kind, token: "", appToken: "", botToken: "", homeserver: "", user: "", password: "", signIn: true });

/** messengerFormOK says the draft holds every field its kind asks for, in a
 *  shape worth sending: the service is asked about the rest. */
export function messengerFormOK(fields: string, d: MessengerDraft): boolean {
  switch (fields) {
    case "slack":
      return /^xapp-/.test(d.appToken.trim()) && /^xoxb-/.test(d.botToken.trim()) && secretValueOK(d.appToken.trim()) && secretValueOK(d.botToken.trim());
    case "matrix": {
      if (!/^https:\/\/[^/\s?#]+\/?$/.test(d.homeserver.trim())) return false;
      return d.signIn ? /^@[^:\s]+:\S+$/.test(d.user.trim()) && d.password.length > 0 : secretValueOK(d.token.trim());
    }
    default:
      return secretValueOK(d.token.trim());
  }
}

/** messengerForm is the draft as the form Go takes: only what the kind uses. */
export function messengerForm(fields: string, d: MessengerDraft): app.PersistentMessengerForm {
  const f: Record<string, string> = { kind: d.kind };
  if (fields === "slack") {
    f.appToken = d.appToken.trim();
    f.botToken = d.botToken.trim();
  } else if (fields === "matrix") {
    f.homeserver = d.homeserver.trim();
    if (d.signIn) {
      f.user = d.user.trim();
      f.password = d.password;
    } else {
      f.token = d.token.trim();
    }
  } else {
    f.token = d.token.trim();
  }
  return f as unknown as app.PersistentMessengerForm;
}

/** codeWords is how long a pairing code still has, from now: "9 minutes",
 *  "under a minute", or null once it has ended. */
export function codeWords(until: string, now: number): string | null {
  const ms = Date.parse(until) - now;
  if (!Number.isFinite(ms) || ms <= 0) return null;
  if (ms < 60_000) return "under a minute";
  const m = Math.ceil(ms / 60_000);
  return m === 1 ? "1 minute" : `${m} minutes`;
}

/** The messengers the Add panel offers: every kind, with one the agent
 *  has already marked, since adding it sets its credential again (a linked
 *  device is linked again). */
export function addTitle(k: Pick<app.PersistentMessengerKindView, "title" | "added" | "fields">): string {
  if (k.fields === "link") return k.added ? `${k.title}: link a device again` : k.title;
  return k.added ? `${k.title}: set its credential again` : k.title;
}

/** What a messenger's remove says it keeps: the account on the service. */
export function removeWords(m: Pick<app.PersistentMessengerView, "title" | "kind">, account: string): string {
  if (m.kind === "signal") return SIGNAL_REMOVE_WORDS;
  return `This removes ${m.title} from the agent and its credential from your system keychain. The ${account} itself is still yours on ${m.title}: delete it there if you no longer want it.`;
}

/** The pairing's state as a line, for a messenger that is not paired. */
export function pairingLine(m: Pick<app.PersistentMessengerView, "paired" | "pairing" | "pairingUntil">, now: number): string {
  if (m.paired) return "Paired: your account reaches the agent";
  const left = m.pairing && m.pairingUntil ? codeWords(m.pairingUntil, now) : null;
  return left ? `Waiting for the code, ${left} left` : "Not paired";
}
