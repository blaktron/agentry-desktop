package app

// The hosted live tests check a run's plumbing (refusals, receipts, mounts,
// outputs, settlement), not a model's choices. So each one asks the
// registry's scripted model to answer it: the text it already controls (a
// task, a description, a brief, a note, a first message) carries the marker
// scripted-model:<script>, and a registry whose hosted model answers from
// scripts replies with that script's fixed turns. A request without a marker
// reaches a real model.
//
// AGENTRY_LIVE_SCRIPTED=0 leaves every marker out, so the same tests run on
// the registry's real model.

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/blaktron/agentry-desktop/internal/settings"
)

const scriptMarker = "scripted-model:"

// liveScripted reports whether the hosted live tests ask for scripts.
func liveScripted() bool { return os.Getenv("AGENTRY_LIVE_SCRIPTED") != "0" }

// withScript returns text with the marker for script appended, or text
// alone when the tests run on a real model.
func withScript(text, script string) string {
	if !liveScripted() {
		return text
	}
	if text == "" {
		return scriptMarker + script
	}
	return text + " " + scriptMarker + script
}

// fresh gives a name a scripted draft would repeat on every run a suffix of
// the time, so a namespace that keeps the last one takes the next.
func fresh(name string) string {
	if !liveScripted() {
		return name
	}
	return name + "-" + time.Now().UTC().Format("0102-150405")
}

// liveRegistry makes reg this build's own registry for the test when it is
// a SecureAgentry address, as a build for that registry has it, so the token
// the test keeps for it is sent there. The package's tests otherwise run as
// a build for the production registry, which keeps no sign-in for another
// SecureAgentry address.
func liveRegistry(t *testing.T, reg string) {
	t.Helper()
	if !settings.IsSecureAgentry(reg) {
		return
	}
	was := settings.DefaultRegistryURL
	settings.DefaultRegistryURL = settings.Normalize(reg)
	t.Cleanup(func() { settings.DefaultRegistryURL = was })
}

func TestWithScript(t *testing.T) {
	t.Setenv("AGENTRY_LIVE_SCRIPTED", "")
	if got := withScript("Say hello.", "hello"); got != "Say hello. scripted-model:hello" {
		t.Fatalf("withScript: %q", got)
	}
	if got := withScript("", "hello"); got != "scripted-model:hello" {
		t.Fatalf("withScript of nothing: %q", got)
	}
	if got := fresh("weekly"); !strings.HasPrefix(got, "weekly-") || len(got) <= len("weekly-") {
		t.Fatalf("fresh: %q", got)
	}
	t.Setenv("AGENTRY_LIVE_SCRIPTED", "0")
	if withScript("Say hello.", "hello") != "Say hello." || fresh("weekly") != "weekly" {
		t.Fatal("AGENTRY_LIVE_SCRIPTED=0 still adds a marker")
	}
}
