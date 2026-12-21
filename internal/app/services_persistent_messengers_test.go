package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blaktron/agentry-cli/pkg/runner/persistent"
)

const (
	botToken  = "123456:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	botToken2 = "654321:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
)

// telegramFake is a Telegram Bot API for the card to ask: it knows the bots
// of its tokens, and records what is sent.
type telegramFake struct {
	srv  *httptest.Server
	mu   sync.Mutex
	bots map[string]int64
	sent []string
}

func newTelegramFake(t *testing.T) *telegramFake {
	t.Helper()
	f := &telegramFake{bots: map[string]int64{botToken: 4242, botToken2: 4343}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
		f.mu.Lock()
		defer f.mu.Unlock()
		id, known := f.bots[parts[0]]
		if len(parts) != 2 || !known {
			_, _ = io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
			return
		}
		switch parts[1] {
		case "getMe":
			_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"id":%d,"is_bot":true,"first_name":"Helper","username":"helper%d_bot"}}`, id, id)
		case "sendMessage":
			b, _ := io.ReadAll(r.Body)
			f.sent = append(f.sent, string(b))
			_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1}}`)
		default:
			_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func messengerOf(v *PersistentAgentView, kind string) *PersistentMessengerView {
	if v.Messengers == nil {
		return nil
	}
	for i := range v.Messengers.Messenger {
		if v.Messengers.Messenger[i].Kind == kind {
			return &v.Messengers.Messenger[i]
		}
	}
	return nil
}

func newMessengerRig(t *testing.T) (*persistentRig, *telegramFake, *memSecrets) {
	t.Helper()
	rig := newPersistentRig(t)
	keys := &memSecrets{}
	rig.p.secrets = keys
	tg := newTelegramFake(t)
	rig.p.messengerAPI = tg.srv.URL
	return rig, tg, keys
}

// TestTheMessengersCardAddsAKeptCredential: a new Assistant has the card with
// every kind and no messenger; the Desktop-only Main has none. Adding Telegram
// asks the service about the token before anything is kept, keeps it in the
// keychain under the CLI's own name once the agreement is given, turns the
// roster entry on and never sends the token back to the page; a service that
// refuses the token, or an agreement that is refused, keeps nothing.
func TestTheMessengersCardAddsAKeptCredential(t *testing.T) {
	rig, _, keys := newMessengerRig(t)
	v, err := rig.p.Get("assistant")
	if err != nil {
		t.Fatal(err)
	}
	if v.Messengers == nil || len(v.Messengers.Kinds) != 4 || len(v.Messengers.Messenger) != 0 {
		t.Fatalf("a new Assistant's card: %+v", v.Messengers)
	}
	for _, k := range v.Messengers.Kinds {
		if len(k.Steps) == 0 || k.Note == "" || k.Fields == "" {
			t.Errorf("kind %s has no words: %+v", k.Kind, k)
		}
	}
	account := persistent.MessengerKeychainAccount("assistant", "telegram")

	// The service does not know the token.
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: "999999:" + strings.Repeat("C", 35)}); err == nil {
		t.Fatal("a token the service refuses was taken")
	}
	if _, err := keys.Get(account); err == nil {
		t.Fatal("a refused token was kept")
	}
	// A token that is not shaped like one never reaches the service.
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: "not a token"}); err == nil {
		t.Fatal("a malformed token was taken")
	}
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "signal", Token: botToken}); err == nil {
		t.Fatal("a kind the build does not know was taken")
	}

	// The agreement is refused.
	rig.answer = false
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err == nil {
		t.Fatal("an unagreed messenger was added")
	}
	if _, err := keys.Get(account); err == nil {
		t.Fatal("an unagreed token stayed in the keychain")
	}
	if v, _ = rig.p.Get("assistant"); messengerOf(v, "telegram") != nil {
		t.Fatal("an unagreed messenger is on the card")
	}

	rig.answer = true
	if v, err = rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: " " + botToken + "\n"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := keys.Get(account); got != botToken {
		t.Fatalf("the keychain holds %q", got)
	}
	m := messengerOf(v, "telegram")
	if m == nil || m.Account != "@helper4242_bot" || !m.On || m.Paired || m.Entry != "messenger:telegram" {
		t.Fatalf("the messenger: %+v", m)
	}
	if m.State != "Not paired: nobody can reach the agent yet" || m.Tone != "attention" {
		t.Fatalf("its state: %q (%s)", m.State, m.Tone)
	}
	if !v.Messengers.Kinds[0].Added {
		t.Fatalf("the kind is not marked added: %+v", v.Messengers.Kinds[0])
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "AAAAAAAA") {
		t.Fatal("the view carries the token")
	}
	if d := rig.dialogs(); len(d) == 0 || !strings.Contains(d[len(d)-1], "Telegram") {
		t.Errorf("the agreement asked: %q", d)
	}
	// The roster draws the messenger on its own card, which a switch changes.
	found := false
	for _, e := range v.Roster {
		found = found || e.ID == "messenger:telegram"
	}
	if !found {
		t.Error("the roster has no messenger:telegram entry")
	}
}

// TestOneMessengerAccountReachesOneAgent: the bot an agent has is refused to
// a second agent, with nothing kept for it.
func TestOneMessengerAccountReachesOneAgent(t *testing.T) {
	rig, _, keys := newMessengerRig(t)
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err != nil {
		t.Fatal(err)
	}
	_, err := rig.p.AddMessenger("coder", PersistentMessengerForm{Kind: "telegram", Token: botToken})
	if err == nil || !strings.Contains(err.Error(), "one bot reaches one agent") {
		t.Fatalf("a second agent took the bot: %v", err)
	}
	if _, err := keys.Get(persistent.MessengerKeychainAccount("coder", "telegram")); err == nil {
		t.Fatal("the refused agent kept the token")
	}
	if _, err := rig.p.AddMessenger("coder", PersistentMessengerForm{Kind: "telegram", Token: botToken2}); err != nil {
		t.Fatalf("a bot of its own: %v", err)
	}
}

// TestAMessengerIsPairedThenTestedAndSwitched: the pairing code is returned
// once and only its digest is kept; the test message reaches the paired chat
// and says no account is paired before that; the switch goes through the
// roster and asks when it turns the messenger on; the policy's refusal is
// drawn and stops an add.
func TestAMessengerIsPairedThenTestedAndSwitched(t *testing.T) {
	rig, tg, _ := newMessengerRig(t)
	if _, err := rig.p.PairMessenger("assistant", "telegram"); err == nil {
		t.Fatal("a pairing opened for a messenger the agent does not have")
	}
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err != nil {
		t.Fatal(err)
	}
	words, err := rig.p.TestMessenger("assistant", "telegram")
	if err != nil || !strings.Contains(words, "No account is paired") || len(tg.sent) != 0 {
		t.Fatalf("a test before pairing: %q, %v, sent %v", words, err, tg.sent)
	}

	pair, err := rig.p.PairMessenger("assistant", "telegram")
	if err != nil {
		t.Fatal(err)
	}
	plain := strings.NewReplacer(" ", "", "-", "").Replace(pair.Code)
	if len(plain) != 8 || pair.Hint == "" {
		t.Fatalf("the pairing: %+v", pair)
	}
	until, err := time.Parse(time.RFC3339, pair.Until)
	if err != nil || time.Until(until) < 9*time.Minute || time.Until(until) > 11*time.Minute {
		t.Fatalf("the code is valid until %v (%v)", pair.Until, err)
	}
	v, _ := rig.p.Get("assistant")
	m := messengerOf(v, "telegram")
	if m == nil || !m.Pairing || m.State != "Waiting for the code" {
		t.Fatalf("while pairing: %+v", m)
	}
	cfg, _ := os.ReadFile(filepath.Join(rig.home, "agents", "assistant", "config.yaml"))
	if len(cfg) > 0 && strings.Contains(string(cfg), plain) {
		t.Fatal("the config keeps the code itself")
	}
	if b, _ := json.Marshal(v); strings.Contains(string(b), plain) {
		t.Fatal("the view keeps the code after it was shown")
	}

	// The person's own account sends the code: the supervisor records it.
	c, _ := persistent.LoadConfig(rig.home, "assistant")
	c.Messengers[0].Peer = &persistent.MessengerPeer{Sender: "77", Chat: "77", Paired: time.Now()}
	c.Messengers[0].Pairing = nil
	if err := persistent.SaveConfig(rig.home, "assistant", c); err != nil {
		t.Fatal(err)
	}
	if words, err = rig.p.TestMessenger("assistant", "telegram"); err != nil || !strings.Contains(words, "Sent a test message") {
		t.Fatalf("a test after pairing: %q, %v", words, err)
	}
	if len(tg.sent) != 1 || !strings.Contains(tg.sent[0], `"chat_id":"77"`) || !strings.Contains(tg.sent[0], "The agent did not write this") {
		t.Fatalf("the test message: %v", tg.sent)
	}
	v, _ = rig.p.Get("assistant")
	if m = messengerOf(v, "telegram"); !m.Paired || m.PairedAt == "" || m.State != "Paired; connects while the agent runs" {
		t.Fatalf("paired: %+v", m)
	}

	// Off, then on again, which asks again.
	off := false
	if v, err = rig.p.Configure("assistant", PersistentChange{Switch: &PersistentSwitch{ID: "messenger:telegram", On: off}}); err != nil {
		t.Fatal(err)
	}
	if m = messengerOf(v, "telegram"); m.On || m.State != "Off" || m.Tone != "off" {
		t.Fatalf("switched off: %+v", m)
	}
	if v, err = rig.p.Configure("assistant", PersistentChange{Switch: &PersistentSwitch{ID: "messenger:telegram", On: true}}); err != nil {
		t.Fatal(err)
	}
	if m = messengerOf(v, "telegram"); !m.On {
		t.Fatalf("switched on: %+v", m)
	}

	// The runner policy refuses the kind: the card says so, and nothing is added.
	rig.p.messengerAllowed = func(string) (bool, string) { return false, "the policy allows no messenger" }
	v, _ = rig.p.Get("assistant")
	if m = messengerOf(v, "telegram"); m.Refused == "" || m.Tone != "failed" || !strings.HasPrefix(m.State, "Refused: ") {
		t.Fatalf("refused: %+v", m)
	}
	if _, err := rig.p.AddMessenger("coder", PersistentMessengerForm{Kind: "telegram", Token: botToken2}); err == nil {
		t.Fatal("the policy's refusal did not stop the add")
	}
}

// TestAMessengerShowsTheConnectionOfARunningAgent: a running agent's status
// gives each messenger's connection, which the card words; a connection that
// failed is drawn as failed.
func TestAMessengerShowsTheConnectionOfARunningAgent(t *testing.T) {
	rig, _, _ := newMessengerRig(t)
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err != nil {
		t.Fatal(err)
	}
	c, _ := persistent.LoadConfig(rig.home, "assistant")
	c.Messengers[0].Peer = &persistent.MessengerPeer{Sender: "77", Chat: "77", Paired: time.Now()}
	_ = persistent.SaveConfig(rig.home, "assistant", c)
	if _, err := rig.p.SetEnabled("assistant", true); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.p.Start("assistant"); err != nil {
		t.Fatal(err)
	}
	for connection, want := range map[string][2]string{
		persistent.MessengerConnected:                  {"Connected", "on"},
		persistent.MessengerConnecting:                 {"Connecting…", "busy"},
		"the service refused the account's credential": {"the service refused the account's credential", "failed"},
	} {
		rig.agent.mu.Lock()
		rig.agent.messengers = []persistent.MessengerState{{Kind: "telegram", Connection: connection}}
		rig.agent.mu.Unlock()
		v, err := rig.p.Get("assistant")
		if err != nil {
			t.Fatal(err)
		}
		if m := messengerOf(v, "telegram"); m == nil || m.State != want[0] || m.Tone != want[1] {
			t.Errorf("%q: %+v, want %v", connection, m, want)
		}
	}
}

// TestRemovingAMessengerClearsItsKeptCredential: the entry and the keychain
// are both gone, and the account is not the agent's any more.
func TestRemovingAMessengerClearsItsKeptCredential(t *testing.T) {
	rig, _, keys := newMessengerRig(t)
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err != nil {
		t.Fatal(err)
	}
	v, err := rig.p.RemoveMessenger("assistant", "telegram")
	if err != nil {
		t.Fatal(err)
	}
	if messengerOf(v, "telegram") != nil || v.Messengers.Kinds[0].Added {
		t.Fatalf("still on the card: %+v", v.Messengers)
	}
	if _, err := keys.Get(persistent.MessengerKeychainAccount("assistant", "telegram")); err == nil {
		t.Fatal("the credential is still in the keychain")
	}
	if _, err := rig.p.AddMessenger("coder", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err != nil {
		t.Fatalf("the freed bot was refused: %v", err)
	}
}

// TestTheSlackManifestAndFormsCarryNothingSecret: the manifest is the CLI's,
// named as asked; a Slack form needs both tokens.
func TestTheSlackManifestAndFormsCarryNothingSecret(t *testing.T) {
	rig, _, keys := newMessengerRig(t)
	if m := rig.p.MessengerManifest("Helper"); !strings.Contains(m, "Helper") || !strings.Contains(m, "socket_mode_enabled") {
		t.Fatalf("manifest: %q", m)
	}
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "slack", BotToken: "xoxb-1111-2222-" + strings.Repeat("a", 24)}); err == nil {
		t.Fatal("a Slack app with one token was taken")
	}
	if _, err := keys.Get(persistent.MessengerKeychainAccount("assistant", "slack")); err == nil {
		t.Fatal("half a credential was kept")
	}
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "matrix", Homeserver: "http://matrix.example.org", Token: "syt_" + strings.Repeat("a", 30)}); err == nil {
		t.Fatal("a homeserver without TLS was taken")
	}
}
