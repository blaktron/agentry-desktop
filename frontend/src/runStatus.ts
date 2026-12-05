// What a run under way is doing, as one line: the step of its checklist in
// progress, the tool it is calling, the conversation's size against the
// model's window, and the cost so far. The fields are the ones the run's
// harness reported (runner:run-progress, RunAPI's RunStatus); one it did not
// report is zero and left out. The time used is the clock beside it.

export type RunStatus = {
  step?: string;
  stepsOpen?: number;
  steps?: number;
  calling?: string;
  more?: number;
  contextTokens?: number;
  contextLimit?: number;
  costUsd?: number;
};

/** A count of tokens in thousands or millions: 41k, 1.2M. */
export function tokensShort(n: number): string {
  if (n >= 1_000_000) return `${(n / 1e6).toFixed(1).replace(/\.0$/, "")}M`;
  if (n >= 1000) return `${Math.floor((n + 500) / 1000)}k`;
  return String(n);
}

/** The line the card shows, empty when the harness has reported nothing. */
export function statusLine(s: RunStatus | null | undefined): string {
  if (!s) return "";
  const parts: string[] = [];
  const steps = s.steps ?? 0;
  const open = s.stepsOpen ?? 0;
  if (steps > 0) {
    if (open === 0) parts.push(`Checklist: all ${steps} steps done`);
    else if (s.step) parts.push(`Step: ${s.step} (${open} of ${steps} open)`);
    else parts.push(`Checklist: ${open} of ${steps} steps open`);
  }
  if (s.calling) parts.push(`${parts.length ? "calling" : "Calling"} ${s.calling}${(s.more ?? 0) > 0 ? ` (+${s.more})` : ""}`);
  const used = s.contextTokens ?? 0;
  const window = s.contextLimit ?? 0;
  if (used > 0 && window > 0) parts.push(`context ${tokensShort(used)} of ${tokensShort(window)} (${Math.floor((used * 100) / window)}%)`);
  else if (used > 0) parts.push(`context ${tokensShort(used)}`);
  if ((s.costUsd ?? 0) > 0) parts.push(`$${(s.costUsd as number).toFixed(2)}`);
  const line = parts.join(" · ");
  return line.charAt(0).toUpperCase() + line.slice(1);
}

/** The least time between two announcements of the line to assistive
 *  technology; the visible line may change as often as it arrives. */
export const ANNOUNCE_EVERY_MS = 10_000;

/** The milliseconds to wait before announcing a line that changed at `now`,
 *  when the last was announced at `lastSaid` (null: none yet): none when the
 *  interval is over. */
export function announceAfter(lastSaid: number | null, now: number, every = ANNOUNCE_EVERY_MS): number {
  if (lastSaid === null) return 0;
  return Math.max(0, lastSaid + every - now);
}
