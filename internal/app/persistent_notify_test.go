package app

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blaktron/agentry-cli/pkg/runner/persistent"
	"github.com/blaktron/agentry-cli/pkg/runner/session"
	"github.com/blaktron/agentry-desktop/internal/notify"
)

func TestTaskNoticeReadsTheRunnersNoticeAndNothingElse(t *testing.T) {
	cases := []struct {
		text, task, line string
		ok               bool
	}{
		{`Task "Morning summary" ran: Three meetings today.`, "Morning summary", "Three meetings today.", true},
		{`Task "say \"hi\"" ran: hi`, `say "hi"`, "hi", true},
		{`Task "Empty" ran: `, "Empty", "", true},
		{`Task "Ran: twice" ran: ran: twice`, "Ran: twice", "ran: twice", true},
		{`Task "x" ran`, "", "", false},
		{`Task "" ran: y`, "", "", false},
		{`Task x ran: y`, "", "", false},
		{`Task "unterminated ran: y`, "", "", false},
		{"The agent stopped by itself: its segment ended.", "", "", false},
		{`Installed "weather".`, "", "", false},
	}
	for _, c := range cases {
		task, line, ok := taskNotice(c.text)
		if task != c.task || line != c.line || ok != c.ok {
			t.Errorf("%q: got %q %q %v", c.text, task, line, ok)
		}
	}
}

// A running agent's task notice raises a notification with the agent's and
// the task's name and the answer's first line, keyed to the agent's page;
// none while its page is in front, none while the person has them off, and
// none for any other notice.
func TestATasksAnswerRaisesADesktopNotification(t *testing.T) {
	rig := newPersistentRig(t)
	got := make(chan notify.Notice, 8)
	rig.p.showNotice = func(n notify.Notice) error { got <- n; return nil }
	var minimised atomic.Bool
	// Read slowly: a notice decided after the page has its event would see
	// what the test set next, and raise or hold the wrong notification.
	rig.p.minimised = func() bool {
		time.Sleep(20 * time.Millisecond)
		return minimised.Load()
	}
	if _, err := rig.p.SetEnabled("assistant", true); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.p.Start("assistant"); err != nil {
		t.Fatal(err)
	}
	a, err := persistent.Lookup("assistant")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := persistent.LoadConfig(rig.home, "assistant")
	if err != nil {
		t.Fatal(err)
	}
	// queued counts the events sent; settle waits until the follower has
	// handed every one of them on, so whatever a notice raises is decided.
	rig.mu.Lock()
	queued := len(rig.emitted)
	rig.mu.Unlock()
	push := func(ev session.Event) {
		queued++
		rig.agent.events <- ev
	}
	send := func(text string) {
		push(session.Event{Kind: session.KindNotice, Time: time.Now(), Text: text})
	}
	settle := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			rig.mu.Lock()
			n := len(rig.emitted)
			rig.mu.Unlock()
			if n >= queued {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the follower did not hand the events on")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	next := func() notify.Notice {
		t.Helper()
		select {
		case n := <-got:
			return n
		case <-time.After(5 * time.Second):
			t.Fatal("no notification")
		}
		return notify.Notice{}
	}

	send(`Task "Morning summary" ran: Three meetings today.`)
	settle()
	if n := next(); n.Title != a.DisplayName(cfg)+": Morning summary" || n.Body != "Three meetings today." || n.Key != "assistant" {
		t.Errorf("notification %+v", n)
	}

	send("The agent stopped by itself: its segment ended.")
	push(session.Event{Kind: session.KindAssistantText, Time: time.Now(), Text: `Task "x" ran: y`})
	settle()
	rig.p.SetViewing("assistant")
	send(`Task "While looking" ran: seen already`)
	settle()
	// Minimised, the page in front is not in front of the person.
	minimised.Store(true)
	send(`Task "Minimised" ran: shown`)
	if n := next(); n.Body != "shown" {
		t.Errorf("a minimised window's agent: %+v", n)
	}
	minimised.Store(false)
	rig.p.SetViewing("coder")
	send(`Task "Empty" ran: `)
	if n := next(); n.Body != emptyAnswer {
		t.Errorf("an empty answer: %+v", n)
	}

	if on, err := rig.p.SetTaskNotifications(false); err != nil || on || rig.p.TaskNotifications() {
		t.Fatalf("switched off: %v %v", on, err)
	}
	send(`Task "While off" ran: nobody told`)
	settle()
	if on, err := rig.p.SetTaskNotifications(true); err != nil || !on || !rig.p.TaskNotifications() {
		t.Fatalf("switched on: %v %v", on, err)
	}
	send(`Task "Last" ran: done`)
	if n := next(); n.Body != "done" {
		t.Errorf("a notification that should not have been raised came first: %+v", n)
	}
	select {
	case n := <-got:
		t.Errorf("one too many: %+v", n)
	case <-time.After(300 * time.Millisecond):
	}
}

// What a task's run tells the person raises the run's notification, with
// the message as its body, and the run's notice then raises none; a run
// that told nothing is notified from its notice as before, and a message
// outside a task's run raises nothing.
func TestATasksMessageRaisesItsNotification(t *testing.T) {
	rig := newPersistentRig(t)
	got := make(chan notify.Notice, 8)
	rig.p.showNotice = func(n notify.Notice) error { got <- n; return nil }
	rig.p.minimised = func() bool { return false }
	if _, err := rig.p.SetEnabled("assistant", true); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.p.Start("assistant"); err != nil {
		t.Fatal(err)
	}
	a, err := persistent.Lookup("assistant")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := persistent.LoadConfig(rig.home, "assistant")
	if err != nil {
		t.Fatal(err)
	}
	title := a.DisplayName(cfg) + ": Stand up"
	push := func(ev session.Event) {
		ev.Time = time.Now()
		rig.agent.events <- ev
	}
	next := func() notify.Notice {
		t.Helper()
		select {
		case n := <-got:
			return n
		case <-time.After(5 * time.Second):
			t.Fatal("no notification")
		}
		return notify.Notice{}
	}
	none := func(what string) {
		t.Helper()
		select {
		case n := <-got:
			t.Errorf("%s raised %+v", what, n)
		case <-time.After(300 * time.Millisecond):
		}
	}

	push(session.Event{Kind: session.KindUserTurn, Task: "t1", Text: "Task: Stand up\n\nRemind the person to stand up."})
	push(session.Event{Kind: session.KindToolCall, Text: "tell_person"})
	push(session.Event{Kind: session.KindTell, Task: "t1", Text: " Time to stand up and stretch. "})
	if n := next(); n.Title != title || n.Body != "Time to stand up and stretch." || n.Key != "assistant" {
		t.Errorf("the message's notification: %+v", n)
	}
	push(session.Event{Kind: session.KindAssistantTurn, Text: "Reminded them."})
	push(session.Event{Kind: session.KindNotice, Text: `Task "Stand up" ran: Reminded them.`})
	none("the notice of a run that told the person")

	// A run that tells nothing is notified from its notice.
	push(session.Event{Kind: session.KindUserTurn, Task: "t2", Text: "Task: Mail\n\nCheck the mail."})
	push(session.Event{Kind: session.KindAssistantTurn, Text: "No new mail."})
	push(session.Event{Kind: session.KindNotice, Text: `Task "Mail" ran: No new mail.`})
	if n := next(); n.Title != a.DisplayName(cfg)+": Mail" || n.Body != "No new mail." {
		t.Errorf("the notice's notification: %+v", n)
	}

	// The person's own turn is no task's run.
	push(session.Event{Kind: session.KindUserTurn, Text: "Hi"})
	push(session.Event{Kind: session.KindTell, Text: "Not a task's."})
	none("a message outside a task's run")
}

// An approval the agent asks during a turn the person began from a messenger
// raises a notification naming the agent and what is asked, even with the
// task notifications off; a question during any other turn raises none, and
// none while the agent's page is in front.
func TestAnApprovalAskedFromAMessengerTurnRaisesANotification(t *testing.T) {
	rig := newPersistentRig(t)
	got := make(chan notify.Notice, 8)
	rig.p.showNotice = func(n notify.Notice) error { got <- n; return nil }
	rig.p.minimised = func() bool { return false }
	if _, err := rig.p.SetEnabled("assistant", true); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.p.Start("assistant"); err != nil {
		t.Fatal(err)
	}
	settle := func(queued int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			rig.mu.Lock()
			n := len(rig.emitted)
			rig.mu.Unlock()
			if n >= queued {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the follower did not hand the events on")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	rig.mu.Lock()
	queued := len(rig.emitted)
	rig.mu.Unlock()
	push := func(ev session.Event) {
		queued++
		rig.agent.events <- ev
		settle(queued)
	}
	expectNone := func(what string) {
		t.Helper()
		select {
		case n := <-got:
			t.Errorf("%s raised %+v", what, n)
		case <-time.After(150 * time.Millisecond):
		}
	}

	push(session.Event{Kind: session.KindUserTurn, Time: time.Now(), Text: "hello"})
	push(session.Event{Kind: session.KindQuestion, Time: time.Now(), Question: "q1", Text: "Run rm on the share?"})
	expectNone("a question in a turn from Agentry")

	if _, err := rig.p.SetTaskNotifications(false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = rig.p.SetTaskNotifications(true) })
	push(session.Event{Kind: session.KindUserTurn, Time: time.Now(), Text: "from the phone", Messenger: "telegram"})
	push(session.Event{Kind: session.KindQuestion, Time: time.Now(), Question: "q2", Text: "Run rm on the share?"})
	select {
	case n := <-got:
		if !strings.Contains(n.Title, "waiting for your approval") || !strings.Contains(n.Body, "Run rm on the share?") || !strings.Contains(n.Body, "Telegram") || n.Key != "assistant" {
			t.Errorf("notification %+v", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no notification for an approval asked from a messenger turn")
	}

	rig.p.SetViewing("assistant")
	push(session.Event{Kind: session.KindQuestion, Time: time.Now(), Question: "q3", Text: "Again?"})
	expectNone("a question while the agent's page is in front")
}
