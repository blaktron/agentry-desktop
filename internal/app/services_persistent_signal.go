package app

// Setting up Signal from the Messengers card. Signal has no token to paste:
// its account is a device linked to a Signal account of the agent's own,
// which the person approves by scanning a code with the Signal app. The link
// is run by the same engine call as `agentry agent messenger add <agent>
// signal --link`, in signal-cli's container, on the same keychain entry and
// config; this file draws the code and keeps the link's life.
//
// The link is a secret while it is valid: whoever scans it gets the linked
// device. It is sent to the window once, in one event, and is held nowhere
// else: never logged, never written, never in a returned value or an error.
// The window clears it when the link ends, however it ends, and a cancel, a
// window close and a quit all end the link and take away what it made.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/boombuler/barcode/qr"

	"github.com/blaktron/agentry-cli/pkg/runner/dockerx"
	"github.com/blaktron/agentry-cli/pkg/runner/engine"
	"github.com/blaktron/agentry-cli/pkg/runner/gateway"
	"github.com/blaktron/agentry-cli/pkg/runner/persistent"
	"github.com/blaktron/agentry-cli/runnerimage/messenger"
)

// eventSignalLink carries the link's state to the window.
const eventSignalLink = "persistent:signal-link"

// The link's phases, as the window is told them.
const (
	// signalPreparing: the engine is checked and the images are put in place.
	signalPreparing = "preparing"
	// signalScan: the code is shown and the phone is awaited.
	signalScan = "scan"
	// signalFinishing: the phone approved; the account is being kept.
	signalFinishing = "finishing"
	// signalEnded: the link is over, however it ended; the window clears the
	// code.
	signalEnded = "ended"
)

// SignalLinkEvent is what the window is told of a link. Link and Code are in
// the scan phase's event alone.
type SignalLinkEvent struct {
	Agent   string `json:"agent"`
	Phase   string `json:"phase"`
	Message string `json:"message,omitempty"`
	// Link is the text the code holds, to open on the phone or copy.
	Link string `json:"link,omitempty"`
	// Code is the QR code's modules, row by row: "1" is dark, "0" light,
	// without the quiet border.
	Code []string `json:"code,omitempty"`
}

// SignalLinkResult is how a link ended without a failure. Outcome is
// "linked", "cancelled" or "timeout"; Message says it in words.
type SignalLinkResult struct {
	Outcome string `json:"outcome"`
	Message string `json:"message"`
	// Agent is the agent as it is now, when a device was linked.
	Agent *PersistentAgentView `json:"agent,omitempty"`
}

const (
	signalLinked    = "linked"
	signalCancelled = "cancelled"
	signalTimeout   = "timeout"
)

// defaultSignalDeviceName is the name the linked device has in Signal's list
// of linked devices.
const defaultSignalDeviceName = "Agentry"

// signalDeviceNameMax bounds the device's name, which Signal shows.
const signalDeviceNameMax = 50

// signalLinkWait bounds the wait for the phone, a little past the engine's
// own five minutes, which ends it first; a test shortens it.
var signalLinkWait = 6 * time.Minute

// signalLink is the link under way, of which there is one.
type signalLink struct {
	cancel context.CancelFunc
	done   chan struct{}
	// byPerson says the link was ended by a cancel, a close or a quit, not by
	// the clock.
	byPerson bool
}

// signalLinks guards the link under way.
type signalLinks struct {
	mu  sync.Mutex
	cur *signalLink
}

// sgnlLink matches a link the code holds, wherever it turns up in a text.
var sgnlLink = regexp.MustCompile(`sgnl://\S*`)

// withoutLink is text with any link in it taken out: the words of an error
// from the engine are shown and must never carry one.
func withoutLink(s string) string { return sgnlLink.ReplaceAllString(s, "(link withheld)") }

// signalDeviceName is the name asked for, or the default, if Signal can show
// it.
func signalDeviceName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return defaultSignalDeviceName, nil
	}
	if len([]rune(name)) > signalDeviceNameMax {
		return "", fmt.Errorf("the device's name is longer than %d characters", signalDeviceNameMax)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("the device's name has a control character in it")
		}
	}
	return name, nil
}

// signalStoreID is a new id for the volume that holds one linked device's
// keys.
func signalStoreID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// signalCode is text as a QR code's modules, row by row.
func signalCode(text string) ([]string, error) {
	code, err := qr.Encode(text, qr.M, qr.Auto)
	if err != nil {
		return nil, fmt.Errorf("draw the code: %w", err)
	}
	b := code.Bounds()
	rows := make([]string, 0, b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		var sb strings.Builder
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := code.At(x, y).RGBA()
			if r+g+bl < 3*0x8000 {
				sb.WriteByte('1')
			} else {
				sb.WriteByte('0')
			}
		}
		rows = append(rows, sb.String())
	}
	return rows, nil
}

// begin takes the one link's place, or says one is under way.
func (s *signalLinks) begin(parent context.Context) (*signalLink, context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur != nil {
		return nil, nil, errors.New("a Signal link is already under way: finish it on the phone, or cancel it")
	}
	ctx, cancel := context.WithCancel(parent)
	l := &signalLink{cancel: cancel, done: make(chan struct{})}
	s.cur = l
	return l, ctx, nil
}

// end gives the place back.
func (s *signalLinks) end(l *signalLink) {
	s.mu.Lock()
	if s.cur == l {
		s.cur = nil
	}
	s.mu.Unlock()
	l.cancel()
	close(l.done)
}

// stop ends the link under way, by the person's hand, and says whether
// there was one. With wait, it returns once the link's containers, network
// and volume are gone, within bound.
func (s *signalLinks) stop(wait time.Duration) bool {
	s.mu.Lock()
	l := s.cur
	if l != nil {
		l.byPerson = true
	}
	s.mu.Unlock()
	if l == nil {
		return false
	}
	l.cancel()
	if wait > 0 {
		select {
		case <-l.done:
		case <-time.After(wait):
		}
	}
	return true
}

// CancelSignalLink ends the link under way, if there is one, and says
// whether there was. What it made on the container engine goes with it.
func (p *PersistentAPI) CancelSignalLink() bool { return p.signal.stop(0) }

// endSignalLink ends the link as the window closes or the app quits, and
// waits, bounded, for what it made to be removed.
func (p *PersistentAPI) endSignalLink() { p.signal.stop(30 * time.Second) }

// signalSay tells the window of the link.
func (p *PersistentAPI) signalSay(ev SignalLinkEvent) { emitEvent(p.app, eventSignalLink, ev) }

// LinkSignal links a device to the Signal account of the agent's own, as the
// CLI does, and gives the agent its account. It sends the window the code
// (event persistent:signal-link) and blocks until the phone approves, five
// minutes pass or CancelSignalLink ends it. A refusal, such as an engine that
// is not amd64 or is not running, is an error before anything is started.
// What the link made on the container engine is removed whatever the outcome;
// the device's keys stay only for a device that was linked.
func (p *PersistentAPI) LinkSignal(name, deviceName string) (*SignalLinkResult, error) {
	a, err := p.messengerAgent(name)
	if err != nil {
		return nil, err
	}
	k, err := messengerKind(messenger.KindSignal)
	if err != nil {
		return nil, err
	}
	home, err := p.home()
	if err != nil {
		return nil, err
	}
	if ok, why := p.messengerPolicy(home)(k.Name); !ok {
		return nil, fmt.Errorf("%s: %s", k.Title, why)
	}
	device, err := signalDeviceName(deviceName)
	if err != nil {
		return nil, err
	}
	link, ctx, err := p.signal.begin(p.app.ctxOrBackground())
	if err != nil {
		return nil, err
	}
	defer p.signalSay(SignalLinkEvent{Agent: a.Name, Phase: signalEnded})
	defer p.signal.end(link)

	res, err := p.linkSignal(ctx, link, a, k, home, device)
	if err != nil {
		return nil, errors.New(withoutLink(err.Error()))
	}
	return res, nil
}

// linkSignal is LinkSignal's work, once the link has its place.
func (p *PersistentAPI) linkSignal(ctx context.Context, link *signalLink, a persistent.Agent, k messenger.Kind, home, device string) (*SignalLinkResult, error) {
	p.signalSay(SignalLinkEvent{Agent: a.Name, Phase: signalPreparing, Message: "Checking the container engine…"})
	_, pol, d, tag, err := p.oneShotReady(ctx, false)
	if err != nil {
		return nil, err
	}
	if err := d.Available(ctx); err != nil {
		return nil, fmt.Errorf("the container engine is not running (%v): start it, then link again", err)
	}
	if arch, err := d.ServerArch(ctx); err == nil && arch != "amd64" {
		return nil, fmt.Errorf("the program that holds a Signal device is built for amd64 alone, and this container engine is %s: Signal needs an amd64 computer", arch)
	}
	p.signalSay(SignalLinkEvent{Agent: a.Name, Phase: signalPreparing, Message: "Fetching Signal's program and Agentry's runner image, which the first link needs…"})
	signalImage := pol.Images.SignalCLIImage()
	if err := ensureImage(ctx, d, signalImage); err != nil {
		return nil, p.linkFailed(ctx, link, fmt.Errorf("fetch signal-cli's image: %w", err))
	}
	if err := gateway.EnsureRunnerImage(ctx, d, pol, tag, filepath.Join(home, "image"), io.Discard); err != nil {
		return nil, p.linkFailed(ctx, link, err)
	}
	store, err := signalStoreID()
	if err != nil {
		return nil, err
	}
	work, err := p.signalWorkDir(home, a.Name)
	if err != nil {
		return nil, err
	}
	defer removeAllQuiet(work)
	params := engine.MessengerParams{
		Kind: k, Image: tag, Policy: pol, Dir: work, Log: io.Discard,
		SignalImage:  signalImage,
		SignalVolume: persistent.SignalVolumeIn(home, a.Name, store),
		VolumeLabels: engine.PersistentVolumeLabels(a.Name, persistent.HomeID(home)),
	}
	// A store that a failed, cancelled or refused link leaves is removed; the
	// one the agent runs on until this one takes over is not touched.
	keep := false
	defer func() {
		if !keep {
			_ = d.VolumeRemove(context.WithoutCancel(ctx), params.SignalVolume)
		}
	}()

	lctx, stop := context.WithTimeout(ctx, signalLinkWait)
	defer stop()
	account, err := p.signalLinkRun(lctx, d, params, device, func(uri string) {
		rows, qerr := signalCode(uri)
		ev := SignalLinkEvent{Agent: a.Name, Phase: signalScan, Link: uri, Code: rows}
		if qerr != nil {
			// The link itself still works: it opens on the phone as text.
			ev.Message = "The code could not be drawn: open the link on the phone."
		}
		p.signalSay(ev)
	})
	byPerson := p.signal.byPerson(link)
	switch {
	case byPerson || ctx.Err() != nil:
		return &SignalLinkResult{Outcome: signalCancelled, Message: "The link was cancelled. Nothing was linked."}, nil
	case lctx.Err() != nil:
		return &SignalLinkResult{Outcome: signalTimeout, Message: "No one scanned the code in time. Nothing was linked: start again for a new code."}, nil
	case err != nil:
		return nil, fmt.Errorf("the Signal device was not linked: %w", err)
	}

	p.signalSay(SignalLinkEvent{Agent: a.Name, Phase: signalFinishing, Message: "The phone approved. Saving the account…"})
	token, err := messenger.SignalCredential(account, store)
	if err != nil {
		return nil, err
	}
	if other := persistent.MessengerAccountOf(home, k.Name, account); other != "" && other != a.Name {
		return nil, fmt.Errorf("%s is the %s agent's %s %s: one %s reaches one agent, so link another for this one", account, other, k.Title, k.Account, k.Account)
	}
	keys := p.secretStore()
	keychain := persistent.MessengerKeychainAccount(a.Name, k.Name)
	previous, _ := keys.Get(keychain)
	if err := keys.Set(keychain, token); err != nil {
		return nil, err
	}
	m := persistent.MessengerAccount{Kind: k.Name, Account: account, Name: account, Set: time.Now().UTC()}
	if err := p.configure(a, persistent.Change{SetMessenger: &m}); err != nil {
		if previous != "" {
			_ = keys.Set(keychain, previous)
		} else {
			_ = keys.Delete(keychain)
		}
		return nil, err
	}
	keep = true
	msg := fmt.Sprintf("Linked %s to %s. The device's keys are on this computer's container engine and stay in Signal's list of linked devices until you remove it there.", device, account)
	// The device a re-link replaces is dropped from this computer once the
	// agent has moved to the new one.
	if rerr := p.removeOtherSignalStores(home, a.Name, params.SignalVolume); rerr != nil {
		msg += " The earlier device's keys are still on the container engine: " + withoutLink(rerr.Error())
	}
	v, err := p.Get(a.Name)
	if err != nil {
		return nil, err
	}
	return &SignalLinkResult{Outcome: signalLinked, Message: msg, Agent: v}, nil
}

// linkFailed is err, unless the link was ended while the images were being
// put in place, which is a cancel and not a failure.
func (p *PersistentAPI) linkFailed(ctx context.Context, _ *signalLink, err error) error {
	if ctx.Err() != nil {
		return errors.New("the link was cancelled while Signal's images were being fetched")
	}
	return err
}

// byPerson says the link was ended by a cancel, a close or a quit.
func (s *signalLinks) byPerson(l *signalLink) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return l.byPerson
}

// signalLinkRun links the device, as engine.LinkSignal does; a seam for a test
// of the phone's own answers is the engine's fake container, not this.
func (p *PersistentAPI) signalLinkRun(ctx context.Context, d dockerx.Client, params engine.MessengerParams, device string, onURI func(string)) (string, error) {
	return engine.LinkSignal(ctx, d, params, device, onURI)
}

// ensureImage pulls ref when the engine does not have it.
func ensureImage(ctx context.Context, d dockerx.Client, ref string) error {
	ok, err := d.ImageExists(ctx, ref)
	if err != nil || ok {
		return err
	}
	return d.Pull(ctx, ref)
}

// signalWorkDir is a folder of the link's own, for the relay's name-server
// file, under the agent's own.
func (p *PersistentAPI) signalWorkDir(home, agent string) (string, error) {
	return makeSignalWorkDir(persistent.Dir(home, agent))
}

// makeSignalWorkDir makes the link's folder under dir.
func makeSignalWorkDir(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(dir, "signal-link-")
}

// removeAllQuiet removes a folder of the link's own; it holds nothing the
// person keeps.
func removeAllQuiet(dir string) { _ = os.RemoveAll(dir) }
