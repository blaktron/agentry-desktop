// Linking Signal from the Messengers card as logic: what the window holds of a
// link while it runs, the code as a drawing, and the words of each ending.
// Pure, so the component and its tests share it.
//
// The link is a secret while it is valid: whoever scans it gets the linked
// device. It exists in the state below only between the event that carries it
// and the link's end (success, failure, timeout, cancel or close), and is
// never put in a log, a file or an error.
import type * as app from "../bindings/github.com/blaktron/agentry-desktop/internal/app/models";

/** The event Go sends the link's state in. */
export const SIGNAL_LINK_EVENT = "persistent:signal-link";

/** What an event carries. Link and code are in the scan phase's alone. */
export type SignalLinkEvent = {
  agent: string;
  phase: "preparing" | "scan" | "finishing" | "ended";
  message?: string;
  link?: string;
  code?: string[];
};

/** What the window shows of a link under way; none when it is idle. */
export type LinkView =
  | { phase: "idle" }
  | { phase: "preparing" | "finishing"; message: string }
  | { phase: "scan"; message: string; link: string; code: string[] };

export const IDLE: LinkView = { phase: "idle" };

/** The state an event moves a link to, for the agent whose card shows it.
 *  The end clears everything, the code and the link with it; another
 *  agent's event changes nothing. */
export function onLinkEvent(view: LinkView, ev: SignalLinkEvent, agent: string): LinkView {
  if (ev.agent !== agent) return view;
  switch (ev.phase) {
    case "preparing":
    case "finishing":
      return { phase: ev.phase, message: ev.message ?? "" };
    case "scan":
      if (!ev.link) return view;
      return { phase: "scan", message: ev.message ?? "", link: ev.link, code: ev.code ?? [] };
    default:
      return IDLE;
  }
}

/** The quiet border around the code, in modules: a scanner needs it. */
export const QUIET = 4;

/** The code as an SVG path, one run of dark modules to a row, and the side of
 *  its square with the quiet border. */
export function codePath(rows: string[], quiet = QUIET): { d: string; size: number } {
  const size = rows.length + 2 * quiet;
  const parts: string[] = [];
  rows.forEach((row, y) => {
    for (let x = 0; x < row.length; ) {
      if (row[x] !== "1") {
        x++;
        continue;
      }
      let end = x;
      while (end < row.length && row[end] === "1") end++;
      parts.push(`M${x + quiet} ${y + quiet}h${end - x}v1h-${end - x}z`);
      x = end;
    }
  });
  return { d: parts.join(""), size };
}

/** The code is drawn only when it is square and is of modules. */
export function codeOK(rows: string[]): boolean {
  return rows.length >= 21 && rows.every((r) => r.length === rows.length && /^[01]+$/.test(r));
}

/** What the window says while the link is in each phase. */
export function phaseWords(v: LinkView): string {
  switch (v.phase) {
    case "preparing":
      return v.message || "Getting ready…";
    case "scan":
      return "The code is ready. On the phone signed in to the agent's Signal account, open Signal, then Settings, Linked devices, Link new device, and scan it. It works for five minutes.";
    case "finishing":
      return v.message || "The phone approved. Saving the account…";
    default:
      return "";
  }
}

/** How a link that did not fail ended, in words, when Go's own are empty. */
export function outcomeWords(r: Pick<app.SignalLinkResult, "outcome" | "message">): string {
  if (r.message) return r.message;
  switch (r.outcome) {
    case "linked":
      return "Signal is linked.";
    case "timeout":
      return "No one scanned the code in time. Nothing was linked.";
    default:
      return "The link was cancelled. Nothing was linked.";
  }
}

/** What removing a Signal messenger says: the account and the device's keys. */
export const SIGNAL_REMOVE_WORDS =
  "This removes Signal from the agent, the device's keys from this computer's container engine, and the account from your system keychain. The device stays in Signal's list of linked devices until you remove it there: on the phone signed in to the agent's account, open Settings, then Linked devices.";
