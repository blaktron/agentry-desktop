package app

// The Messengers card's set-up of the kinds the CLI marks as terminal-only
// (Teams, Google Chat and SMS through a relay the person runs, and Google
// Chat over Pub/Sub): which kinds the card offers, adding each from a file
// chosen in the native picker, the code a relay makes, and removal. The relay
// is the real relay program, built from the core the desktop is pinned to,
// on localhost; the vendors' services are not contacted.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blaktron/agentry-cli/pkg/runner/persistent"
	"github.com/blaktron/agentry-cli/runnerimage/messenger"
)

const relayPublicURL = "https://relay.example.test"

var (
	relayBuildOnce sync.Once
	relayBinary    string
	relayBuildErr  error
	// relayBuildDir is removed when the tests end (TestMain).
	relayBuildDir string
)

// builtRelay is the relay program, built once from the pinned core.
func builtRelay(t *testing.T) string {
	t.Helper()
	relayBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "messenger-relay-")
		if err != nil {
			relayBuildErr = err
			return
		}
		out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/blaktron/agentry").Output()
		if err != nil {
			relayBuildErr = err
			return
		}
		relayBuildDir = dir
		relayBinary = filepath.Join(dir, "messenger-relay")
		build := exec.Command("go", "build", "-o", relayBinary, "./cmd/messenger-relay")
		build.Dir = strings.TrimSpace(string(out))
		build.Env = append(os.Environ(), "GOWORK=off")
		if b, err := build.CombinedOutput(); err != nil {
			relayBuildErr = errors.New("building the relay from the pinned core: " + err.Error() + "\n" + string(b))
		}
	})
	if relayBuildErr != nil {
		t.Fatal(relayBuildErr)
	}
	return relayBinary
}

// testRelay is a running relay with one device, laptop, and its pairing
// document. Its text service (Twilio) is never reached: nothing here sends.
type testRelay struct {
	addr string
	dir  string
	// docs are the pairing documents by device id.
	docs map[string]string
	cmd  *exec.Cmd
}

func (r *testRelay) api() string { return "ws://" + r.addr }

func runRelay(t *testing.T, dir, bin string, args ...string) (string, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %v: %v\n%s", filepath.Base(bin), args, err, errb.String())
	}
	return out.String(), errb.String()
}

func startTestRelay(t *testing.T, devices ...string) *testRelay {
	t.Helper()
	bin := builtRelay(t)
	dir := t.TempDir()
	runRelay(t, dir, bin, "identity", "new", filepath.Join(dir, "identity"))
	runRelay(t, dir, bin, "secret", "new", filepath.Join(dir, "binding"))
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	cfgPath := filepath.Join(dir, "relay.yaml")
	cfg := func(devs string) string {
		return "listen: " + addr + "\npublicURL: " + relayPublicURL + "\nidentityKeyFile: " + filepath.Join(dir, "identity") +
			"\nbindingKeys:\n  - id: k1\n    file: " + filepath.Join(dir, "binding") + "\n" + devs +
			"sms:\n  apiURL: https://sms.invalid/tw\n  accounts:\n    - accountSID: AC00000000000000000000000000000000\n      authTokenFile: " +
			write("twilio-token", "twilio-auth-token-for-tests") + "\n      number: \"+15550001111\"\n"
	}
	write("relay.yaml", cfg(""))
	r := &testRelay{addr: addr, dir: dir, docs: map[string]string{}}
	var devs string
	for _, id := range devices {
		doc, note := runRelay(t, dir, bin, "device", "new", "--config", cfgPath, "--id", id)
		m := regexp.MustCompile(`publicKey: (\S+)`).FindStringSubmatch(note)
		if m == nil {
			t.Fatalf("no device key in %q", note)
		}
		r.docs[id] = doc
		devs += "  - id: " + id + "\n    publicKey: " + m[1] + "\n"
	}
	write("relay.yaml", cfg("devices:\n"+devs))
	cmd := exec.Command(bin, "serve", "--config", cfgPath)
	var logs bytes.Buffer
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.cmd = cmd
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	deadline := time.Now().Add(15 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				return r
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the relay did not come up:\n%s", logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// pickFileAt makes the native picker answer path, once per call.
func pickFileAt(rig *persistentRig, path string) {
	rig.p.pickMessengerFile = func(messenger.Kind) (string, error) { return path, nil }
}

// writeChosen is a file the person chooses.
func writeChosen(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// logsOf captures what the app logs while the test runs.
func logsOf(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &b
}

// noneOf fails when any secret is in the text, naming where it was seen.
func noneOf(t *testing.T, where, text string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if s != "" && strings.Contains(text, s) {
			t.Errorf("%s carries a secret: %.12q…", where, s)
		}
	}
}

// emittedText is every event the rig sent to the window, as the window gets
// it.
func (r *persistentRig) emittedText() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, _ := json.Marshal(r.emitted)
	return string(b)
}

// TestTheCardOffersOnlyKindsItCanSetUp: a kind the CLI marks terminal-only is
// offered only if this app sets it up itself. A kind marked so that the card
// does not set up is not offered, whatever the CLI adds next, and a kind
// that is not marked is.
func TestTheCardOffersOnlyKindsItCanSetUp(t *testing.T) {
	future := messenger.Kind{Name: "carrier-pigeon", Title: "Carrier pigeon", TerminalOnly: true}
	plain := messenger.Kind{Name: "pager", Title: "Pager"}
	got := offeredMessengers([]messenger.Kind{future, plain})
	if len(got) != 1 || got[0].Name != "pager" {
		t.Fatalf("offered %+v: a terminal-only kind with no set-up here must not be, and an ordinary one must be", got)
	}
	if canSetUp(future) {
		t.Fatal("a future terminal-only kind can be set up here")
	}

	// Every kind this build's CLI knows: one marked terminal-only is offered
	// only when it is set up here, and what is set up here is a kind marked so.
	known := map[string]messenger.Kind{}
	for _, k := range knownMessengers() {
		known[k.Name] = k
	}
	offered := map[string]bool{}
	for _, k := range offeredMessengers(knownMessengers()) {
		offered[k.Name] = true
		if k.TerminalOnly && !setUpHere[k.Name] {
			t.Errorf("%s is terminal-only and has no set-up here, and the card offers it", k.Name)
		}
	}
	for name := range setUpHere {
		k, ok := known[name]
		switch {
		case !ok:
			t.Errorf("%s is set up here and the CLI does not know it", name)
		case !k.TerminalOnly:
			t.Errorf("%s is listed as terminal-only here and the CLI does not mark it", name)
		case !offered[name]:
			t.Errorf("%s is set up here and not offered", name)
		}
	}
	for _, k := range known {
		if !k.TerminalOnly && !offered[k.Name] {
			t.Errorf("%s is an ordinary kind and the card does not offer it", k.Name)
		}
	}
	for _, name := range []string{"teams", "googlechat", "sms", "googlechat-pubsub"} {
		if !offered[name] {
			t.Errorf("%s is not offered", name)
		}
	}
}

// TestAKindWithoutSetUpHereIsRefusedWhateverThePageSends: the page can name
// any kind to a bound method; one marked terminal-only that this app does
// not set up is refused and keeps nothing.
func TestAKindWithoutSetUpHereIsRefusedWhateverThePageSends(t *testing.T) {
	relay := startTestRelay(t, "laptop")
	rig, _, keys := newMessengerRig(t)
	rig.p.messengerAPI = relay.api()
	delete(setUpHere, "sms")
	t.Cleanup(func() { setUpHere["sms"] = true })
	// A document the relay would take: only the gate can refuse it.
	picks := 0
	rig.p.pickMessengerFile = func(messenger.Kind) (string, error) {
		picks++
		return writeChosen(t, "pairing.json", relay.docs["laptop"]), nil
	}
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("a kind without set-up here was added: %v", err)
	}
	if picks != 0 {
		t.Fatal("the picker opened for a kind this app does not set up")
	}
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "sms", Token: strings.TrimSpace(relay.docs["laptop"])}); err == nil {
		t.Fatal("a kind without set-up here took a token")
	}
	v, _ := rig.p.Get("assistant")
	for _, k := range v.Messengers.Kinds {
		if k.Kind == "sms" {
			t.Fatal("the card offers a kind without set-up here")
		}
	}
	if _, err := keys.Get(persistent.MessengerKeychainAccount("assistant", "sms")); err == nil {
		t.Fatal("something was kept")
	}
	cfg, _ := persistent.LoadConfig(rig.home, "assistant")
	if _, ok := persistent.MessengerOf(cfg, "sms"); ok {
		t.Fatal("the config has it")
	}
}

// A kind that does not go through a relay is refused by the relay's call
// before the picker opens.
func TestTheRelayCallRefusesAKindWithoutARelay(t *testing.T) {
	rig, _, _ := newMessengerRig(t)
	picks := 0
	rig.p.pickMessengerFile = func(messenger.Kind) (string, error) { picks++; return "", nil }
	_, err := rig.p.AddRelayMessenger("assistant", "googlechat-pubsub")
	if err == nil || !strings.Contains(err.Error(), "does not go through a relay") || picks != 0 {
		t.Fatalf("%v, picks %d", err, picks)
	}
}

// TestARelayMessengerIsSetUpFromAChosenFile: Teams, Google Chat and SMS take
// the pairing document the relay's device command made, chosen in the native
// picker. The real relay is asked to prove itself before anything is kept;
// the document goes to the keychain as the CLI keeps it and is not in the
// view, an event, the log or an error.
func TestARelayMessengerIsSetUpFromAChosenFile(t *testing.T) {
	relay := startTestRelay(t, "laptop", "phone")
	doc := relay.docs["laptop"]
	pairing, err := messenger.ParseRelayCredential(strings.TrimSpace(doc))
	if err != nil {
		t.Fatal(err)
	}
	logs := logsOf(t)
	rig, _, keys := newMessengerRig(t)
	rig.p.messengerAPI = relay.api()
	account := persistent.MessengerKeychainAccount("assistant", "sms")
	secrets := []string{pairing.PrivateKey, strings.TrimSpace(doc)}

	// The picker is cancelled: nothing changes.
	pickFileAt(rig, "")
	v, err := rig.p.AddRelayMessenger("assistant", "sms")
	if err != nil || v != nil {
		t.Fatalf("a cancelled picker: %v, %+v: it is no view and no error, so the card says nothing was saved", err, v)
	}

	// A file that is not a pairing document: refused in words that carry
	// nothing of the file.
	hostile := "SECRET-FILE-TEXT-" + strings.Repeat("Z", 20)
	for name, content := range map[string]string{
		"not json":        hostile,
		"json, not a doc": `{"token":"` + hostile + `"}`,
	} {
		pickFileAt(rig, writeChosen(t, "doc.json", content))
		_, err := rig.p.AddRelayMessenger("assistant", "sms")
		if err == nil {
			t.Fatalf("%s was taken", name)
		}
		noneOf(t, name+"'s error", err.Error(), hostile)
	}
	pickFileAt(rig, filepath.Join(t.TempDir(), "missing.json"))
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err == nil {
		t.Fatal("a file that is not there was taken")
	}
	if _, err := keys.Get(account); err == nil {
		t.Fatal("a refused document was kept")
	}

	// Another relay's key: the pairing names the real relay's public key, so
	// a document that points at a relay with another identity is refused.
	other := startTestRelay(t, "laptop")
	pickFileAt(rig, writeChosen(t, "doc.json", other.docs["laptop"]))
	rig.p.messengerAPI = relay.api()
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err == nil {
		t.Fatal("a document of another relay was taken by a relay that is not the one it names")
	}
	rig.p.messengerAPI = relay.api()
	if _, err := keys.Get(account); err == nil {
		t.Fatal("a document the relay did not prove was kept")
	}

	// The agreement is refused: nothing stays in the keychain.
	pickFileAt(rig, writeChosen(t, "pairing.json", doc))
	rig.answer = false
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err == nil {
		t.Fatal("an unagreed messenger was added")
	}
	if _, err := keys.Get(account); err == nil {
		t.Fatal("an unagreed document stayed in the keychain")
	}
	rig.answer = true

	// The document is pasted instead of chosen: refused.
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "sms", Token: strings.TrimSpace(doc)}); err == nil {
		t.Fatal("a pairing document went through the form")
	}

	// Chosen, relay proves itself, agreement given.
	v, err = rig.p.AddRelayMessenger("assistant", "sms")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := keys.Get(account)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	_ = json.Compact(&want, []byte(strings.TrimSpace(doc)))
	if kept != want.String() {
		t.Fatal("the keychain does not hold the pairing document as the CLI keeps it")
	}
	m := messengerOf(v, "sms")
	if m == nil || !m.On || m.Paired || m.Entry != "messenger:sms" || !strings.Contains(m.Account, "laptop") {
		t.Fatalf("the messenger: %+v", m)
	}
	if m.State != "Not paired: nobody can reach the agent yet" {
		t.Fatalf("its state: %q", m.State)
	}
	if !strings.Contains(m.PairHint, "Twilio number") {
		t.Fatalf("its pairing words: %q", m.PairHint)
	}
	cfg, _ := persistent.LoadConfig(rig.home, "assistant")
	if acct, ok := persistent.MessengerOf(cfg, "sms"); !ok || acct.Server != relayPublicURL {
		t.Fatalf("the config: %+v", acct)
	}
	if d := rig.dialogs(); len(d) == 0 || !strings.Contains(d[len(d)-1], "SMS") || !strings.Contains(d[len(d)-1], "relay") {
		t.Errorf("the agreement asked: %q", d)
	}

	// The card's wording for the kind, and nothing about an account sign-in or
	// pulling an image.
	var kind *PersistentMessengerKindView
	for i := range v.Messengers.Kinds {
		if v.Messengers.Kinds[i].Kind == "sms" {
			kind = &v.Messengers.Kinds[i]
		}
	}
	if kind == nil || kind.Fields != "relay" || kind.Docs != "https://docs.secureagentry.net/agentry/messenger-relay/" || !kind.Added {
		t.Fatalf("the kind: %+v", kind)
	}
	words := strings.Join(kind.Steps, " ") + " " + kind.Note
	for _, bad := range []string{"docker pull", "ghcr.io", "sign in with your Agentry", "Agentry account", "image"} {
		if strings.Contains(words, bad) {
			t.Errorf("the words say %q: %s", bad, words)
		}
	}

	// The test signs in to the real relay and sends nothing.
	msg, err := rig.p.TestMessenger("assistant", "sms")
	if err != nil || !strings.Contains(msg, "No test message is sent") {
		t.Fatalf("the test: %q, %v", msg, err)
	}

	b, _ := json.Marshal(v)
	noneOf(t, "the view", string(b), secrets...)
	noneOf(t, "the events", rig.emittedText(), secrets...)
	noneOf(t, "the log", logs.String(), secrets...)
	noneOf(t, "the agreement's text", strings.Join(rig.dialogs(), "\n"), secrets...)
	raw, _ := os.ReadFile(filepath.Join(rig.home, "agents", "assistant", "config.yaml"))
	noneOf(t, "the config", string(raw), secrets...)

	// Setting the same document again keeps it (the card's replace).
	pickFileAt(rig, writeChosen(t, "pairing.json", doc))
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err != nil {
		t.Fatalf("replacing the document: %v", err)
	}
}

// TestARelayCodeIsShownAsTheRelayGaveIt: the relay makes the code, the card
// shows it exactly, and this app makes none and keeps none: nothing in the
// config says a code is taken. An agent that is not running gives no code.
func TestARelayCodeIsShownAsTheRelayGaveIt(t *testing.T) {
	relay := startTestRelay(t, "laptop")
	rig, _, _ := newMessengerRig(t)
	rig.p.messengerAPI = relay.api()
	if _, err := rig.p.PairMessenger("assistant", "sms"); err == nil {
		t.Fatal("a code for a messenger the agent does not have")
	}
	pickFileAt(rig, writeChosen(t, "pairing.json", relay.docs["laptop"]))
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err != nil {
		t.Fatal(err)
	}

	// The agent is not running.
	rig.p.pairOffer = func(_ context.Context, _, _, _ string) (persistent.PairOffer, error) {
		return persistent.PairOffer{}, errors.New("no answer")
	}
	_, err := rig.p.PairMessenger("assistant", "sms")
	if err == nil || !strings.HasPrefix(err.Error(), "Start the Assistant first. Your relay gives a code only while the agent is running.") {
		t.Fatalf("a code with no agent running: %v", err)
	}
	// Running, but its messenger is not connected to the relay: another message.
	owner, oerr := persistent.Acquire(rig.home, "assistant", persistent.ClientCLI)
	if oerr != nil {
		t.Fatal(oerr)
	}
	rig.p.pairOffer = func(_ context.Context, _, _, _ string) (persistent.PairOffer, error) {
		return persistent.PairOffer{}, errors.New("the messenger is not connected to its relay yet")
	}
	_, err = rig.p.PairMessenger("assistant", "sms")
	owner.Release()
	if err == nil || strings.Contains(err.Error(), "Start the Assistant first") || !strings.Contains(err.Error(), "is running, but") || !strings.Contains(err.Error(), "not connected to its relay yet") {
		t.Fatalf("a code while running but not connected: %v", err)
	}

	// The relay's own text, as it came: lower case, its own grouping.
	until := time.Now().Add(7 * time.Minute).Unix()
	var asked []string
	rig.p.pairOffer = func(_ context.Context, _, agent, kind string) (persistent.PairOffer, error) {
		asked = append(asked, agent+"/"+kind)
		return persistent.PairOffer{Code: "k7qm-2xr9-hpwz", Until: until}, nil
	}
	pair, err := rig.p.PairMessenger("assistant", "sms")
	if err != nil {
		t.Fatal(err)
	}
	if pair.Code != "k7qm-2xr9-hpwz" {
		t.Fatalf("the code is %q: it is shown as the relay gave it", pair.Code)
	}
	if got, _ := time.Parse(time.RFC3339, pair.Until); got.Unix() != until {
		t.Fatalf("until %q", pair.Until)
	}
	if len(asked) != 1 || asked[0] != "assistant/sms" || !strings.Contains(pair.Hint, "Twilio number") {
		t.Fatalf("asked %v, hint %q", asked, pair.Hint)
	}
	cfg, _ := persistent.LoadConfig(rig.home, "assistant")
	if acct, _ := persistent.MessengerOf(cfg, "sms"); acct.Pairing != nil || acct.Peer != nil {
		t.Fatalf("a code of this app's is kept for a relay's messenger: %+v", acct)
	}
	// A relay that gives no time: the usual ten minutes.
	rig.p.pairOffer = func(_ context.Context, _, _, _ string) (persistent.PairOffer, error) {
		return persistent.PairOffer{Code: "ABCD-EFGH-JKM"}, nil
	}
	pair, err = rig.p.PairMessenger("assistant", "sms")
	if err != nil || pair.Code != "ABCD-EFGH-JKM" {
		t.Fatalf("%+v, %v", pair, err)
	}
	if got, _ := time.Parse(time.RFC3339, pair.Until); time.Until(got) < 9*time.Minute || time.Until(got) > 11*time.Minute {
		t.Fatalf("until %q", pair.Until)
	}
}

// A messenger of one of these kinds added in a terminal shows in the agent's
// list with its state, whether or not the card could set it up, is switched
// like any other, and is removed there with its binding token.
func TestAMessengerAddedInATerminalShowsAndIsRemoved(t *testing.T) {
	logs := logsOf(t)
	for _, kind := range []string{"teams", "googlechat", "sms", "googlechat-pubsub"} {
		t.Run(kind, func(t *testing.T) {
			rig, _, keys := newMessengerRig(t)
			rig.p.messengerAPI = "ws://127.0.0.1:1" // a relay that cannot be reached
			a, err := rig.p.agent("assistant")
			if err != nil {
				t.Fatal(err)
			}
			const docSecret = "DOCUMENT-SECRET-0001"
			const bindingSecret = "BINDING-TOKEN-SECRET-0002"
			// What the CLI's add and pair leave: the account, the credential and,
			// for a relay, the binding token.
			if err := keys.Set(persistent.MessengerKeychainAccount("assistant", kind), docSecret); err != nil {
				t.Fatal(err)
			}
			k, _ := messenger.Lookup(kind)
			m := persistent.MessengerAccount{Kind: kind, Account: "acct-1", Name: "the account", Set: time.Now().UTC()}
			if k.Relay {
				m.Server = relayPublicURL
			}
			if err := rig.p.configure(a, persistent.Change{SetMessenger: &m}); err != nil {
				t.Fatal(err)
			}
			bindingAccount := persistent.MessengerBindingAccount("assistant", kind)
			if k.Relay {
				if err := keys.Set(bindingAccount, `{"id":"b1","token":"`+bindingSecret+`"}`); err != nil {
					t.Fatal(err)
				}
				c, _ := persistent.LoadConfig(rig.home, "assistant")
				c.Messengers[0].Peer = &persistent.MessengerPeer{Sender: "b1", Chat: "b1", Paired: time.Now().UTC()}
				if err := persistent.SaveConfig(rig.home, "assistant", c); err != nil {
					t.Fatal(err)
				}
			}

			v, err := rig.p.Get("assistant")
			if err != nil {
				t.Fatal(err)
			}
			got := messengerOf(v, kind)
			if got == nil || got.Account != "the account" || !got.On || got.Entry != "messenger:"+kind {
				t.Fatalf("the messenger: %+v", got)
			}
			if k.Relay && (!got.Paired || got.State != "Paired; connects while the agent runs") {
				t.Fatalf("its state: %+v", got)
			}
			if !k.Relay && got.State != "Not paired: nobody can reach the agent yet" {
				t.Fatalf("its state: %+v", got)
			}
			if got.PairHint == "" || got.Title != k.Title {
				t.Fatalf("its words: %+v", got)
			}
			b, _ := json.Marshal(v)
			noneOf(t, "the view", string(b), docSecret, bindingSecret)

			// A running agent's connection is drawn.
			if _, err := rig.p.SetEnabled("assistant", true); err != nil {
				t.Fatal(err)
			}
			if _, err := rig.p.Start("assistant"); err != nil {
				t.Fatal(err)
			}
			rig.agent.mu.Lock()
			rig.agent.messengers = []persistent.MessengerState{{Kind: kind, Connection: persistent.MessengerConnected}}
			rig.agent.mu.Unlock()
			if v, _ = rig.p.Get("assistant"); messengerOf(v, kind).Connection != persistent.MessengerConnected {
				t.Fatalf("a connected messenger: %+v", messengerOf(v, kind))
			}

			// Removed on the card: the entry, the credential and the binding go.
			v, err = rig.p.RemoveMessenger("assistant", kind)
			if err != nil {
				t.Fatal(err)
			}
			if messengerOf(v, kind) != nil {
				t.Fatal("the messenger is still on the card")
			}
			for _, account := range []string{persistent.MessengerKeychainAccount("assistant", kind), bindingAccount} {
				if _, err := keys.Get(account); err == nil {
					t.Errorf("%s is still in the keychain", account)
				}
			}
			cfg, _ := persistent.LoadConfig(rig.home, "assistant")
			if _, ok := persistent.MessengerOf(cfg, kind); ok {
				t.Fatal("the config still has it")
			}
			if k.Relay {
				if v.Messengers.Note == "" || !strings.Contains(v.Messengers.Note, "could not be told") {
					t.Fatalf("a relay that could not be reached went unsaid: %q", v.Messengers.Note)
				}
				noneOf(t, "the note", v.Messengers.Note, docSecret, bindingSecret)
			} else if v.Messengers.Note != "" {
				t.Fatalf("a note for a kind with no relay: %q", v.Messengers.Note)
			}
			b, _ = json.Marshal(v)
			noneOf(t, "the view after removal", string(b), docSecret, bindingSecret)
			noneOf(t, "the events", rig.emittedText(), docSecret, bindingSecret)
		})
	}
	noneOf(t, "the log", logs.String(), "DOCUMENT-SECRET-0001", "BINDING-TOKEN-SECRET-0002")
}

// Removing a relay messenger tells the real relay the pairing is over, with
// the binding token, then deletes the document and the token.
func TestRemovingARelayMessengerTellsTheRelayAndDeletesTheBinding(t *testing.T) {
	relay := startTestRelay(t, "laptop")
	rig, _, keys := newMessengerRig(t)
	rig.p.messengerAPI = relay.api()
	pickFileAt(rig, writeChosen(t, "pairing.json", relay.docs["laptop"]))
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err != nil {
		t.Fatal(err)
	}
	const bindingSecret = "BINDING-TOKEN-SECRET-0003"
	bindingAccount := persistent.MessengerBindingAccount("assistant", "sms")
	if err := keys.Set(bindingAccount, `{"id":"b9","token":"`+bindingSecret+`"}`); err != nil {
		t.Fatal(err)
	}
	c, _ := persistent.LoadConfig(rig.home, "assistant")
	c.Messengers[0].Peer = &persistent.MessengerPeer{Sender: "b9", Chat: "b9", Paired: time.Now().UTC()}
	if err := persistent.SaveConfig(rig.home, "assistant", c); err != nil {
		t.Fatal(err)
	}
	v, err := rig.p.RemoveMessenger("assistant", "sms")
	if err != nil {
		t.Fatal(err)
	}
	if v.Messengers.Note != "" {
		t.Fatalf("the relay was reachable, and the note says %q", v.Messengers.Note)
	}
	for _, account := range []string{persistent.MessengerKeychainAccount("assistant", "sms"), bindingAccount} {
		if _, err := keys.Get(account); err == nil {
			t.Errorf("%s is still in the keychain", account)
		}
	}
	b, _ := json.Marshal(v)
	noneOf(t, "the view", string(b), bindingSecret)
	noneOf(t, "the events", rig.emittedText(), bindingSecret)
}

// The Pub/Sub kind: the key file is chosen in the picker and the subscription
// typed. The service account's key reaches the keychain only.
func TestGoogleChatOverPubSubIsSetUpFromAKeyFile(t *testing.T) {
	const sub = "projects/home-project/subscriptions/chat-events"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	keyFile, _ := json.Marshal(map[string]string{"type": "service_account", "client_email": "chat-app@home-project.iam.gserviceaccount.com", "private_key": pemKey, "private_key_id": "key-id-SECRET-77"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
		case "/v1/" + sub:
			_, _ = w.Write([]byte(`{"name":"` + sub + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	logs := logsOf(t)
	rig, _, keys := newMessengerRig(t)
	rig.p.messengerAPI = srv.URL
	account := persistent.MessengerKeychainAccount("assistant", "googlechat-pubsub")
	secrets := []string{pemKey, "key-id-SECRET-77", strings.ReplaceAll(strings.TrimSpace(pemKey), "\n", `\n`)}

	// A subscription that is not one, and a file that is not a key.
	pickFileAt(rig, writeChosen(t, "key.json", string(keyFile)))
	if _, err := rig.p.AddPubSubMessenger("assistant", "chat-events"); err == nil {
		t.Fatal("a subscription's short name was taken")
	}
	hostile := "KEY-FILE-TEXT-" + strings.Repeat("Q", 20)
	pickFileAt(rig, writeChosen(t, "key.json", `{"type":"service_account","private_key":"`+hostile+`"}`))
	_, err = rig.p.AddPubSubMessenger("assistant", sub)
	if err == nil {
		t.Fatal("a key file that is not a key was taken")
	}
	noneOf(t, "its error", err.Error(), hostile)
	pickFileAt(rig, writeChosen(t, "key.json", hostile))
	_, err = rig.p.AddPubSubMessenger("assistant", sub)
	if err == nil {
		t.Fatal("text that is not JSON was taken")
	}
	noneOf(t, "its error", err.Error(), hostile)
	if _, err := keys.Get(account); err == nil {
		t.Fatal("a refused key was kept")
	}
	// The key is pasted instead of chosen: refused.
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "googlechat-pubsub", Token: string(keyFile)}); err == nil {
		t.Fatal("a key went through the form")
	}
	// A cancel changes nothing.
	pickFileAt(rig, "")
	if v, err := rig.p.AddPubSubMessenger("assistant", sub); err != nil || v != nil {
		t.Fatalf("a cancelled picker: %v, %+v", err, v)
	}

	pickFileAt(rig, writeChosen(t, "key.json", string(keyFile)))
	v, err := rig.p.AddPubSubMessenger("assistant", " "+sub+" ")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := keys.Get(account)
	if err != nil || !strings.Contains(kept, sub) {
		t.Fatalf("the keychain: %v", err)
	}
	m := messengerOf(v, "googlechat-pubsub")
	if m == nil || m.Account != "chat-app@home-project.iam.gserviceaccount.com" || !m.On || m.Paired {
		t.Fatalf("the messenger: %+v", m)
	}
	if !strings.Contains(m.PairHint, "Chat app") {
		t.Fatalf("its pairing words: %q", m.PairHint)
	}
	var kind *PersistentMessengerKindView
	for i := range v.Messengers.Kinds {
		if v.Messengers.Kinds[i].Kind == "googlechat-pubsub" {
			kind = &v.Messengers.Kinds[i]
		}
	}
	if kind == nil || kind.Fields != "pubsub" || kind.Docs != "https://docs.secureagentry.net/agentry/messenger-googlechat-pubsub/" {
		t.Fatalf("the kind: %+v", kind)
	}
	// This kind pairs with a code of this app's own, as the CLI does.
	pair, err := rig.p.PairMessenger("assistant", "googlechat-pubsub")
	if err != nil || len(strings.NewReplacer(" ", "", "-", "").Replace(pair.Code)) != 8 {
		t.Fatalf("the pairing: %+v, %v", pair, err)
	}
	b, _ := json.Marshal(v)
	noneOf(t, "the view", string(b), secrets...)
	noneOf(t, "the events", rig.emittedText(), secrets...)
	noneOf(t, "the log", logs.String(), secrets...)
	noneOf(t, "the agreement's text", strings.Join(rig.dialogs(), "\n"), secrets...)
	raw, _ := os.ReadFile(filepath.Join(rig.home, "agents", "assistant", "config.yaml"))
	noneOf(t, "the config", string(raw), secrets...)
	if d := rig.dialogs(); len(d) == 0 || !strings.Contains(d[len(d)-1], "Pub/Sub") {
		t.Errorf("the agreement asked: %q", d)
	}
}

// A file larger than a pairing document or a key file is refused, and so is
// a directory, without being read whole.
func TestAChosenFileMustBeASmallRegularFile(t *testing.T) {
	rig, _, _ := newMessengerRig(t)
	big := writeChosen(t, "big.json", `{"x":"`+strings.Repeat("a", persistent.MaxSecretBytes+10)+`"}`)
	for _, path := range []string{big, t.TempDir()} {
		pickFileAt(rig, path)
		if _, err := rig.p.AddRelayMessenger("assistant", "teams"); err == nil {
			t.Fatalf("%q was taken", path)
		}
		if _, err := rig.p.AddPubSubMessenger("assistant", "projects/home-project/subscriptions/chat-events"); err == nil {
			t.Fatalf("%q was taken", path)
		}
	}
}

// A note about the relay never carries a secret or a control character, and
// is cut short.
func TestTheRelayNoteTakesSecretsAndControlCharactersOut(t *testing.T) {
	got := withoutSecrets("refused \x1b[31mTOKEN-ABC\x1b[0m for KEY-XYZ\nline two "+strings.Repeat("x", 400), "TOKEN-ABC", "KEY-XYZ", "")
	noneOf(t, "the note", got, "TOKEN-ABC", "KEY-XYZ", "\x1b", "\n")
	if len([]rune(got)) > 201 || !strings.Contains(got, "(withheld)") {
		t.Fatalf("the note: %q", got)
	}
}
