// A run on this computer, as the app follows it above the pages: what
// Go has reported of it, keyed by its id, and how it ended. Pure, so the
// store (runs.ts) and its tests share one set of rules: a report or a line of
// another run, or of this run after it ended, changes nothing.
import type * as app from "../bindings/github.com/blaktron/agentry-desktop/internal/app/models";
import type { JobProgress, Tone } from "./jobProgress";
import type { RunStatus } from "./runStatus";
import { MAX_RUN_LOG_LINES, addLine, droppedNote, logLines } from "./runLog";
import { HERE, reasonLine } from "./runReason";
import { fmtDuration } from "./usage";

/** How far a run on this computer has got, as Go reports it
 *  (runner:run-progress, RunAPI's RunProgress): the report every job carries,
 *  the run's id and the release. Until it is prepared its budgets are zero
 *  and its clock counts the preparation; once prepared, the clock starts
 *  again and measures the run against its own timeout. */
export type RunProgress = JobProgress & { runId: string; ref: string; prepared: boolean; status?: RunStatus };

/** One line of a run's log, with its id (runner:run-line). */
export type RunLine = { runId: string; line: string };

/** How a run ended, as Go reports it once the run has given its slot back
 *  (runner:run-ended, RunAPI's RunEnded): its result, or, when it ended with
 *  none, the error. The page that started a run has the same from the call's
 *  return; this is for a run it did not start. */
export type RunEnded = { runId: string; result?: app.RunResultView; error?: string };

/** A run waiting for a slot behind the runs or the job under way (runner:run-queue,
 *  RunAPI's QueuedRunView): Go sends the whole queue each time it changes. */
export type QueuedRun = { runId: string; ref: string; position: number; waitingFor: string };

/** The line a queued run's row says: the next to start says what it waits
 *  for; the others say only how many are ahead of them, so a long queue
 *  reads as a list and not as one sentence repeated. */
export function queuedLine(q: QueuedRun): string {
  const job = lowerFirst(q.waitingFor);
  if (q.position <= 1) return `Starts when ${job} ends.`;
  const before = q.position - 1;
  return `Starts after the ${before === 1 ? "run" : `${before} runs`} queued before it.`;
}

function lowerFirst(s: string): string {
  return s ? s[0].toLowerCase() + s.slice(1) : s;
}

export type LocalRun = {
  /** The release run, ns/name@version. */
  ref: string;
  /** Known once Go reports that the run has begun. */
  runId: string | null;
  progress: RunProgress | null;
  /** The log's newest MAX_RUN_LOG_LINES lines; logDropped counts the
   *  earlier ones let go (shownLog puts the note of them first). */
  log: string[];
  logDropped?: number;
  result: app.RunResultView | null;
  /** Why it ended with no result, in Go's words. */
  error: string | null;
  over: boolean;
  /** Stop was asked for; stopped: the run ended after it. */
  stopping: boolean;
  stopped: boolean;
};

/** A run of ref about to start. */
export function starting(ref: string): LocalRun {
  return { ref, runId: null, progress: null, log: [], result: null, error: null, over: false, stopping: false, stopped: false };
}

/** A report of this run: the first names its id, the rest must carry it. */
export function withProgress(r: LocalRun, p: RunProgress): LocalRun {
  if (r.over || p.ref !== r.ref || (r.runId !== null && p.runId !== r.runId)) return r;
  return { ...r, runId: p.runId, progress: p };
}

export { MAX_RUN_LOG_LINES, droppedNote };

/** A line of this run's log; past MAX_RUN_LOG_LINES the oldest go. */
export function withLine(r: LocalRun, l: RunLine): LocalRun {
  if (r.over || r.runId === null || l.runId !== r.runId) return r;
  const { lines, dropped } = addLine(r.log, r.logDropped ?? 0, l.line);
  return dropped ? { ...r, log: lines, logDropped: dropped } : { ...r, log: lines };
}

/** The log as the page shows it: the note of the lines let go, then the
 *  lines kept. */
export function shownLog(r: LocalRun): string[] {
  return logLines(r.log, r.logDropped);
}

/** The run's result: it is over. */
export function finished(r: LocalRun, result: app.RunResultView): LocalRun {
  if (r.over) return r;
  return { ...r, runId: r.runId ?? result.runId, result, over: true, stopped: r.stopping };
}

/** The run ended with no result. */
export function failed(r: LocalRun, error: string): LocalRun {
  if (r.over) return r;
  return { ...r, error, over: true, stopped: r.stopping };
}

/** Stop was asked for. */
export function stopAsked(r: LocalRun): LocalRun {
  return r.over ? r : { ...r, stopping: true };
}

/** How a run ended: the line, its tone and, for a failure whose reason has a
 *  sentence, that sentence (ReasonText draws it), which then stands for the
 *  exit class's meaning. */
export type Outcome<T = Exclude<Tone, "">> = { line: string; tone: T; reason?: string };

/** How a run that produced a result ended, as its result view's headline
 *  says it: stopped, finished, ended by the Chat idle timeout the person
 *  set, blocked, or failed, by its exit class's name and why, from the run's
 *  reason, else the class's meaning (the CLI's table, which Go hands over).
 *  A chat's result says it the same way. */
export function headlineOf(result: app.RunResultView, stopped = false): Outcome {
  if (stopped) return { line: "You stopped the run. Its receipts are written as far as it got.", tone: "warn" };
  if (result.status === "ok") return { line: "Finished.", tone: "ok" };
  if (result.idleEndSeconds) return { line: idleEndLine(result.idleEndSeconds), tone: "warn" };
  if (result.exitClass === "blocked") return { line: blockedLine(result), tone: "warn" };
  const reason = reasonLine(result.reason, result.ranOn?.name ? `on ${result.ranOn.name}` : HERE);
  if (reason) return { line: `Failed (${result.exitClass || `exit ${result.exitCode}`}).`, tone: "bad", reason };
  if (result.exitClass && result.exitClassMeaning) {
    return { line: `Failed (${result.exitClass}): ${result.exitClassMeaning.trim().replace(/\.?$/, ".")}`, tone: "bad" };
  }
  return { line: `Failed (${result.exitClass || `exit ${result.exitCode}`}).`, tone: "bad" };
}

/** The end of a chat its own Chat idle timeout closed, a limit the person
 *  chose: what happened, and never an error. */
function idleEndLine(seconds: number): string {
  return `Ended after ${fmtDuration(seconds)} without a message from you (your Chat idle timeout).`;
}

/** The prefix the CLI puts before a QuickAgent's own end_blocked sentence
 *  in the envelope's error. */
const AGENT_BLOCKED = "blocked: the agent could not do the task: ";

/** blockedLine says why a run ended blocked (exit 18),
 *  from the envelope's reason: the QuickAgent's own word, with its sentence,
 *  which on this computer is the person's own run; or the runner's tools
 *  failing it. A reason this does not know reads as the tools'. */
export function blockedLine(result: Pick<app.RunResultView, "reason" | "error">): string {
  if (result.reason?.code === "agent-blocked") {
    const said = result.error?.startsWith(AGENT_BLOCKED) ? result.error.slice(AGENT_BLOCKED.length).trim() : "";
    return said
      ? `Blocked: the QuickAgent could not do the task with what this run had. It said: ${said}`
      : "Blocked: the QuickAgent could not do the task with what this run had. Its output says why.";
  }
  const why = result.reason?.code === "runner-blocked" ? reasonLine(result.reason) : null;
  return `Blocked: ${lowerFirst(why ?? "The runner's tools failed this run, so the QuickAgent could not do its task.")}`;
}

/** How the run ended, in the card's line and tone; "" while it runs. A run
 *  stopped before the engine started has no receipts to speak of. */
export function outcome(r: LocalRun): Outcome<Tone> {
  if (!r.over) return { line: "", tone: "" };
  if (r.result) return headlineOf(r.result, r.stopped);
  if (r.stopped) return { line: "You stopped the run before the QuickAgent started.", tone: "warn" };
  return { line: "The run did not finish.", tone: "bad" };
}

/** What the store needs from the app: Go's events, and the calls that stop
 *  a run by its id and forget a run. Injected, so the store's rules are
 *  tested without a webview. */
export type RunStoreDeps = {
  on: (event: string, cb: (v: never) => void) => () => void;
  stop: (runId: string) => Promise<void>;
  forget: (runId: string) => void;
  /** Cancel on a queued run's card. */
  cancelQueued?: (runId: string) => Promise<void>;
};

/** How many ids of runs the store let go it remembers, so a late report of
 *  one is not taken for a run it did not start. */
const RETIRED_KEPT = 500;

export type RunStoreState<S> = {
  /** The run the window follows: its dialog, or its card when it is the
   *  only one; null when none is followed. */
  run: LocalRun | null;
  setup: S | null;
  shown: boolean;
  raised: number;
  /** Every run this app follows, the followed one included, in the order
   *  they began: those under way and those over, until each is dismissed. */
  runs: LocalRun[];
  queue: QueuedRun[];
};

/** How many runs that are over the store keeps for the runs card, the
 *  newest first; older ones are forgotten (the run history keeps them). */
export const MAX_ENDED_RUNS = 10;

/** The runs on this computer the app follows, and the runs waiting to start
 *  after them. Several runs can be under way at once; the window follows one
 *  of them, and the runs card lists them all. A run Go starts on its own
 *  behalf (the Agentry Helper's, an agent's) is followed too, once watch is
 *  on: it joins the runs card when it reports progress, with no setup to go
 *  back to, and ends with Go's end report. A start owns nothing shared
 *  until its own run has begun: the runs being followed are left as they are
 *  while a second Run waits for its consent and for Go's answer, and a start
 *  Go refuses changes nothing. A start Go queues closes its setup once the
 *  queue names it, and when it begins it joins the runs card, taking the
 *  window over only if the window follows no run that is still under way.
 *  setup is whatever reopens the run's setup. */
export function createRunStore<S>(deps: RunStoreDeps) {
  // setup is null for a run this app did not start, which has none to
  // reopen; own says a start of this store made the entry, so its reports
  // are its start's to follow.
  type Entry = { run: LocalRun; setup: S | null; own: boolean; markStopping: () => void };
  // entries are the runs followed, by id, in the order they began.
  const entries = new Map<string, Entry>();
  // followed is the run the window follows.
  let followed: string | null = null;
  // pending: a start is waiting for its run to begin, with its release and
  // the runs queued when it began. A report does not say which start it
  // answers, so a second start waits for the first to begin, be queued or be
  // refused.
  let pending: { ref: string; queuedBefore: Set<string> } | null = null;
  // claimed are the runs a start of this store queued and has not yet seen
  // begin: their first report is that start's.
  const claimed = new Set<string>();
  // retired are runs the store let go, so a late report is not a new run.
  const retired = new Set<string>();
  const retire = (id: string) => {
    retired.add(id);
    if (retired.size > RETIRED_KEPT) retired.delete(retired.values().next().value as string);
  };
  let watching: (() => void) | null = null;
  let shown = false;
  let raised = 0;
  let queue: QueuedRun[] = [];
  const listeners = new Set<() => void>();
  const notify = () => listeners.forEach((f) => f());

  // forgetEnded keeps at most MAX_ENDED_RUNS runs that are over, letting the
  // oldest go; the followed run is kept.
  const forgetEnded = () => {
    const ended = [...entries.entries()].filter(([id, e]) => e.run.over && id !== followed);
    const room = MAX_ENDED_RUNS - (followed && entries.get(followed)?.run.over ? 1 : 0);
    for (const [id] of ended.slice(0, Math.max(0, ended.length - room))) {
      entries.delete(id);
      retire(id);
      deps.forget(id);
    }
  };

  const forgetOne = (id: string) => {
    entries.delete(id);
    retire(id);
    deps.forget(id);
    if (id === followed) {
      followed = null;
      shown = false;
    }
  };

  return {
    state: (): RunStoreState<S> => {
      const e = followed ? entries.get(followed) : undefined;
      return { run: e?.run ?? null, setup: e?.setup ?? null, shown, raised, runs: [...entries.values()].map((x) => x.run), queue };
    },

    /** The runs waiting to start, as Go last reported them. */
    setQueue(q: QueuedRun[]): void {
      queue = q ?? [];
      notify();
    },
    subscribe(f: () => void): () => void {
      listeners.add(f);
      return () => {
        listeners.delete(f);
      };
    },

    /** Follows the runs Go starts on its own behalf, for as long as the app
     *  lives: a run this store did not start joins the runs card when Go
     *  first reports its progress, and takes its progress and log by its
     *  id; Go's end report lists it as over. It takes the window over from
     *  nothing, and it has no setup, so Back to the setup is not offered for
     *  it. Idempotent. */
    watch(): void {
      if (watching) return;
      const offs = [
        deps.on("runner:run-progress", (p: RunProgress) => {
          const e = entries.get(p.runId);
          if (e) {
            if (e.own) return;
            e.run = withProgress(e.run, p);
            notify();
            return;
          }
          if (!p.runId || retired.has(p.runId) || claimed.has(p.runId)) return;
          // A start waiting for its run takes the first report of its release
          // that is not of a run that was queued before it.
          if (pending && pending.ref === p.ref && !pending.queuedBefore.has(p.runId)) return;
          const id = p.runId;
          entries.set(id, {
            run: withProgress(starting(p.ref), p),
            setup: null,
            own: false,
            markStopping: () => {
              const cur = entries.get(id);
              if (!cur) return;
              cur.run = stopAsked(cur.run);
              notify();
            },
          });
          forgetEnded();
          notify();
        }),
        deps.on("runner:run-line", (l: RunLine) => {
          const e = entries.get(l.runId);
          if (!e || e.own) return;
          e.run = withLine(e.run, l);
          notify();
        }),
        deps.on("runner:run-ended", (end: RunEnded) => {
          const e = entries.get(end.runId);
          if (!e || e.own) return;
          e.run = end.result ? finished(e.run, end.result) : failed(e.run, end.error || "The run did not finish.");
          forgetEnded();
          notify();
        }),
      ];
      watching = () => offs.forEach((f) => f());
    },

    /** Starts a run of ref by call: resolves once Go reports that the run
     *  has begun, which is when the setup closes, and rejects with Go's
     *  words if it never began. */
    start(s: S, ref: string, call: () => Promise<app.RunResultView>): Promise<void> {
      if (pending) return Promise.reject("A run is being started on this computer; wait for it to begin, then start another.");
      // The runs followed and queued when this start began are not this
      // start's, whatever their reports say.
      const known = new Set<string>(entries.keys());
      const queuedBefore = new Set(queue.map((q) => q.runId));
      const me = { ref, queuedBefore };
      pending = me;
      let mine = starting(ref);
      let begun = false;
      // queued: Go put this start's run in the queue, and the setup closed.
      let queued = false;
      const publish = () => {
        const id = mine.runId;
        const e = id ? entries.get(id) : undefined;
        if (!e) return;
        e.run = mine;
        if (mine.over) forgetEnded();
        notify();
      };
      return new Promise((resolve, reject) => {
        const begin = () => {
          if (begun) return;
          begun = true;
          if (pending === me) pending = null;
          const id = mine.runId ?? "";
          const prev = followed ? entries.get(followed) : undefined;
          // A run the person just started takes the window; a queued run
          // that begins takes it only from a run that is over, or none.
          const takeOver = !queued || !prev || prev.run.over;
          claimed.delete(id);
          entries.set(id, {
            run: mine,
            setup: s,
            own: true,
            markStopping: () => {
              mine = stopAsked(mine);
              publish();
            },
          });
          if (takeOver) {
            // An earlier run whose card was still up, and is over, is
            // forgotten now; one still under way stays in the runs card.
            if (prev?.run.over && followed && followed !== id) forgetOne(followed);
            followed = id;
            shown = true;
            // A queued run takes the window over as it was, open or in the
            // corner, rather than opening a dialog nobody asked for then.
            if (!queued) raised++;
          }
          forgetEnded();
          resolve();
        };
        const offQueue = deps.on("runner:run-queue", (q: QueuedRun[]) => {
          if (queued || begun) return;
          const entry = (q ?? []).find((e) => e.ref === ref && !queuedBefore.has(e.runId) && !known.has(e.runId));
          if (!entry) return;
          queued = true;
          if (pending === me) pending = null;
          claimed.add(entry.runId);
          mine = { ...mine, runId: entry.runId };
          resolve();
        });
        const offProgress = deps.on("runner:run-progress", (p: RunProgress) => {
          if (known.has(p.runId) || (!queued && queuedBefore.has(p.runId))) return;
          const next = withProgress(mine, p);
          if (next === mine) return;
          mine = next;
          begin();
          publish();
        });
        const offLine = deps.on("runner:run-line", (l: RunLine) => {
          const next = withLine(mine, l);
          if (next === mine) return;
          mine = next;
          publish();
        });
        // A call that throws before it returns a promise is refused like
        // one that rejects, so it never leaves the store starting. It runs
        // a microtask later, after the listeners above are up.
        Promise.resolve()
          .then(call)
          .then((r) => {
            mine = finished(mine, r);
            begin();
            publish();
          })
          .catch((e) => {
            if (!begun) {
              // A queued run cancelled before it began has no card: the
              // queue's next report drops it. Its start was over when it
              // was queued, so another start pending now is left alone.
              if (!queued && pending === me) pending = null;
              reject(e);
              return;
            }
            mine = failed(mine, String(e));
            publish();
          })
          .finally(() => {
            if (mine.runId) claimed.delete(mine.runId);
            offQueue();
            offProgress();
            offLine();
          });
      });
    },

    /** Cancel on a queued run: it leaves the queue without starting. */
    async cancelQueued(runId: string): Promise<void> {
      await deps.cancelQueued?.(runId);
    },

    /** Stop: the run ends and its receipts are written as far as it got.
     *  The followed run when no id is given. */
    async stop(runId?: string): Promise<void> {
      const id = runId ?? followed;
      const e = id ? entries.get(id) : undefined;
      if (!id || !e || e.run.over) return;
      e.markStopping();
      try {
        await deps.stop(id);
      } catch {
        // The run ended as Stop was pressed: its own result is what shows.
      }
    },

    /** Opens the flow of the run as the dialog: the followed run when no id
     *  is given, else the one named, which the window then follows. */
    show(runId?: string): void {
      if (runId && !entries.has(runId)) return;
      if (runId) followed = runId;
      shown = true;
      raised++;
      notify();
    },

    /** Dismiss: the run's flow goes, and the app forgets it. The followed
     *  run when no id is given. */
    dismiss(runId?: string): void {
      const id = runId ?? followed;
      if (id) forgetOne(id);
      else shown = false;
      notify();
    },
  };
}

/** How many waiting runs the runs card lists before "and N more". */
export const WAITING_SHOWN = 5;

/** Whether the runs card is drawn: with more than one run followed, any run
 *  waiting to start, or a run the window does not follow (followed is the
 *  id of the run it does). One run alone that the window follows is drawn by
 *  its own card. */
export function runsCardShown(runs: LocalRun[], queue: QueuedRun[], followed: string | null): boolean {
  return runs.length > 1 || queue.length > 0 || (runs.length === 1 && runs[0].runId !== followed);
}

/** The runs card's title: how many runs are under way, waiting and over,
 *  the counts that are zero left out. */
export function runsCardTitle(runs: LocalRun[], queue: QueuedRun[]): string {
  const running = runs.filter((r) => !r.over).length;
  const ended = runs.length - running;
  if (running === 0 && ended === 0) return queue.length === 1 ? "1 run waiting to start" : `${queue.length} runs waiting to start`;
  if (running === 1 && ended === 0 && queue.length === 0) return `Running ${runs[0].ref}`;
  const parts: string[] = [];
  if (running > 0) parts.push(`${running} running`);
  if (queue.length > 0) parts.push(`${queue.length} waiting`);
  if (ended > 0) parts.push(`${ended} over`);
  return parts.join(" · ");
}

/** The waiting runs the card lists, and how many it leaves to "and N more":
 *  the first WAITING_SHOWN, or all of them once expanded. */
export function waitingShown(queue: QueuedRun[], expanded: boolean): { shown: QueuedRun[]; more: number } {
  if (expanded || queue.length <= WAITING_SHOWN) return { shown: queue, more: 0 };
  return { shown: queue.slice(0, WAITING_SHOWN), more: queue.length - WAITING_SHOWN };
}
