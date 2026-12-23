package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blaktron/agentry-cli/pkg/runner/dockerx"
	"github.com/blaktron/agentry-cli/pkg/runner/engine"
	"github.com/blaktron/agentry-cli/pkg/runner/persistent"
)

const (
	// A dummy link: it names no real device.
	testSignalLink = "sgnl://linkdevice?uuid=DUMMY-UUID-0000&pub_key=DUMMY-KEY-0000"
	testSignalAcct = "+15551230000"
)

// signalRig is a persistent rig with a scripted signal-cli and a record of
// the events the window is sent.
type signalRig struct {
	*persistentRig
	keys   *memSecrets
	fake   *dockerx.Fake
	mu     sync.Mutex
	events []SignalLinkEvent
	// scanned is closed when the code has been sent.
	scanned chan struct{}
	once    sync.Once
}

// newSignalRig scripts signal-cli: linking prints the link, then waits for
// the phone as script says, and listing accounts answers the account.
func newSignalRig(t *testing.T, link func(ctx context.Context, stdout, stderr io.Writer) (int, error)) *signalRig {
	t.Helper()
	rig, _, keys := newMessengerRig(t)
	r := &signalRig{persistentRig: rig, keys: keys, scanned: make(chan struct{})}
	r.fake = &dockerx.Fake{Foreground: map[string]*dockerx.FakeForeground{
		"-signal-cli-run": {Handler: func(ctx context.Context, spec dockerx.RunSpec, _ io.Reader, stdout, stderr io.Writer) (int, error) {
			if slices.Contains(spec.Argv, "link") {
				return link(ctx, stdout, stderr)
			}
			_, _ = io.WriteString(stdout, `[{"number":"`+testSignalAcct+`"}]`)
			return 0, nil
		}},
	}}
	rig.p.docker = r.fake
	prev := emitEvent
	emitEvent = func(a *App, name string, data ...any) {
		if name == eventSignalLink {
			r.mu.Lock()
			r.events = append(r.events, data[0].(SignalLinkEvent))
			r.mu.Unlock()
			if ev := data[0].(SignalLinkEvent); ev.Phase == signalScan {
				r.once.Do(func() { close(r.scanned) })
			}
			return
		}
		prev(a, name, data...)
	}
	t.Cleanup(func() { emitEvent = prev })
	return r
}

func (r *signalRig) seen() []SignalLinkEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

// approved is a phone that scans the code at once.
func approved(_ context.Context, stdout, _ io.Writer) (int, error) {
	_, _ = io.WriteString(stdout, testSignalLink+"\nAssociated with: "+testSignalAcct+"\n")
	return 0, nil
}

// waiting is a phone that never answers: it shows the code and waits until
// the engine ends it.
func waiting(ctx context.Context, stdout, _ io.Writer) (int, error) {
	_, _ = io.WriteString(stdout, testSignalLink+"\n")
	<-ctx.Done()
	return 137, nil
}

// nothingLeft fails the test if the link left a network or a container, or a
// volume other than the ones named.
func (r *signalRig) nothingLeft(t *testing.T, volumes ...string) {
	t.Helper()
	if len(r.fake.Networks) != 0 {
		t.Errorf("networks left: %v", r.fake.Networks)
	}
	if got := len(opsOf(r.fake, "NetworkRemove")); got != len(opsOf(r.fake, "NetworkCreate")) {
		t.Errorf("%d networks made, %d removed", len(opsOf(r.fake, "NetworkCreate")), got)
	}
	var left []string
	for _, v := range r.fake.Volumes {
		left = append(left, v.Name)
	}
	// The fake keeps a volume once per create, as a docker that did not take
	// a create of one that exists as the same.
	slices.Sort(left)
	left = slices.Compact(left)
	slices.Sort(volumes)
	if !slices.Equal(left, volumes) {
		t.Errorf("volumes left: %v, want %v", left, volumes)
	}
}

func opsOf(f *dockerx.Fake, op string) []string {
	var out []string
	for _, o := range f.Ops() {
		if strings.HasPrefix(o, op+":") {
			out = append(out, o)
		}
	}
	return out
}

// noLink fails the test if text carries the link or any part of it.
func noLink(t *testing.T, where, text string) {
	t.Helper()
	for _, part := range []string{"sgnl://", "DUMMY-UUID", "DUMMY-KEY"} {
		if strings.Contains(text, part) {
			t.Errorf("%s carries the link (%q)", where, part)
		}
	}
}

// A link that the phone approves: the window is sent the code once, the
// agent has the account kept in the keychain and the device's keys on a
// volume of its own, an earlier device's keys are dropped, and nothing else
// the link made is left. The link is in the scan event alone.
func TestLinkingSignalGivesTheAgentTheDevice(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(&logs)
	t.Cleanup(func() { slog.SetDefault(old); log.SetOutput(io.Discard) })

	r := newSignalRig(t, approved)
	home := r.home
	older := persistent.SignalVolumeIn(home, "assistant", strings.Repeat("ab", 16))
	r.fake.Volumes = []dockerx.Labeled{{Name: older, Labels: engine.PersistentVolumeLabels("assistant", persistent.HomeID(home))}}

	res, err := r.p.LinkSignal("assistant", "  Desk  ")
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != "linked" || res.Agent == nil || !strings.Contains(res.Message, testSignalAcct) {
		t.Fatalf("the result: %+v", res)
	}
	m := messengerOf(res.Agent, "signal")
	if m == nil || m.Account != testSignalAcct || !m.On || m.Paired {
		t.Fatalf("the messenger: %+v", m)
	}
	cred, err := r.keys.Get(persistent.MessengerKeychainAccount("assistant", "signal"))
	if err != nil || !strings.HasPrefix(cred, testSignalAcct+" ") {
		t.Fatalf("the keychain holds %q (%v)", cred, err)
	}
	store := strings.TrimPrefix(cred, testSignalAcct+" ")
	r.nothingLeft(t, persistent.SignalVolumeIn(home, "assistant", store))
	run, ok := r.fake.FindRun("signal-cli-run")
	if !ok || !slices.Equal(run.Argv, []string{"link", "-n", "Desk"}) {
		t.Fatalf("signal-cli's arguments: %v", run.Argv)
	}

	// The code, once, then the end.
	var scans int
	for _, ev := range r.seen() {
		if ev.Phase == signalScan {
			scans++
			if ev.Link != testSignalLink || len(ev.Code) < 21 || len(ev.Code) != len(ev.Code[0]) || strings.Trim(strings.Join(ev.Code, ""), "01") != "" {
				t.Errorf("the scan event: link %q, %d rows", ev.Link, len(ev.Code))
			}
			continue
		}
		b, _ := json.Marshal(ev)
		noLink(t, "the "+ev.Phase+" event", string(b))
	}
	if evs := r.seen(); scans != 1 || evs[len(evs)-1].Phase != signalEnded {
		t.Fatalf("events: %+v", evs)
	}
	b, _ := json.Marshal(res)
	noLink(t, "the result", string(b))
	noLink(t, "the log", logs.String())
	noLink(t, "the keychain's entry", cred)
}

// The phone does not answer in the time: nothing is linked, and the
// container, the network and the device's volume the link made are gone.
func TestLinkingSignalTimesOut(t *testing.T) {
	old := signalLinkWait
	signalLinkWait = 100 * time.Millisecond
	t.Cleanup(func() { signalLinkWait = old })
	r := newSignalRig(t, waiting)

	res, err := r.p.LinkSignal("assistant", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != "timeout" || res.Agent != nil || !strings.Contains(res.Message, "in time") {
		t.Fatalf("the result: %+v", res)
	}
	b, _ := json.Marshal(res)
	noLink(t, "the result", string(b))
	r.nothingLeft(t)
	if _, err := r.keys.Get(persistent.MessengerKeychainAccount("assistant", "signal")); err == nil {
		t.Fatal("a credential was kept")
	}
	if v, _ := r.p.Get("assistant"); messengerOf(v, "signal") != nil {
		t.Fatal("the agent has a Signal messenger")
	}
	if evs := r.seen(); evs[len(evs)-1].Phase != signalEnded || evs[len(evs)-1].Link != "" {
		t.Fatalf("the window was not told it ended: %+v", evs)
	}
}

// A cancel while the phone is awaited, and the window's close, end the link
// at once and leave nothing behind.
func TestCancellingTheSignalLinkLeavesNothing(t *testing.T) {
	for name, end := range map[string]func(*PersistentAPI){
		"cancel":       func(p *PersistentAPI) { p.CancelSignalLink() },
		"window close": func(p *PersistentAPI) { p.endSignalLink() },
	} {
		t.Run(name, func(t *testing.T) {
			r := newSignalRig(t, waiting)
			type out struct {
				res *SignalLinkResult
				err error
			}
			done := make(chan out, 1)
			go func() {
				res, err := r.p.LinkSignal("assistant", "")
				done <- out{res, err}
			}()
			select {
			case <-r.scanned:
			case <-time.After(10 * time.Second):
				t.Fatal("no code was shown")
			}
			end(r.p)
			var o out
			select {
			case o = <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("the link did not end")
			}
			if o.err != nil || o.res.Outcome != "cancelled" || o.res.Agent != nil {
				t.Fatalf("the result: %+v, %v", o.res, o.err)
			}
			r.nothingLeft(t)
			if _, err := r.keys.Get(persistent.MessengerKeychainAccount("assistant", "signal")); err == nil {
				t.Fatal("a credential was kept")
			}
			if r.p.CancelSignalLink() {
				t.Fatal("a link is still under way")
			}
		})
	}
}

// An engine that is not amd64, or that is not running, is refused before
// anything is started.
func TestLinkingSignalIsRefusedBeforeItStarts(t *testing.T) {
	for name, tc := range map[string]struct {
		fake *dockerx.Fake
		want string
	}{
		"arm64":   {&dockerx.Fake{Arch: "arm64"}, "amd64"},
		"missing": {&dockerx.Fake{AvailableErr: io.ErrUnexpectedEOF}, "not running"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSignalRig(t, approved)
			r.fake, r.p.docker = tc.fake, tc.fake
			_, err := r.p.LinkSignal("assistant", "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("the refusal: %v", err)
			}
			for _, op := range tc.fake.Ops() {
				if strings.HasPrefix(op, "Run") || strings.HasPrefix(op, "NetworkCreate") || strings.HasPrefix(op, "VolumeCreate") || strings.HasPrefix(op, "Pull") || strings.HasPrefix(op, "Build") {
					t.Errorf("a refused link did %s", op)
				}
			}
			if evs := r.seen(); len(evs) == 0 || evs[len(evs)-1].Phase != signalEnded {
				t.Fatalf("the window was not told it ended: %+v", evs)
			}
		})
	}
}

// A failed link says so without the link, one link at a time, and a device
// name Signal cannot show is refused.
func TestASignalLinkFailureCarriesNoLink(t *testing.T) {
	r := newSignalRig(t, func(_ context.Context, stdout, stderr io.Writer) (int, error) {
		_, _ = io.WriteString(stdout, testSignalLink+"\n")
		_, _ = io.WriteString(stderr, "link request failed for "+testSignalLink+"\n")
		return 1, nil
	})
	_, err := r.p.LinkSignal("assistant", "")
	if err == nil || !strings.Contains(err.Error(), "not linked") {
		t.Fatalf("the failure: %v", err)
	}
	noLink(t, "the error", err.Error())
	r.nothingLeft(t)

	for _, bad := range []string{strings.Repeat("x", 51), "bad\nname"} {
		if _, err := r.p.LinkSignal("assistant", bad); err == nil {
			t.Errorf("the device name %q was taken", bad)
		}
	}
}

func TestOnlyOneSignalLinkRunsAtATime(t *testing.T) {
	r := newSignalRig(t, waiting)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = r.p.LinkSignal("assistant", "")
	}()
	<-r.scanned
	if _, err := r.p.LinkSignal("coder", ""); err == nil || !strings.Contains(err.Error(), "already under way") {
		t.Fatalf("a second link: %v", err)
	}
	r.p.CancelSignalLink()
	<-done
}

func TestTheSignalCodeIsAQRCodeOfTheLink(t *testing.T) {
	rows, err := signalCode(testSignalLink)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 21 || len(rows) > 60 {
		t.Fatalf("%d rows", len(rows))
	}
	// A finder pattern's corner is dark in all three of its places.
	if rows[0][0] != '1' || rows[0][len(rows)-1] != '1' || rows[len(rows)-1][0] != '1' {
		t.Fatalf("no finder patterns: %q", rows[0])
	}
}

// The window's close ends a link under way, as the page's own cancel does.
func TestClosingTheWindowEndsTheSignalLink(t *testing.T) {
	r := newSignalRig(t, waiting)
	s := &Services{app: r.p.app, run: r.p.run, persistent: r.p}
	done := make(chan *SignalLinkResult, 1)
	go func() {
		res, _ := r.p.LinkSignal("assistant", "")
		done <- res
	}()
	<-r.scanned
	s.BeforeClose(context.Background())
	select {
	case res := <-done:
		if res == nil || res.Outcome != "cancelled" {
			t.Fatalf("the result: %+v", res)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the link outlived the window")
	}
	r.nothingLeft(t)
}
