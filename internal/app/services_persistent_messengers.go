package app

// The Messengers card of a persistent agent's Configuration: the messaging
// accounts the person talks to the agent from, away from this computer. The
// person adds one with its credential typed in a password field, which goes
// into the system keychain and never comes back to the page; pairs their own
// account with a code shown here; sends a test message; switches the
// messenger on or off through the roster (which asks first, in the native
// dialog, as any widening does); and removes it. The same steps as
// `agentry agent messenger`, over the same config and keychain entries.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/blaktron/agentry-cli/pkg/managed"
	"github.com/blaktron/agentry-cli/pkg/runner/persistent"
	"github.com/blaktron/agentry-cli/pkg/runner/policy"
	"github.com/blaktron/agentry-cli/runnerimage/messenger"
	"github.com/zalando/go-keyring"
)

// PersistentMessengerView is one messenger the agent has, as the card shows
// it: never its credential.
type PersistentMessengerView struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Account is the account's name on the service; Server a Matrix
	// account's homeserver.
	Account string `json:"account"`
	Server  string `json:"server,omitempty"`
	// Relay says the code that pairs it is made by the person's own relay,
	// not by this app.
	Relay bool `json:"relay,omitempty"`
	// Entry is its roster entry, which the on/off switch changes.
	Entry string `json:"entry"`
	On    bool   `json:"on"`
	// Paired says a person is paired, since PairedAt; Pairing says a code is
	// taken until PairingUntil.
	Paired       bool   `json:"paired"`
	PairedAt     string `json:"pairedAt,omitempty"`
	Pairing      bool   `json:"pairing"`
	PairingUntil string `json:"pairingUntil,omitempty"`
	// Connection is the messenger's state while the agent runs (connecting,
	// connected, or why it is not); empty while the agent is stopped.
	Connection string `json:"connection,omitempty"`
	// Refused is why the runner policy does not let it run.
	Refused string `json:"refused,omitempty"`
	// State is the card's one line of state: refused, off, not paired,
	// waiting for the code, the connection, or stopped.
	State string `json:"state"`
	// Tone is State's colour: on, off, attention or failed.
	Tone string `json:"tone"`
	// PairHint says where the code is sent from.
	PairHint string `json:"pairHint"`
}

// PersistentMessengerKindView is a messenger the person can add: what it
// asks for and how to make the account, in words.
type PersistentMessengerKindView struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Account names what the agent uses there: bot, app or account.
	Account string `json:"account"`
	// Fields is what the form asks: "token", "slack" (the app-level and the
	// bot's tokens), "matrix" (a homeserver, then a password and user or
	// an access token), "link" (no credential: a device is linked by
	// scanning a code), "relay" (a pairing document the relay made, chosen
	// as a file) or "pubsub" (a subscription's name and a service account's
	// key file, chosen as a file).
	Fields string `json:"fields"`
	// Steps make the account, in order.
	Steps []string `json:"steps"`
	// Note is what the person should know first: what the service can read.
	Note string `json:"note"`
	// Docs is the page of the docs site that sets the service up, for a
	// kind that needs something made outside Agentry first.
	Docs string `json:"docs,omitempty"`
	// Added says the agent has one already, so adding sets its credential
	// again.
	Added bool `json:"added"`
}

// PersistentMessengersView is the card: the kinds the agent takes and the
// messengers it has. Nil for an agent that takes none.
type PersistentMessengersView struct {
	Kinds     []PersistentMessengerKindView `json:"kinds"`
	Messenger []PersistentMessengerView     `json:"messengers"`
	// Note is something the person should read after a removal: the relay
	// could not be told that the pairing is over. Empty in every other view.
	Note string `json:"note,omitempty"`
}

// PersistentMessengerForm is what the Add form sends: the kind and what its
// credential is made of. Every secret travels inward only.
type PersistentMessengerForm struct {
	Kind string `json:"kind"`
	// Token is a Telegram or Discord token, or a Matrix access token.
	Token string `json:"token,omitempty"`
	// AppToken and BotToken are a Slack app's two tokens (xapp-, xoxb-).
	AppToken string `json:"appToken,omitempty"`
	BotToken string `json:"botToken,omitempty"`
	// Homeserver, User and Password are a Matrix account: Agentry signs in
	// once and keeps the access token, never the password.
	Homeserver string `json:"homeserver,omitempty"`
	User       string `json:"user,omitempty"`
	Password   string `json:"password,omitempty"`
}

// PersistentPairingView is a pairing code, shown once: only its digest is
// kept.
type PersistentPairingView struct {
	Code  string `json:"code"`
	Until string `json:"until"`
	// Hint says where to send it from.
	Hint string `json:"hint"`
}

// The words each kind's set-up is shown in.
var messengerSteps = map[string][]string{
	messenger.KindTelegram: {
		"In Telegram, open @BotFather, send /newbot and choose a name and a username ending in \"bot\".",
		"BotFather answers with the bot's token. Paste it here.",
	},
	messenger.KindDiscord: {
		"In Discord's developer portal (discord.com/developers), make an application. On its Bot page, reset and copy the bot's token.",
		"On its Installation page, add the bot to a server of yours (scope bot, no permission), so you can open a direct message with it.",
		"Paste the token here.",
	},
	messenger.KindSlack: {
		"Choose Show the app manifest below, copy it, and at api.slack.com/apps create an app from it and install it.",
		"Copy the bot's token (xoxb-, under OAuth & Permissions) and make an app-level token with connections:write (xapp-, under Basic Information).",
		"Paste both here.",
	},
	messenger.KindSignal: {
		"Make a Signal account for the agent, on a spare number, and keep a phone signed in to it. Use an account of its own, not yours: a linked device does not read a chat with yourself.",
		"Choose Link a device. Agentry shows a code and waits for the phone for five minutes.",
		"On the phone signed in to the agent's account, open Signal, then Settings, Linked devices, Link new device, and scan the code. Or open the link under it on that phone.",
	},
	messenger.KindTeams:      relaySteps("an Azure Bot app for Teams"),
	messenger.KindGoogleChat: relaySteps("a Chat app in your Google Cloud project"),
	messenger.KindSMS:        relaySteps("a Twilio number"),
	messenger.KindGoogleChatPubSub: {
		"In your Google Cloud project, make a Chat app that publishes to a Pub/Sub topic, a pull subscription of that topic, and a service account with the Pub/Sub Subscriber role on the subscription.",
		"Download a JSON key for the service account, a file such as key.json.",
		"Type the subscription's name, as projects/<project>/subscriptions/<name>, and choose the key file.",
	},
	messenger.KindMatrix: {
		"Make an account for the agent, on your homeserver or another.",
		"Give its homeserver's address and the account's user id and password: Agentry signs in once and keeps the session's access token, never the password. Or paste an access token instead.",
		"Start a direct chat with that account, with encryption off: the agent's account holds no encryption keys, so it cannot read an encrypted chat. The homeserver must be on a public address.",
	},
}

// relaySteps are the steps of a kind that reaches the agent through a relay
// the person runs, with the account the service needs.
func relaySteps(account string) []string {
	return []string{
		"Run the messenger relay at an address of your own, with " + account + ". The page linked below says how.",
		"Make a pairing document for this computer with the relay's device command, add the device to the relay and save the document to a file, such as pairing.json.",
		"Choose that file here. Agentry checks the relay's public key before it sends the relay anything, and keeps the document in your system keychain.",
	}
}

// Where each kind that needs something made outside Agentry is explained.
const (
	messengerRelayDocs  = "https://docs.secureagentry.net/agentry/messenger-relay/"
	messengerPubSubDocs = "https://docs.secureagentry.net/agentry/messenger-googlechat-pubsub/"
)

// messengerDocs is the docs page of a kind that needs one, or "".
func messengerDocs(k messenger.Kind) string {
	switch {
	case k.Relay:
		return messengerRelayDocs
	case k.Name == messenger.KindGoogleChatPubSub:
		return messengerPubSubDocs
	}
	return ""
}

// messengerNote is what the service can read of the conversation.
func messengerNote(k messenger.Kind) string {
	if k.Relay {
		who, cost := "Microsoft", ""
		switch k.Name {
		case messenger.KindGoogleChat:
			who = "Google"
		case messenger.KindSMS:
			who = "Twilio and your phone's carrier"
			cost = " Your carrier or plan may charge for each message."
		}
		return k.Title + " messages pass through the relay you run, which can read them and keeps none. " + who + " can read them too, and none of it is encrypted end to end. Whoever holds the relay's key can also send the agent messages as if they were you. Text only, in direct messages." + cost
	}
	if k.Name == messenger.KindGoogleChatPubSub {
		return "Google carries these messages from your own Chat app through a Pub/Sub subscription of your project, and can read them. Anyone who may publish to that topic can also send the agent messages as if they were you. Text only, in direct messages."
	}
	if k.Sidecar {
		return k.Title + " encrypts the conversation end to end. It runs in a container of its own and needs a container engine on an amd64 computer."
	}
	if k.EndToEnd {
		return k.Title + " encrypts the conversation end to end."
	}
	return k.Title + " does not encrypt a bot's conversation end to end, so it can read this one."
}

// messengerFields is what a kind's add form asks.
func messengerFields(k messenger.Kind) string {
	if k.Sidecar {
		return "link"
	}
	if k.Relay {
		return "relay"
	}
	switch k.Name {
	case messenger.KindGoogleChatPubSub:
		return "pubsub"
	case messenger.KindSlack:
		return "slack"
	case messenger.KindMatrix:
		return "matrix"
	}
	return "token"
}

// messengerPairHint says where the person sends the pairing code from.
func messengerPairHint(k messenger.Kind, name string) string {
	switch k.Name {
	case messenger.KindDiscord:
		return "From your own Discord account, open a direct message with " + name + " (from its profile, in a server you share) and send"
	case messenger.KindSlack:
		return "In Slack, open " + name + " under Apps, and in its Messages tab send"
	case messenger.KindMatrix:
		return "From your own Matrix account, start a direct chat with " + name + ", with encryption off, and send"
	case messenger.KindSignal:
		return "From your own Signal account, which must not be the one " + name + " is linked to (Signal has no chat with oneself that a linked device reads: use a number of its own for the agent), open a chat with " + name + " and send"
	case messenger.KindGoogleChatPubSub:
		return "In Google Chat, open a direct message with your Chat app and send"
	case messenger.KindTeams:
		return "In Teams, open a chat with your bot and send"
	case messenger.KindGoogleChat:
		return "In Google Chat, open a direct message with your Chat app and send"
	case messenger.KindSMS:
		return "From your own phone, send a text message to your Twilio number that says"
	}
	return "From your own " + k.Title + " account, send " + name
}

// setUpHere are the kinds the CLI marks as set up from a terminal alone
// that this app sets up itself: a pairing document or a key file is chosen
// in the native file picker, never typed or pasted. A kind marked so that is
// not here is not offered, whatever the CLI adds next.
var setUpHere = map[string]bool{
	messenger.KindTeams:            true,
	messenger.KindGoogleChat:       true,
	messenger.KindSMS:              true,
	messenger.KindGoogleChatPubSub: true,
}

// canSetUp says the card can add a messenger of kind k.
func canSetUp(k messenger.Kind) bool { return !k.TerminalOnly || setUpHere[k.Name] }

// knownMessengers are the messengers this build's CLI knows, in its order.
func knownMessengers() []messenger.Kind {
	var out []messenger.Kind
	for _, name := range messenger.Names() {
		if k, ok := messenger.Lookup(name); ok {
			out = append(out, k)
		}
	}
	return out
}

// offeredMessengers are the kinds of ks the card offers: the ones it can set
// up. A messenger of another kind that was added in a terminal still shows
// in the agent's list and is removed from there.
func offeredMessengers(ks []messenger.Kind) []messenger.Kind {
	var out []messenger.Kind
	for _, k := range ks {
		if canSetUp(k) {
			out = append(out, k)
		}
	}
	return out
}

// messengerPolicy is the runner policy's judgement of a messenger kind,
// allowing it where the policy cannot be read.
func (p *PersistentAPI) messengerPolicy(home string) func(string) (bool, string) {
	if p.messengerAllowed != nil {
		return p.messengerAllowed
	}
	pol, _, err := policy.Load(policy.PathIn(home))
	if err != nil {
		pol = policy.Default()
	}
	return managed.Hold(pol).MessengerAllowed
}

// messengersView is the agent's Messengers card, nil for an agent that
// takes none. A running agent's connection states come from its status.
func (p *PersistentAPI) messengersView(a persistent.Agent, cfg persistent.Config, home string, live []persistent.MessengerState) *PersistentMessengersView {
	if !a.TakesMessengers() {
		return nil
	}
	v := &PersistentMessengersView{Kinds: []PersistentMessengerKindView{}, Messenger: []PersistentMessengerView{}}
	for _, k := range offeredMessengers(knownMessengers()) {
		_, added := persistent.MessengerOf(cfg, k.Name)
		v.Kinds = append(v.Kinds, PersistentMessengerKindView{Kind: k.Name, Title: k.Title, Account: k.Account, Fields: messengerFields(k), Steps: messengerSteps[k.Name], Note: messengerNote(k), Docs: messengerDocs(k), Added: added})
	}
	for _, m := range persistent.Messengers(a, cfg, p.messengerPolicy(home)) {
		for _, l := range live {
			if l.Kind == m.Kind {
				m.Connection = l.Connection
			}
		}
		k, _ := messenger.Lookup(m.Kind)
		mv := PersistentMessengerView{
			Kind: m.Kind, Title: m.Title, Account: m.Name, Server: m.Server, Relay: k.Relay, Entry: m.Entry, On: m.On,
			Paired: m.Paired, Pairing: m.Pairing, Connection: m.Connection, Refused: m.Refused,
			PairHint: messengerPairHint(k, m.Name),
		}
		if mv.Account == "" {
			mv.Account = m.Account
		}
		if m.Paired {
			mv.PairedAt = m.PairedAt.Format(time.RFC3339)
		}
		if m.Pairing {
			mv.PairingUntil = m.PairingUntil.Format(time.RFC3339)
		}
		mv.State, mv.Tone = messengerState(mv)
		v.Messenger = append(v.Messenger, mv)
	}
	return v
}

// messengerState is the one line of a messenger's state and its tone. The
// policy's refusal comes first, then the switch, then pairing: an unpaired
// messenger answers nobody.
func messengerState(m PersistentMessengerView) (string, string) {
	switch {
	case m.Refused != "":
		return "Refused: " + m.Refused, "failed"
	case !m.On:
		return "Off", "off"
	case !m.Paired && m.Pairing:
		return "Waiting for the code", "attention"
	case !m.Paired:
		return "Not paired: nobody can reach the agent yet", "attention"
	case m.Connection == "":
		return "Paired; connects while the agent runs", "busy"
	case m.Connection == persistent.MessengerConnected:
		return "Connected", "on"
	case m.Connection == persistent.MessengerConnecting:
		return "Connecting…", "busy"
	}
	return m.Connection, "failed"
}

// messengerAgent is the agent named, if it takes messengers, once a start of
// it under way has ended.
func (p *PersistentAPI) messengerAgent(name string) (persistent.Agent, error) {
	a, err := p.agent(name)
	if err != nil {
		return persistent.Agent{}, err
	}
	if !a.TakesMessengers() {
		return persistent.Agent{}, fmt.Errorf("the %s takes no messenger", a.Title)
	}
	if err := p.waitStart(a.Name); err != nil {
		return persistent.Agent{}, err
	}
	return a, nil
}

// messengerKind is the kind named, if it is one this build knows.
func messengerKind(kind string) (messenger.Kind, error) {
	k, ok := messenger.Lookup(kind)
	if !ok {
		return k, fmt.Errorf("%q is not a messenger Agentry knows (%s)", kind, strings.Join(messenger.Names(), ", "))
	}
	return k, nil
}

// messengerCredential is the credential a form carries, in the shape the
// CLI keeps: a Slack app's two tokens on one line, a Matrix account's access
// token (signed in for, with its password, when the form has a user), any
// other kind's one token.
func (p *PersistentAPI) messengerCredential(ctx context.Context, k messenger.Kind, f PersistentMessengerForm, server string) (string, error) {
	switch {
	case k.Name == messenger.KindSlack:
		app, bot, err := messenger.SlackTokens(strings.TrimSpace(f.AppToken) + " " + strings.TrimSpace(f.BotToken))
		if err != nil {
			return "", err
		}
		return app + " " + bot, nil
	case k.Name == messenger.KindMatrix && strings.TrimSpace(f.User) != "":
		if f.Password == "" {
			return "", errors.New("the password is empty: nothing was kept")
		}
		api := server
		if p.messengerAPI != "" {
			api = p.messengerAPI
		}
		return messenger.MatrixLogin(ctx, api, strings.TrimSpace(f.User), f.Password)
	}
	return strings.TrimSpace(f.Token), nil
}

// messengerSetUp is the agent and the kind named, once the card can set the
// kind up: a kind marked terminal-only that the card does not set up is
// refused, whatever the page sends.
func (p *PersistentAPI) messengerSetUp(name, kind string) (persistent.Agent, messenger.Kind, error) {
	a, err := p.messengerAgent(name)
	if err != nil {
		return a, messenger.Kind{}, err
	}
	k, err := messengerKind(kind)
	if err != nil {
		return a, k, err
	}
	if !canSetUp(k) {
		return a, k, fmt.Errorf("%s is set up from a terminal: agentry agent messenger add %s %s", k.Title, a.Name, k.Name)
	}
	return a, k, nil
}

// AddMessenger adds a messenger account to the agent, or sets its credential
// again. The credential is checked with its service, kept in the system
// keychain and never sent back; the roster entry, on, asks first as any
// widening does, and a refused or failed change puts the keychain back as it
// was. One account reaches one agent. A kind set up from a file has its own
// call (AddRelayMessenger, AddPubSubMessenger), so that a key never passes
// through a form.
func (p *PersistentAPI) AddMessenger(name string, f PersistentMessengerForm) (*PersistentAgentView, error) {
	a, k, err := p.messengerSetUp(name, f.Kind)
	if err != nil {
		return nil, err
	}
	switch messengerFields(k) {
	case "link":
		return nil, fmt.Errorf("%s takes no credential: link a device to the agent's %s account instead", k.Title, k.Title)
	case "relay", "pubsub":
		return nil, fmt.Errorf("%s is set up from a file: choose it with the file chooser, never paste it", k.Title)
	}
	home, err := p.home()
	if err != nil {
		return nil, err
	}
	if ok, why := p.messengerPolicy(home)(k.Name); !ok {
		return nil, fmt.Errorf("%s: %s", k.Title, why)
	}
	server := ""
	if k.NamesServer {
		server = strings.TrimRight(strings.TrimSpace(f.Homeserver), "/")
		if _, err := messenger.ServerHost(server); err != nil || !strings.HasPrefix(server, "https://") {
			if err == nil {
				err = fmt.Errorf("%q is not https://: a homeserver is reached over TLS", server)
			}
			return nil, fmt.Errorf("the homeserver: %w", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	token, err := p.messengerCredential(ctx, k, f, server)
	if err != nil {
		return nil, err
	}
	return p.keepMessenger(ctx, a, k, home, token, server)
}

// lockMessengers serialises the changes to one agent's messengers (an add, a
// replace, a removal), so that one cannot restore the keychain over another,
// and returns what releases it.
func (p *PersistentAPI) lockMessengers(agent string) func() {
	m, _ := p.messengerLocks.LoadOrStore(agent, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// windowsKeychainLimit is the most bytes Windows' credential store takes
// for one secret.
const windowsKeychainLimit = 2560

// keychainRefusal says in plain words why the keychain would not take a
// credential, or returns err as it is.
func keychainRefusal(k messenger.Kind, err error) error {
	if errors.Is(err, keyring.ErrSetDataTooBig) || strings.Contains(err.Error(), "too big") {
		return fmt.Errorf("the %s credential is too large for this computer's keychain, so nothing was saved. A smaller key file, or a shorter subscription name, may fit; otherwise add it with the command line", k.Title)
	}
	return err
}

// keepMessenger checks the credential, asks the service about it and keeps
// it for the agent: the keychain first, then the roster entry, which asks
// for agreement. Whatever goes wrong puts the keychain back as it was. The
// credential is never in an error it returns.
func (p *PersistentAPI) keepMessenger(ctx context.Context, a persistent.Agent, k messenger.Kind, home, token, server string) (*PersistentAgentView, error) {
	if token == "" {
		return nil, errors.New("the credential is empty: nothing was kept")
	}
	if err := messenger.CheckCredentialShape(k.Name, token); err != nil {
		return nil, err
	}
	if k.Relay {
		var err error
		if server, err = messenger.RelayServer(token); err != nil {
			return nil, err
		}
	}
	if err := persistent.CheckSecretValue(token); err != nil {
		return nil, err
	}
	ready, err := messenger.Check(ctx, messenger.Credential{Kind: k.Name, Token: token, Server: server}, p.messengerAPI)
	if err != nil {
		return nil, fmt.Errorf("%s did not take the credential: %w", k.Title, err)
	}
	if other := persistent.MessengerAccountOf(home, k.Name, ready.Account); other != "" && other != a.Name {
		return nil, fmt.Errorf("%s is the %s agent's %s %s: one %s reaches one agent, so make another for this one", ready.Name, other, k.Title, k.Account, k.Account)
	}
	defer p.lockMessengers(a.Name)()
	keys := p.secretStore()
	account := persistent.MessengerKeychainAccount(a.Name, k.Name)
	previous, _ := keys.Get(account)
	if runtime.GOOS == "windows" && len(token) > windowsKeychainLimit {
		return nil, keychainRefusal(k, keyring.ErrSetDataTooBig)
	}
	if err := keys.Set(account, token); err != nil {
		return nil, keychainRefusal(k, err)
	}
	m := persistent.MessengerAccount{Kind: k.Name, Account: ready.Account, Name: ready.Name, Server: server, Set: time.Now().UTC()}
	if err := p.configure(a, persistent.Change{SetMessenger: &m}); err != nil {
		if previous != "" {
			_ = keys.Set(account, previous)
		} else {
			_ = keys.Delete(account)
		}
		if errors.Is(err, errNotConfirmed) {
			return nil, errors.New("You did not agree, so nothing was saved") //nolint:staticcheck // shown to the person as a sentence
		}
		return nil, err
	}
	if k.Relay {
		// A pairing that no longer belongs to the account's device is not
		// kept: its token would only be refused.
		if c, err := persistent.LoadConfig(home, a.Name); err == nil {
			if acct, ok := persistent.MessengerOf(c, k.Name); ok && acct.Peer == nil {
				_ = keys.Delete(persistent.MessengerBindingAccount(a.Name, k.Name))
			}
		}
	}
	return p.Get(a.Name)
}

// messengerFilters are the picker's file types: the .json file the steps
// name, and every file, since the document may be saved under any name.
func messengerFilters(k messenger.Kind) []fileFilter {
	first := fileFilter{Name: "Service account key (.json)", Pattern: "*.json"}
	if k.Relay {
		first.Name = "Pairing document (.json)"
	}
	return []fileFilter{first, {Name: "All files", Pattern: "*"}}
}

// pickMessengerDocument opens the native picker for the file a kind is set
// up from; "" is a cancel.
func (p *PersistentAPI) pickMessengerDocument(k messenger.Kind) (string, error) {
	if p.pickMessengerFile != nil {
		return p.pickMessengerFile(k)
	}
	title := "Choose the service account's key file"
	if k.Relay {
		title = "Choose the pairing document your relay made for this computer"
	}
	return nativeOpenFile(p.app.ctx, pickOptions{Title: title, Filters: messengerFilters(k)})
}

// readMessengerFile is the file the person chose, as a document the CLI
// keeps: at most persistent.MaxSecretBytes, a regular file, read here and
// never sent to the page. A link the person chose is followed to the file it
// names, since they chose it in the picker. what names it in the refusals,
// which never carry the file's text.
func readMessengerFile(path, what string) (string, error) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	fi, err := os.Stat(path)
	switch {
	case err != nil:
		return "", errors.New("that file cannot be opened: choose it again")
	case fi.IsDir():
		return "", fmt.Errorf("that is a folder, not %s: choose the file", what)
	case !fi.Mode().IsRegular():
		return "", fmt.Errorf("that is not an ordinary file, so it cannot be %s: choose the file", what)
	case fi.Size() > persistent.MaxSecretBytes:
		return "", fmt.Errorf("that file is larger than %d KiB, so it is not %s: choose the file the relay or Google made", persistent.MaxSecretBytes>>10, what)
	}
	b, ok := readRegular(path, persistent.MaxSecretBytes)
	if !ok {
		return "", fmt.Errorf("that file cannot be read as %s: choose it again", what)
	}
	return string(b), nil
}

// AddRelayMessenger adds a Teams, Google Chat or SMS messenger that reaches
// the agent through the person's own relay. It opens the native picker for
// the pairing document the relay's device command made, reads the file here
// and signs in to the relay with it, which checks the relay's public key
// before the relay is sent anything. The document is a secret (it holds this
// computer's key): it goes to the keychain as the CLI keeps it and never to
// the page. A cancel changes nothing and returns no view.
func (p *PersistentAPI) AddRelayMessenger(name, kind string) (*PersistentAgentView, error) {
	a, k, err := p.messengerSetUp(name, kind)
	if err != nil {
		return nil, err
	}
	if !k.Relay {
		return nil, fmt.Errorf("%s does not go through a relay", k.Title)
	}
	home, err := p.home()
	if err != nil {
		return nil, err
	}
	if ok, why := p.messengerPolicy(home)(k.Name); !ok {
		return nil, fmt.Errorf("%s: %s", k.Title, why)
	}
	path, err := p.pickMessengerDocument(k)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil
	}
	raw, err := readMessengerFile(path, "a pairing document")
	if err != nil {
		return nil, err
	}
	var doc bytes.Buffer
	if err := json.Compact(&doc, bytes.TrimSpace([]byte(raw))); err != nil {
		return nil, errors.New("that is not a pairing document: it is the JSON the relay's device command prints")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return p.keepMessenger(ctx, a, k, home, doc.String(), "")
}

// AddPubSubMessenger adds Google Chat through the person's own Chat app and
// Pub/Sub subscription, with no relay. subscription is typed
// (projects/<project>/subscriptions/<name>); the service account's key file
// is chosen in the native picker, read here and kept in the keychain with the
// subscription's name, never sent to the page. A cancel changes nothing and
// returns no view.
func (p *PersistentAPI) AddPubSubMessenger(name, subscription string) (*PersistentAgentView, error) {
	a, k, err := p.messengerSetUp(name, messenger.KindGoogleChatPubSub)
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
	path, err := p.pickMessengerDocument(k)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil
	}
	raw, err := readMessengerFile(path, "a service account's key file")
	if err != nil {
		return nil, err
	}
	token, err := messenger.NewPubSubCredential(raw, subscription)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return p.keepMessenger(ctx, a, k, home, token, "")
}

// PairMessenger opens a pairing: a code the person sends from their own
// account on the service within PairingValidFor. Only the code's digest is
// kept; the code is returned for the card to show, and the agent takes it
// only while it runs.
func (p *PersistentAPI) PairMessenger(name, kind string) (*PersistentPairingView, error) {
	a, err := p.messengerAgent(name)
	if err != nil {
		return nil, err
	}
	k, err := messengerKind(kind)
	if err != nil {
		return nil, err
	}
	home, err := p.home()
	if err != nil {
		return nil, err
	}
	cfg, err := persistent.LoadConfig(home, a.Name)
	if err != nil {
		return nil, err
	}
	acct, ok := persistent.MessengerOf(cfg, k.Name)
	if !ok {
		return nil, fmt.Errorf("the %s has no %s messenger: add it first", a.Title, k.Title)
	}
	if k.Relay {
		return p.relayPairing(a, k, acct, home)
	}
	code, pairing, err := persistent.NewPairingCode(time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if err := p.configure(a, persistent.PairingChangeFor(k.Name, pairing)); err != nil {
		return nil, err
	}
	p.stateChanged(a.Name)
	return &PersistentPairingView{Code: persistent.FormatPairingCode(code), Until: pairing.Until.Format(time.RFC3339), Hint: messengerPairHint(k, acct.Name)}, nil
}

// requestPairOffer asks the running agent's messenger of a relay kind for
// the code its relay makes.
func (p *PersistentAPI) requestPairOffer(ctx context.Context, home, agent, kind string) (persistent.PairOffer, error) {
	if p.pairOffer != nil {
		return p.pairOffer(ctx, home, agent, kind)
	}
	return persistent.RequestPairOffer(ctx, home, agent, kind)
}

// relayPairing is the code the relay makes for a kind that pairs through
// one. The agent's messenger asks its relay, so the agent must run and be
// connected to it. The code is returned as the relay gave it: this app makes
// none of its own, and keeps none.
func (p *PersistentAPI) relayPairing(a persistent.Agent, k messenger.Kind, acct persistent.MessengerAccount, home string) (*PersistentPairingView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	offer, err := p.requestPairOffer(ctx, home, a.Name, k.Name)
	if err != nil {
		if held, _ := persistent.Held(home, a.Name); !held {
			return nil, fmt.Errorf("Start the %s first. Your relay gives a code only while the agent is running.", a.Title) //nolint:staticcheck // shown to the person as a sentence
		}
		return nil, fmt.Errorf("The %s is running, but its %s messenger has no code from your relay yet (%v). Your relay gives a code only while the agent is connected to it: try again in a moment.", a.Title, k.Title, err) //nolint:staticcheck // shown to the person as a sentence
	}
	until := time.Unix(offer.Until, 0).UTC()
	if offer.Until == 0 {
		until = time.Now().UTC().Add(persistent.PairingValidFor)
	}
	return &PersistentPairingView{Code: offer.Code, Until: until.Format(time.RFC3339), Hint: messengerPairHint(k, acct.Name)}, nil
}

// TestMessenger asks the service whether it takes the kept credential and
// sends the paired person a test message. It returns what it did, in words.
func (p *PersistentAPI) TestMessenger(name, kind string) (string, error) {
	a, err := p.messengerAgent(name)
	if err != nil {
		return "", err
	}
	k, err := messengerKind(kind)
	if err != nil {
		return "", err
	}
	home, err := p.home()
	if err != nil {
		return "", err
	}
	cfg, err := persistent.LoadConfig(home, a.Name)
	if err != nil {
		return "", err
	}
	acct, ok := persistent.MessengerOf(cfg, k.Name)
	if !ok {
		return "", fmt.Errorf("the %s has no %s messenger", a.Title, k.Title)
	}
	if k.Sidecar {
		// The linked device's store is open to one process, which is the
		// agent's: nothing else sends from it.
		return "No test message is sent: " + k.Title + "'s linked device is open to the agent alone. Start the agent and message it.", nil
	}
	token, err := p.secretStore().Get(persistent.MessengerKeychainAccount(a.Name, k.Name))
	if err != nil {
		return "", fmt.Errorf("the %s credential is not in %s (%v): add it again", k.Title, persistent.KeptIn, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if k.Relay {
		// The relay holds the pairing for the running agent, and a second
		// connection that held its token would take it: the device signs in,
		// which checks the relay's key and the device's own, and nothing is
		// sent.
		ready, err := messenger.Check(ctx, messenger.Credential{Kind: k.Name, Token: token, Server: acct.Server}, p.messengerAPI)
		if err != nil {
			return "", fmt.Errorf("the relay did not take the device: %w", err)
		}
		if ready.Account != acct.Account {
			return "", fmt.Errorf("the pairing document kept in %s is another device's: add it again", persistent.KeptIn)
		}
		return "The relay proved itself with the key you paired and took the device. No test message is sent: the relay holds the pairing for the running agent. Write to the agent from " + k.Title + " to try it.", nil
	}
	cred := messenger.Credential{Kind: k.Name, Token: token, Server: acct.Server}
	api := p.messengerAPI
	ready, err := messenger.Check(ctx, cred, api)
	if err != nil {
		return "", fmt.Errorf("%s did not take the credential: %w", k.Title, err)
	}
	if ready.Account != acct.Account {
		return "", fmt.Errorf("the credential in %s is %s's, not %s's: add it again", persistent.KeptIn, ready.Name, acct.Name)
	}
	if acct.Peer == nil {
		return k.Title + " takes the credential. No account is paired, so no test message was sent: pair yours first.", nil
	}
	host, _ := os.Hostname()
	if host == "" {
		host = "your computer"
	}
	msg := "A test from Agentry on " + host + ": this " + k.Account + " reaches you. The agent did not write this."
	if err := messenger.SendTest(ctx, cred, api, acct.Peer.Chat, msg); err != nil {
		return "", fmt.Errorf("the test message was not sent: %w", err)
	}
	return "Sent a test message to your paired " + k.Title + " account.", nil
}

// RemoveMessenger takes a messenger away from the agent, then its credential
// out of the keychain. A relay's messenger also has the relay told that the
// pairing is over, while the binding token that proves it is still held, and
// then its binding token deleted too (the keychain account
// messenger:<agent>:<kind>:binding). A relay that cannot be told does not
// stop the removal: the view's Note says so. The account itself is still the
// person's on the service.
func (p *PersistentAPI) RemoveMessenger(name, kind string) (*PersistentAgentView, error) {
	a, err := p.messengerAgent(name)
	if err != nil {
		return nil, err
	}
	// Any kind this build knows is removed, offered here or not: one added
	// in a terminal is removed on the card.
	k, err := messengerKind(kind)
	if err != nil {
		return nil, err
	}
	defer p.lockMessengers(a.Name)()
	if err := p.configure(a, persistent.Change{RemoveMessenger: k.Name}); err != nil {
		return nil, err
	}
	// The relay is told while the keychain still holds what proves the
	// pairing, and what is kept is deleted whether it was told or not.
	note := ""
	if k.Relay {
		note = p.unbindAtRelay(a.Name, k)
	}
	keys := p.secretStore()
	if err := keys.Delete(persistent.MessengerKeychainAccount(a.Name, k.Name)); err != nil {
		return nil, err
	}
	if k.Relay {
		if err := keys.Delete(persistent.MessengerBindingAccount(a.Name, k.Name)); err != nil {
			return nil, err
		}
	}
	if k.Sidecar {
		// The linked device's keys are on a volume of the container engine;
		// removing the account removes them, as the CLI's remove does.
		home, err := p.home()
		if err != nil {
			return nil, err
		}
		if err := p.removeOtherSignalStores(home, a.Name, ""); err != nil {
			return nil, fmt.Errorf("%s was removed from the agent, but the device's keys are still on the container engine (%w): remove the agent's volumes named %s* there", k.Title, err, persistent.SignalVolumePrefix(home, a.Name))
		}
	}
	v, err := p.Get(name)
	if err == nil && v.Messengers != nil {
		v.Messengers.Note = note
	}
	return v, err
}

// unbindAtRelay tells a relay that the device's pairing is over, with the
// binding token the keychain holds. It returns why the relay was not told,
// in words that carry neither the document nor the token, or "" when it was
// told or there was no pairing to end.
func (p *PersistentAPI) unbindAtRelay(agent string, k messenger.Kind) string {
	keys := p.secretStore()
	doc, err := keys.Get(persistent.MessengerKeychainAccount(agent, k.Name))
	if err != nil || doc == "" {
		return ""
	}
	b := persistent.LoadMessengerBinding(keys, agent, k.Name)
	if b == nil {
		return ""
	}
	pairing, err := messenger.ParseRelayCredential(doc)
	if err != nil {
		return "the relay could not be told the pairing is over (the pairing document is not readable): the pairing stays there until it expires, or until you take this device out of the relay's devices list."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := messenger.Unbind(ctx, messenger.Credential{Kind: k.Name, Token: doc, Server: pairing.RelayURL}, messenger.Binding{ID: b.ID, Token: b.Token}, p.messengerAPI); err != nil {
		why := withoutSecrets(err.Error(), doc, pairing.PrivateKey, b.Token)
		return "the relay could not be told the pairing is over (" + why + "): the pairing stays there until it expires, or until you take this device out of the relay's devices list."
	}
	return ""
}

// withoutSecrets is text fit to show, cut short, with every secret taken out
// of it and any control character too.
func withoutSecrets(text string, secrets ...string) string {
	for _, s := range secrets {
		if s != "" {
			text = strings.ReplaceAll(text, s, "(withheld)")
		}
	}
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, "?"))
	if r := []rune(text); len(r) > 200 {
		text = string(r[:200]) + "…"
	}
	return text
}

// removeOtherSignalStores removes the agent's Signal stores but keep's ("" keeps
// none), trying for a few seconds: the container that held one ends as the
// agent lets go of it.
func (p *PersistentAPI) removeOtherSignalStores(home, agent, keep string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d := p.dockerClient()
	if err := d.Available(ctx); err != nil {
		return fmt.Errorf("the container engine is not reachable: %v", err)
	}
	var err error
	for range 15 {
		if err = persistent.RemoveSignalVolumes(ctx, d, home, agent, keep); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Second):
		}
	}
	return err
}

// MessengerManifest is the Slack app manifest a messenger's app is made
// from, named name.
func (p *PersistentAPI) MessengerManifest(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Agentry"
	}
	return messenger.SlackManifest(name)
}
