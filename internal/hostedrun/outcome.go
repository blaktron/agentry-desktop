package hostedrun

// What a finished run says. The outcome is the registry's, read from the run
// and never re-derived here; this file only decides how each one reads, so the
// outcomes are distinguishable and honest — a refusal says the platform's
// own verification refused the release and the credits came back, an error says
// the platform could not run it. A run In Agentry is stated in credits, time
// and turns, so no line names tokens: budget is the runner's turn budget or a
// policy's cost budget, and interrupted is a cancel or the sandbox host's stop
// at what the hold may buy, as the site words them.

// The outcomes a finished run carries.
const (
	OutcomeSucceeded   = "succeeded"
	OutcomeFailed      = "failed"
	OutcomeRefused     = "refused"
	OutcomeTimeout     = "timeout"
	OutcomeBudget      = "budget"
	OutcomeInterrupted = "interrupted"
	OutcomeError       = "error"
	// OutcomeBlocked: the QuickAgent could not do its task with what the run had
	// (the CLI's exit 18). The registry settles it when the QuickAgent said so and
	// refunds it when the runner's own tools failed it; the run's settled credits
	// say which.
	OutcomeBlocked = "blocked"
)

// Verdict is how one finished run reads.
type Verdict struct {
	// Outcome is the registry's word for it, verbatim.
	Outcome string
	// Tone is "ok", "warn" or "bad" — the badge classes the app already
	// has.
	Tone string
	// Line says what happened, in one sentence.
	Line string
	// Settled is false when the credits went back to the account.
	Settled bool
}

// ending is how one outcome reads: its tone, whether what ran was settled
// (false when the credits went back to the account), and its line in the words
// of each kind of job. A run's line speaks of an agent and its outputs, and a
// knowledge build and a draft have neither. An empty line is a kind with no
// words of its own for that outcome.
type ending struct {
	tone    string
	settled bool
	run     string
	build   string
	draft   string
}

// endings are the registry's outcomes. Two endings are not an outcome of their
// own: cancelledEnding and refundedBlock.
var endings = map[string]ending{
	OutcomeSucceeded: {
		tone: "ok", settled: true,
		run:   "ran to the end and wrote its result",
		build: "The Knowledge Creator finished its pages.",
		draft: "The Drafter finished the draft.",
	},
	OutcomeFailed: {
		tone: "bad", settled: true,
		run:   "the agent ran and failed — the receipt and the outputs say where",
		build: "The Knowledge Creator ran and did not finish its pages.",
		draft: "The Drafter ran and did not finish a draft. No draft came of it.",
	},
	OutcomeTimeout: {
		tone: "bad", settled: true,
		run:   "stopped at the time limit for this tier",
		build: "Stopped at its time limit.",
		draft: "Stopped at its time limit. No draft came of it.",
	},
	OutcomeBudget: {
		tone: "bad", settled: true,
		run:   "stopped at its turn or cost limit",
		build: "Stopped at its turn or cost limit.",
		draft: "Stopped at its turn or cost limit. No draft came of it.",
	},
	OutcomeInterrupted: {
		tone: "warn", settled: true,
		run:   "interrupted, by your cancel or at its limit on model use — what had run was settled",
		build: "Interrupted before it finished, by your cancel or at its limit on model use.",
		draft: "Interrupted while it ran, by your cancel or at its limit on model use; what it used was settled. No draft came of it.",
	},
	OutcomeRefused: {
		tone:  "bad",
		run:   "the platform's own verification refused this release before it ran — the credits it held were refunded",
		build: "Refused before it ran; the hold was refunded.",
		draft: "Refused before the Drafter started: AI Review reads the description first and holds back one it flags. The hold was refunded. No draft came of it.",
	},
	OutcomeError: {
		tone:  "bad",
		run:   "the platform could not run it — the credits it held were refunded",
		build: "The platform could not run it; the hold was refunded.",
		draft: "The platform could not run it; the hold was refunded. No draft came of it.",
	},
	OutcomeBlocked: {
		tone: "warn", settled: true,
		run: "blocked: the QuickAgent could not do the task with what the run had, and its output says why — the model use it took to find that out was settled",
	},
}

// cancelledEnding is a job cancelled before a runner took it, which carries
// no outcome.
var cancelledEnding = ending{
	tone:  "warn",
	run:   "cancelled before a runner took it — the credits it held were released",
	build: "Cancelled before the build finished.",
	draft: "Cancelled before the draft started. No draft came of it.",
}

// refundedBlock is a blocked run the registry refunded: whether a block was
// charged or refunded is the registry's to say, by what it settled.
var refundedBlock = ending{
	tone: "warn",
	run:  "blocked: the runner's tools failed this run, so the QuickAgent could not do its task — the credits it held were refunded",
}

// endingOf is how r ended; false for one still moving, and for an outcome
// this app does not know.
func endingOf(r *Run) (ending, bool) {
	switch {
	case r.Status == StatusCancelled:
		return cancelledEnding, true
	case r.Outcome == OutcomeBlocked && (r.SettledCredits == nil || *r.SettledCredits <= 0):
		return refundedBlock, true
	}
	e, ok := endings[r.Outcome]
	return e, ok
}

// Read renders a run's outcome. A run that is still moving, or one
// cancelled before a runner took it, has its own line.
func Read(run *Run) Verdict {
	if run == nil {
		return Verdict{Tone: "warn", Line: "no run"}
	}
	if run.Status != StatusFinished && run.Status != StatusCancelled {
		return Verdict{Outcome: run.Status, Tone: "warn", Line: statusLine(run)}
	}
	outcome := run.Outcome
	if run.Status == StatusCancelled {
		outcome = StatusCancelled
	}
	e, ok := endingOf(run)
	if !ok {
		return Verdict{Outcome: outcome, Tone: "warn", Line: "finished"}
	}
	return Verdict{Outcome: outcome, Tone: e.tone, Line: e.run, Settled: e.settled}
}

// BuildLine is how a knowledge build ended, in a build's words; "" for one
// still moving and for an outcome a build has no words for.
func BuildLine(r *Run) string {
	e, _ := endingOf(r)
	return e.build
}

// DraftLine is how a draft ended, in a draft's words.
func DraftLine(r *Run) string {
	if e, _ := endingOf(r); e.draft != "" {
		return e.draft
	}
	return "Done."
}

// State is where a run stands in the words the site uses: queued, running — a runner holding the run
// before its agent starts included — done with pass or fail, or
// cancelled. A pass is the one outcome that ran to the end; every other
// finish is a fail, and the verdict's line says which.
func State(run *Run) string {
	switch {
	case run == nil:
		return ""
	case run.Status == StatusCancelled:
		return "cancelled"
	case run.Status == StatusFinished && run.Outcome == "":
		return "done"
	case run.Status == StatusFinished && run.Outcome == OutcomeSucceeded:
		return "done — pass"
	case run.Status == StatusFinished:
		return "done — fail"
	case run.Status == StatusClaimed:
		return "running"
	default:
		return run.Status
	}
}

// statusLine says where a run that is still moving stands.
func statusLine(run *Run) string {
	switch run.Status {
	case StatusQueued:
		if run.CancelRequested {
			return "cancelling"
		}
		if run.QueuePosition > 1 {
			return "queued"
		}
		return "queued — next to run"
	case StatusClaimed, StatusRunning:
		// Claimed is a runner holding the run before its agent starts;
		// to the person it is already running, as the site words it.
		if run.CancelRequested {
			return "cancelling — the runner interrupts the agent and the run settles what it used"
		}
		return "running"
	default:
		return run.Status
	}
}
