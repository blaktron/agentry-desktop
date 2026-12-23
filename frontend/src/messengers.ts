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
  /** Google Chat over Pub/Sub: the subscription's full name. */
  subscription: string;
};

export const emptyDraft = (kind: string): MessengerDraft => ({ kind, token: "", appToken: "", botToken: "", homeserver: "", user: "", password: "", signIn: true, subscription: "" });

/** A Pub/Sub subscription's full name, as the CLI takes it. */
export const SUBSCRIPTION = /^projects\/[a-z][a-z0-9.:-]{4,60}[a-z0-9]\/subscriptions\/[A-Za-z][A-Za-z0-9._~+%-]{2,254}$/;

/** subscriptionOK says the text names a subscription: projects/<project>/subscriptions/<name>. */
export const subscriptionOK = (s: string): boolean => SUBSCRIPTION.test(s.trim());

/** messengerFormOK says the draft holds every field its kind asks for, in a
 *  shape worth sending: the service is asked about the rest. */
export function messengerFormOK(fields: string, d: MessengerDraft): boolean {
  switch (fields) {
    // A kind set up from a file has nothing to type but a subscription's name:
    // the file is chosen in the native picker, which Go reads.
    case "relay":
      return true;
    case "pubsub":
      return subscriptionOK(d.subscription);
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
  if (fields === "relay" || fields === "pubsub") {
    // Set up from a file Go reads: nothing of it is in the form.
    return f as unknown as app.PersistentMessengerForm;
  }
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
  if (k.fields === "relay") return k.added ? `${k.title}: choose its document again` : k.title;
  if (k.fields === "pubsub") return k.added ? `${k.title}: choose its key file again` : k.title;
  return k.added ? `${k.title}: set its credential again` : k.title;
}

/** What a messenger's remove says it keeps: the account on the service. */
export function removeWords(m: Pick<app.PersistentMessengerView, "title" | "kind"> & { relay?: boolean }, account: string): string {
  if (m.kind === "signal") return SIGNAL_REMOVE_WORDS;
  if (m.relay) return `This removes ${m.title} from the agent and deletes the pairing document and the pairing's token from your system keychain. If your account is paired, your relay is told the pairing is over first. The device stays in your relay's devices list until you take it out and reload the relay.`;
  if (m.kind === "googlechat-pubsub") return `This removes ${m.title} from the agent and its key and subscription from your system keychain. The Chat app and the service account's key are still yours in your Google Cloud project: delete them there if you no longer want them.`;
  return `This removes ${m.title} from the agent and its credential from your system keychain. The ${account} itself is still yours on ${m.title}: delete it there if you no longer want it.`;
}

/** What the pairing code panel says it is, and who made it. */
export function codeSource(m: Pick<app.PersistentMessengerView, "relay">): string {
  return m.relay ? "Your relay made this code." : "";
}

/** The pairing's state as a line, for a messenger that is not paired. */
export function pairingLine(m: Pick<app.PersistentMessengerView, "paired" | "pairing" | "pairingUntil">, now: number): string {
  if (m.paired) return "Paired: your account reaches the agent";
  const left = m.pairing && m.pairingUntil ? codeWords(m.pairingUntil, now) : null;
  return left ? `Waiting for the code, ${left} left` : "Not paired";
}
