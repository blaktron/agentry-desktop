package hostedrun

import "testing"

// Every outcome has its row, with a tone and words for each kind of job; a
// build and a draft have no words of their own for a blocked run.
func TestEveryOutcomeHasItsWords(t *testing.T) {
	for _, o := range []string{
		OutcomeSucceeded, OutcomeFailed, OutcomeRefused, OutcomeTimeout, OutcomeBudget, OutcomeInterrupted, OutcomeError, OutcomeBlocked,
	} {
		e, ok := endings[o]
		if !ok || e.tone == "" || e.run == "" {
			t.Errorf("%s: %+v", o, e)
		}
		if own := e.build != "" && e.draft != ""; own == (o == OutcomeBlocked) {
			t.Errorf("%s: a build says %q, a draft %q", o, e.build, e.draft)
		}
	}
	credits := int64(3)
	for _, c := range []struct {
		what         string
		run          Run
		tone         string
		settled      bool
		build, draft string
	}{
		{"still running", Run{Status: StatusRunning}, "warn", false, "", "Done."},
		{"cancelled", Run{Status: StatusCancelled}, "warn", false, "Cancelled before the build finished.", "Cancelled before the draft started. No draft came of it."},
		{"blocked and charged", Run{Status: StatusFinished, Outcome: OutcomeBlocked, SettledCredits: &credits}, "warn", true, "", "Done."},
		{"blocked and refunded", Run{Status: StatusFinished, Outcome: OutcomeBlocked}, "warn", false, "", "Done."},
		{"an outcome of a later registry", Run{Status: StatusFinished, Outcome: "later"}, "warn", false, "", "Done."},
	} {
		if v := Read(&c.run); v.Tone != c.tone || v.Settled != c.settled || v.Line == "" {
			t.Errorf("%s: %+v", c.what, v)
		}
		if b, d := BuildLine(&c.run), DraftLine(&c.run); b != c.build || d != c.draft {
			t.Errorf("%s: a build says %q, a draft %q", c.what, b, d)
		}
	}
}
