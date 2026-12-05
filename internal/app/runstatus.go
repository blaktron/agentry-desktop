package app

import (
	"sync"
	"time"
	"unicode"

	"github.com/blaktron/agentry-cli/pkg/runner/adapter"
	"github.com/blaktron/agentry-cli/pkg/runner/status"
	"strings"
)

// runStatusEvery is the least time between two status reports of one run:
// a harness can send many events a second, and the page needs a few.
var runStatusEvery = 500 * time.Millisecond

// RunStatus is what a run under way is doing, from the events its harness
// sends. A field the harness does not report is zero, and the page leaves
// it out. The time used is not here: the page counts it from the run's
// start.
type RunStatus struct {
	// Step is the checklist step in progress, StepsOpen the steps not yet
	// done or dropped, and Steps all of them.
	Step      string `json:"step,omitempty"`
	StepsOpen int    `json:"stepsOpen,omitempty"`
	Steps     int    `json:"steps,omitempty"`
	// Calling is the tool being called, and More how many other calls are
	// waiting for an answer beside it.
	Calling string `json:"calling,omitempty"`
	More    int    `json:"more,omitempty"`
	// ContextTokens is the conversation's size and ContextLimit the
	// model's window, in tokens.
	ContextTokens int64 `json:"contextTokens,omitempty"`
	ContextLimit  int64 `json:"contextLimit,omitempty"`
	// CostUSD is the run's cost so far.
	CostUSD float64 `json:"costUsd,omitempty"`
}

// runStatusOf is the report of a snapshot. What a harness wrote is made one
// line of printable text first.
func runStatusOf(s status.Snapshot) *RunStatus {
	st := &RunStatus{
		Calling: oneLineText(s.Calling), More: s.More,
		ContextTokens: s.ContextTokens, ContextLimit: s.ContextLimit, CostUSD: s.CostUSD,
	}
	if c := s.Checklist; c != nil {
		st.Steps, st.StepsOpen, st.Step = c.Steps, c.Open, oneLineText(c.InProgress)
	}
	if *st == (RunStatus{}) {
		return nil
	}
	return st
}

// oneLineText is what a harness wrote put on one line with every control
// and invisible formatting character dropped, so it cannot move the cursor
// of a screen reader or reorder the line.
func oneLineText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// runStatusFeed follows a run's events and reports what it is doing, at
// most once every runStatusEvery: the first change goes out at once and
// the changes after it are gathered into one report when the interval is
// over.
type runStatusFeed struct {
	tracker *status.Tracker
	report  func(*RunStatus)

	mu      sync.Mutex
	last    time.Time
	pending *time.Timer
	stopped bool
}

// newRunStatusFeed follows a run allowed the time given; report is called
// from the goroutine that sent the event, or from a timer's.
func newRunStatusFeed(allowed time.Duration, report func(*RunStatus)) *runStatusFeed {
	return &runStatusFeed{tracker: status.New(allowed), report: report}
}

// Receive is the run's event hook. It never waits on anything but its own
// lock.
func (f *runStatusFeed) Receive(ev adapter.Event) {
	f.tracker.Event(ev)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped || f.pending != nil {
		return
	}
	if wait := runStatusEvery - time.Since(f.last); wait > 0 {
		f.pending = time.AfterFunc(wait, f.flush)
		return
	}
	f.sendLocked()
}

// flush reports what has changed since the last report.
func (f *runStatusFeed) flush() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = nil
	if !f.stopped {
		f.sendLocked()
	}
}

func (f *runStatusFeed) sendLocked() {
	f.last = time.Now()
	f.report(runStatusOf(f.tracker.Snapshot()))
}

// Stop ends the feed once the run has returned: nothing is reported after.
func (f *runStatusFeed) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
	if f.pending != nil {
		f.pending.Stop()
		f.pending = nil
	}
}

// eventsTo hands each event to every hook given.
func eventsTo(hooks ...func(adapter.Event)) func(adapter.Event) {
	return func(ev adapter.Event) {
		for _, h := range hooks {
			h(ev)
		}
	}
}
