package app

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/blaktron/agentry-cli/pkg/runner/adapter"
	"github.com/blaktron/agentry-cli/pkg/runner/status"
	"github.com/blaktron/agentry-cli/runnerimage/toolsrv"
)

type statusSink struct {
	mu  sync.Mutex
	got []*RunStatus
}

func (s *statusSink) add(st *RunStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, st)
}

func (s *statusSink) all() []*RunStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*RunStatus(nil), s.got...)
}

// A sequence of harness events becomes the status the page is sent: the
// step in progress, the call under way, the conversation's size and the
// cost, and nothing for what the harness did not report.
func TestRunStatusFollowsTheEvents(t *testing.T) {
	old := runStatusEvery
	runStatusEvery = 20 * time.Millisecond
	defer func() { runStatusEvery = old }()
	sink := &statusSink{}
	f := newRunStatusFeed(time.Hour, sink.add)
	defer f.Stop()

	f.Receive(adapter.Event{Kind: adapter.EventToolCall, Tool: toolsrv.ToolChecklist, CallID: "1"})
	f.Receive(adapter.Event{Kind: adapter.EventToolResult, Tool: toolsrv.ToolChecklist, CallID: "1",
		Text: "Saved. 2 of 3 steps open; in progress: read the code\n\n- [x] plan\n- [>] read the code\n- [ ] write the report"})
	f.Receive(adapter.Event{Kind: adapter.EventUsage, ContextTokens: 41_200, ContextLimit: 200_000, CostUSD: 0.314})
	f.Receive(adapter.Event{Kind: adapter.EventToolCall, Tool: "fs_read", CallID: "2"})

	want := &RunStatus{Step: "read the code", StepsOpen: 2, Steps: 3, Calling: "fs_read", ContextTokens: 41_200, ContextLimit: 200_000, CostUSD: 0.314}
	deadline := time.Now().Add(2 * time.Second)
	for {
		got := sink.all()
		if n := len(got); n > 0 && reflect.DeepEqual(got[n-1], want) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("last status %+v, want %+v", sink.all(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Four events in well under a second are not four reports.
	if n := len(sink.all()); n > 2 {
		t.Errorf("%d reports for a burst of events", n)
	}
	b, _ := json.Marshal(want)
	if string(b) != `{"step":"read the code","stepsOpen":2,"steps":3,"calling":"fs_read","contextTokens":41200,"contextLimit":200000,"costUsd":0.314}` {
		t.Errorf("wire form: %s", b)
	}
}

// A harness that reports only a tool call gives a status of that call
// alone, and one that reports nothing gives none.
func TestRunStatusLeavesOutWhatIsNotReported(t *testing.T) {
	old := runStatusEvery
	runStatusEvery = 0
	defer func() { runStatusEvery = old }()
	sink := &statusSink{}
	f := newRunStatusFeed(0, sink.add)
	defer f.Stop()
	f.Receive(adapter.Event{Kind: adapter.EventOther})
	f.Receive(adapter.Event{Kind: adapter.EventToolCall, Tool: "fs_read", CallID: "1"})
	got := sink.all()
	if len(got) != 2 || got[0] != nil {
		t.Fatalf("reports: %+v", got)
	}
	if want := (&RunStatus{Calling: "fs_read"}); !reflect.DeepEqual(got[1], want) {
		t.Errorf("got %+v, want %+v", got[1], want)
	}
}

// Nothing is reported once the run has returned.
func TestRunStatusStopsWithTheRun(t *testing.T) {
	old := runStatusEvery
	runStatusEvery = 10 * time.Millisecond
	defer func() { runStatusEvery = old }()
	sink := &statusSink{}
	f := newRunStatusFeed(0, sink.add)
	f.Receive(adapter.Event{Kind: adapter.EventToolCall, Tool: "a", CallID: "1"})
	f.Receive(adapter.Event{Kind: adapter.EventToolCall, Tool: "b", CallID: "2"})
	f.Stop()
	time.Sleep(50 * time.Millisecond)
	if n := len(sink.all()); n != 1 {
		t.Errorf("%d reports, want the one before Stop", n)
	}
}

// What a harness wrote reaches the page as one line of printable text.
func TestRunStatusIsOneLineOfPrintableText(t *testing.T) {
	st := runStatusOf(status.Snapshot{Calling: "fs_\x1b[2Jread\r\n", Checklist: &toolsrv.ChecklistState{Steps: 1, Open: 1, InProgress: "clear\u202e the\tscreen\nnow"}})
	if st.Calling != "fs_[2Jread" || st.Step != "clear the screen now" {
		t.Errorf("%+v", st)
	}
}
