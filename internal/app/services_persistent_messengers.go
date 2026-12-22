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
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/blaktron/agentry-cli/pkg/managed"
	"github.com/blaktron/agentry-cli/pkg/runner/persistent"
	"github.com/blaktron/agentry-cli/pkg/runner/policy"
	"github.com/blaktron/agentry-cli/runnerimage/messenger"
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
	// an access token) or "link" (no credential: a device is linked by
	// scanning a code).
	Fields string `json:"fields"`
	// Steps make the account, in order.
	Steps []string `json:"steps"`
	// Note is what the person should know first: what the service can read.
	Note string `json:"note"`
	// Added says the agent has one already, so adding sets its credential
	// again.
	Added bool `json:"added"`
}

// PersistentMessengersView is the card: the kinds the agent takes and the
// messengers it has. Nil for an agent that takes none.
type PersistentMessengersView struct {
	Kinds     []PersistentMessengerKindView `json:"kinds"`
	Messenger []PersistentMessengerView     `json:"messengers"`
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
	messenger.KindMatrix: {
		"Make an account for the agent, on your homeserver or another.",
		"Give its homeserver's address and the account's user id and password: Agentry signs in once and keeps the session's access token, never the password. Or paste an access token instead.",
		"Start a direct chat with that account, with encryption off: the agent's account holds no encryption keys, so it cannot read an encrypted chat. The homeserver must be on a public address.",
	},
}

// messengerNote is what the service can read of the conversation.
func messengerNote(k messenger.Kind) string {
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
	switch k.Name {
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
	}
	return "From your own " + k.Title + " account, send " + name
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
	for _, name := range messenger.Names() {
		k, _ := messenger.Lookup(name)
		_, added := persistent.MessengerOf(cfg, name)
		v.Kinds = append(v.Kinds, PersistentMessengerKindView{Kind: name, Title: k.Title, Account: k.Account, Fields: messengerFields(k), Steps: messengerSteps[name], Note: messengerNote(k), Added: added})
	}
	for _, m := range persistent.Messengers(a, cfg, p.messengerPolicy(home)) {
		for _, l := range live {
			if l.Kind == m.Kind {
				m.Connection = l.Connection
			}
		}
		k, _ := messenger.Lookup(m.Kind)
		mv := PersistentMessengerView{
			Kind: m.Kind, Title: m.Title, Account: m.Name, Server: m.Server, Entry: m.Entry, On: m.On,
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

// AddMessenger adds a messenger account to the agent, or sets its credential
// again. The credential is checked with its service, kept in the system
// keychain and never sent back; the roster entry, on, asks first as any
// widening does, and a refused or failed change puts the keychain back as it
// was. One account reaches one agent.
func (p *PersistentAPI) AddMessenger(name string, f PersistentMessengerForm) (*PersistentAgentView, error) {
	a, err := p.messengerAgent(name)
	if err != nil {
		return nil, err
	}
	k, err := messengerKind(f.Kind)
	if err != nil {
		return nil, err
	}
	if k.Sidecar {
		return nil, fmt.Errorf("%s takes no credential: link a device to the agent's %s account instead", k.Title, k.Title)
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
	if token == "" {
		return nil, errors.New("the credential is empty: nothing was kept")
	}
	if err := messenger.CheckCredentialShape(k.Name, token); err != nil {
		return nil, err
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
	keys := p.secretStore()
	account := persistent.MessengerKeychainAccount(a.Name, k.Name)
	previous, _ := keys.Get(account)
	if err := keys.Set(account, token); err != nil {
		return nil, err
	}
	m := persistent.MessengerAccount{Kind: k.Name, Account: ready.Account, Name: ready.Name, Server: server, Set: time.Now().UTC()}
	if err := p.configure(a, persistent.Change{SetMessenger: &m}); err != nil {
		if previous != "" {
			_ = keys.Set(account, previous)
		} else {
			_ = keys.Delete(account)
		}
		return nil, err
	}
	return p.Get(name)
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
// out of the keychain. The account itself is still the person's on the
// service.
func (p *PersistentAPI) RemoveMessenger(name, kind string) (*PersistentAgentView, error) {
	a, err := p.messengerAgent(name)
	if err != nil {
		return nil, err
	}
	k, err := messengerKind(kind)
	if err != nil {
		return nil, err
	}
	if err := p.configure(a, persistent.Change{RemoveMessenger: k.Name}); err != nil {
		return nil, err
	}
	if err := p.secretStore().Delete(persistent.MessengerKeychainAccount(a.Name, k.Name)); err != nil {
		return nil, err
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
	return p.Get(name)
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
