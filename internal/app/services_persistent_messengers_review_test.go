package app

// More of the Messengers card's set-up of the relay and Pub/Sub kinds: that
// changes to one agent's messengers do not run over one another, what a
// declined agreement, a keychain that is too small and a chosen link say, and
// that each guard in the add path is held by a test that fails without it.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/blaktron/agentry-cli/pkg/runner/persistent"
	"github.com/blaktron/agentry-cli/runnerimage/messenger"
)

// failingApply makes every change the app applies fail with err, and lets the
// test see each one, until the test ends.
func failingApply(t *testing.T, err error) {
	t.Helper()
	old := applyChange
	applyChange = func(context.Context, string, persistent.Agent, string, persistent.Change) (persistent.Roster, bool, error) {
		return nil, false, err
	}
	t.Cleanup(func() { applyChange = old })
}

// Two adds of the same kind at once end with a keychain that holds the token
// of the account the config names, and neither reports a running agent that
// is not there.
func TestTwoAddsOfOneKindAtOnceDoNotRunOverEachOther(t *testing.T) {
	rig, _, keys := newMessengerRig(t)
	var arrived int32
	release := make(chan struct{})
	rig.p.app.confirm = func(context.Context, string, string) (bool, error) {
		// Hold the first answer until the other add reaches its dialog, if it
		// can: only an add that is not serialised gets there.
		if atomic.AddInt32(&arrived, 1) == 2 {
			close(release)
		}
		select {
		case <-release:
		case <-time.After(700 * time.Millisecond):
		}
		return true, nil
	}
	tokens := map[string]string{botToken: "4242", botToken2: "4343"}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for token := range tokens {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: token})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("an add failed: %v", err)
			if strings.Contains(err.Error(), "running") {
				t.Errorf("and it says the agent runs or does not: %v", err)
			}
		}
	}
	kept, kerr := keys.Get(persistent.MessengerKeychainAccount("assistant", "telegram"))
	cfg, _ := persistent.LoadConfig(rig.home, "assistant")
	acct, ok := persistent.MessengerOf(cfg, "telegram")
	if !ok || kerr != nil {
		t.Fatalf("the config has it: %v, the keychain has it: %v", ok, kerr)
	}
	if want := tokens[kept]; want == "" || acct.Account != want {
		t.Fatalf("the keychain holds the token of account %q, the config names %q", want, acct.Account)
	}
}

// A removal and an add of one agent's messengers are serialised too.
func TestARemovalWaitsForAnAddInProgress(t *testing.T) {
	rig, _, keys := newMessengerRig(t)
	entered := make(chan struct{})
	proceed := make(chan struct{})
	var once sync.Once
	rig.p.app.confirm = func(context.Context, string, string) (bool, error) {
		once.Do(func() { close(entered); <-proceed })
		return true, nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken})
		done <- err
	}()
	<-entered
	removed := make(chan struct{})
	go func() {
		_, _ = rig.p.RemoveMessenger("assistant", "telegram")
		close(removed)
	}()
	select {
	case <-removed:
		t.Fatal("a removal ran while an add was waiting for the person's answer")
	case <-time.After(300 * time.Millisecond):
	}
	close(proceed)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-removed
	if _, err := keys.Get(persistent.MessengerKeychainAccount("assistant", "telegram")); err == nil {
		t.Fatal("the removal that came after the add left the credential")
	}
}

// The time limit of the apply that follows the agreement starts after the
// answer, so a slow reader is not given a deadline error.
func TestTheApplyAfterTheAgreementHasItsOwnTimeLimit(t *testing.T) {
	rig, _, _ := newMessengerRig(t)
	oldWait := changeWait
	changeWait = 3 * time.Second
	t.Cleanup(func() { changeWait = oldWait })
	oldApply := applyChange
	t.Cleanup(func() { applyChange = oldApply })
	var left []time.Duration
	applyChange = func(ctx context.Context, _ string, a persistent.Agent, _ string, c persistent.Change) (persistent.Roster, bool, error) {
		d, _ := ctx.Deadline()
		left = append(left, time.Until(d))
		if !c.Consent {
			return nil, false, &persistent.ConsentError{Agent: a.Name, Entries: []persistent.RosterEntry{{ID: "messenger:telegram", Line: "Talks with you on Telegram"}}}
		}
		return nil, false, nil
	}
	rig.p.app.confirm = func(context.Context, string, string) (bool, error) {
		time.Sleep(1500 * time.Millisecond)
		return true, nil
	}
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 || left[1] < 2500*time.Millisecond {
		t.Fatalf("the time left at each apply: %v: the second should have nearly all of its 3s", left)
	}
}

// A person who declines the agreement is told so in plain words, and
// nothing is kept.
func TestDecliningTheAgreementSaysNothingWasSaved(t *testing.T) {
	rig, _, keys := newMessengerRig(t)
	rig.answer = false
	_, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken})
	if err == nil || err.Error() != "You did not agree, so nothing was saved" {
		t.Fatalf("declined: %v", err)
	}
	if _, err := keys.Get(persistent.MessengerKeychainAccount("assistant", "telegram")); err == nil {
		t.Fatal("a declined add kept the credential")
	}
}

// A change the agent refuses puts the keychain back as it was: the earlier
// credential when there was one, nothing when there was not.
func TestAFailedAddPutsTheKeychainBack(t *testing.T) {
	rig, _, keys := newMessengerRig(t)
	account := persistent.MessengerKeychainAccount("assistant", "telegram")
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err != nil {
		t.Fatal(err)
	}
	failingApply(t, errors.New("the agent refused"))
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken2}); err == nil {
		t.Fatal("a refused change was taken")
	}
	if got, _ := keys.Get(account); got != botToken {
		t.Fatalf("the earlier credential was not put back: %q", got)
	}
	if _, err := rig.p.AddMessenger("coder", PersistentMessengerForm{Kind: "telegram", Token: botToken2}); err == nil {
		t.Fatal("a refused change was taken")
	}
	if _, err := keys.Get(persistent.MessengerKeychainAccount("coder", "telegram")); err == nil {
		t.Fatal("a credential with no earlier one stayed after a refused change")
	}
}

// failingSet is a keychain that takes no secret, as Windows' does not take
// one over 2560 bytes.
type failingSet struct {
	memSecrets
	err error
}

func (f *failingSet) Set(string, string) error { return f.err }

// A keychain that will not take the credential for its size is said so in
// plain words, and nothing is added.
func TestAKeychainTooSmallForTheCredentialIsSaidPlainly(t *testing.T) {
	rig, _, _ := newMessengerRig(t)
	rig.p.secrets = &failingSet{err: keyring.ErrSetDataTooBig}
	_, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken})
	if err == nil || !strings.Contains(err.Error(), "too large for this computer's keychain") || strings.Contains(err.Error(), "passed to Set") {
		t.Fatalf("the refusal: %v", err)
	}
	cfg, _ := persistent.LoadConfig(rig.home, "assistant")
	if _, ok := persistent.MessengerOf(cfg, "telegram"); ok {
		t.Fatal("a messenger whose credential was not kept is in the config")
	}
	// Any other refusal is the keychain's own words.
	rig.p.secrets = &failingSet{err: errors.New("the keychain is locked")}
	if _, err := rig.p.AddMessenger("assistant", PersistentMessengerForm{Kind: "telegram", Token: botToken}); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("another refusal: %v", err)
	}
}

// After a replace, a binding token that no longer belongs to a paired
// account is deleted, and one that does is kept.
func TestReplacingARelayDocumentKeepsOnlyABindingThatStillPairs(t *testing.T) {
	relay := startTestRelay(t, "laptop")
	rig, _, keys := newMessengerRig(t)
	rig.p.messengerAPI = relay.api()
	binding := persistent.MessengerBindingAccount("assistant", "sms")
	pickFileAt(rig, writeChosen(t, "pairing.json", relay.docs["laptop"]))

	// A token left from an earlier pairing, and no pairing now: deleted.
	if err := keys.Set(binding, `{"id":"b1","token":"STALE-TOKEN-1"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err != nil {
		t.Fatal(err)
	}
	if _, err := keys.Get(binding); err == nil {
		t.Fatal("a stale binding token was kept")
	}

	// A paired account keeps its token through a replace.
	if err := keys.Set(binding, `{"id":"b1","token":"LIVE-TOKEN-2"}`); err != nil {
		t.Fatal(err)
	}
	c, _ := persistent.LoadConfig(rig.home, "assistant")
	c.Messengers[0].Peer = &persistent.MessengerPeer{Sender: "b1", Chat: "b1", Paired: time.Now().UTC()}
	if err := persistent.SaveConfig(rig.home, "assistant", c); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.p.AddRelayMessenger("assistant", "sms"); err != nil {
		t.Fatal(err)
	}
	if got, err := keys.Get(binding); err != nil || !strings.Contains(got, "LIVE-TOKEN-2") {
		t.Fatalf("a binding that still pairs was lost: %q, %v", got, err)
	}
}

// A file larger than the limit is refused for its size, whatever it holds.
func TestAFileOverTheLimitIsRefusedForItsSize(t *testing.T) {
	big := `{"version":1,"padding":"` + strings.Repeat("a", persistent.MaxSecretBytes) + `"}`
	if !json.Valid([]byte(big)) {
		t.Fatal("the file is not valid JSON, so it would be refused for that")
	}
	_, err := readMessengerFile(writeChosen(t, "big.json", big), "a pairing document")
	if err == nil || !strings.Contains(err.Error(), "larger than 16 KiB") {
		t.Fatalf("an oversize file: %v", err)
	}
	if _, err := readMessengerFile(t.TempDir(), "a pairing document"); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("a folder: %v", err)
	}
	if _, err := readMessengerFile(filepath.Join(t.TempDir(), "missing.json"), "a pairing document"); err == nil || !strings.Contains(err.Error(), "cannot be opened") {
		t.Fatalf("a file that is not there: %v", err)
	}
}

// A link chosen in the picker is followed to the file it names; one that
// names a folder is refused as one.
func TestALinkChosenInThePickerIsFollowed(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.json")
	if err := os.WriteFile(target, []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "pairing")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symbolic links here")
	}
	if got, err := readMessengerFile(link, "a pairing document"); err != nil || got != `{"a":1}` {
		t.Fatalf("a link to a file: %q, %v", got, err)
	}
	folder := filepath.Join(dir, "folderlink")
	if err := os.Symlink(dir, folder); err != nil {
		t.Fatal(err)
	}
	if _, err := readMessengerFile(folder, "a pairing document"); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("a link to a folder: %v", err)
	}
}

// The picker shows every file as well as .json ones, since the relay's
// document has no fixed name.
func TestThePickerOffersAllFilesToo(t *testing.T) {
	for _, name := range []string{"teams", "googlechat-pubsub"} {
		k, _ := messenger.Lookup(name)
		var json, all bool
		for _, f := range messengerFilters(k) {
			json = json || f.Pattern == "*.json"
			all = all || f.Pattern == "*"
		}
		if !json || !all {
			t.Errorf("%s: filters %+v", name, messengerFilters(k))
		}
	}
}

// A credential the keychain will not take is refused in plain words, and the
// message does not send the person to the command line, which keeps the
// credential in the same keychain with the same limit.
func TestKeychainRefusalSendsNowhereElse(t *testing.T) {
	k, err := messengerKind(messenger.KindGoogleChatPubSub)
	if err != nil {
		t.Fatal(err)
	}
	err = keychainRefusal(k, keyring.ErrSetDataTooBig)
	if err == nil || !strings.Contains(err.Error(), "too large for this computer's keychain") || !strings.Contains(err.Error(), "nothing was saved") {
		t.Fatalf("refusal = %v", err)
	}
	if strings.Contains(err.Error(), "command line") {
		t.Fatalf("refusal points at the command line: %v", err)
	}
	other := errors.New("locked")
	if got := keychainRefusal(k, other); got != other {
		t.Fatalf("an unrelated error changed: %v", got)
	}
}
