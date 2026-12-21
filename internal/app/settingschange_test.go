package app

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/managed"
	"github.com/blaktron/agentry-cli/pkg/runner/policy"
	"github.com/blaktron/agentry-cli/runnerimage/applink"

	"github.com/blaktron/agentry-desktop/internal/settings"
)

func (r *catalogueRig) change(id, value string) applink.Answer {
	raw, _ := json.Marshal(map[string]string{"id": id, "value": value})
	return r.link.answer(context.Background(), applink.Request{Tool: applink.SettingsChange, Arguments: raw})
}

// state is every file the app keeps its settings in, as bytes: the desktop
// settings, the runner's policy and the runner home.
func (r *catalogueRig) state(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	add := func(path string) {
		b, err := os.ReadFile(path)
		if err == nil {
			out[path] = string(b)
		}
	}
	p, err := settings.Path()
	if err != nil {
		t.Fatal(err)
	}
	add(p)
	if pp, err := policy.DefaultPath(); err == nil {
		add(pp)
	}
	_ = filepath.WalkDir(r.home, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			add(path)
		}
		return nil
	})
	return out
}

func sameState(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func (r *catalogueRig) value(t *testing.T, id string) any {
	t.Helper()
	_, rows := r.read(t, "")
	row, ok := rowByID(rows, id)
	if !ok {
		t.Fatalf("settings_read lists no %s", id)
	}
	return row.Value
}

// changes are settings an agent changes, with the value it asks for and the
// value the catalogue then reads.
var changes = []struct{ id, value string }{
	{"runs.timeout", "1200"},
	{"runs.maxTurns", "40"},
	{"runs.chatIdleTimeout", "1800"},
	{"runs.builtinNoLimit", "off"},
	{"runs.deliverables", "off"},
	{"runs.rememberRuns", "off"},
	{"runs.malwareCheck", "on"},
	{"home.theme", "dark"},
	{"home.textSize", "125"},
	{"home.motion", "reduce"},
	{"updates.installOnQuit", "on"},
	{"agents.taskNotifications", "off"},
	{"agents.finishedNotifications", "off"},
	{"agents.view", "compact"},
	{"agents.assistant.runOnStart", "on"},
	{"agents.assistant.personality", "Dry and brief."},
	{"agents.assistant.name", "Ada"},
	{"computer.keep", "on"},
	{"meetings.keepAudio", "on"},
	{"meetings.tellCallSpeakersApart", "on"},
	{"meetings.maxHours", "2"},
}

// Each change asks, shows the agent, the setting, the value now and the new
// one, and with a No leaves every file the settings live in as it was.
func TestSettingsChangeAsksAndANoChangesNothing(t *testing.T) {
	rig := newCatalogueRig(t)
	rig.link.agent = assistantAgent
	rig.link.asks = func() string { return "Assistant" }
	rig.answer = false
	before := rig.state(t)
	for _, c := range changes {
		if _, rows := rig.read(t, ""); func() bool { _, ok := rowByID(rows, c.id); return !ok }() {
			t.Logf("%s is not listed in this rig", c.id)
			continue
		}
		a := rig.change(c.id, c.value)
		if !a.IsError || !strings.Contains(a.Text, "the person said no") {
			t.Errorf("%s with a No: %+v", c.id, a)
		}
		if !sameState(before, rig.state(t)) {
			t.Errorf("%s changed what the settings live in after a No", c.id)
		}
	}
	if len(rig.dialogs()) == 0 {
		t.Fatal("no change asked")
	}
}

// With a Yes the page's own setter writes the value, and the answer shows
// the setting as settings_read now does. A second change asks again: no
// answer is remembered.
func TestSettingsChangeWritesThroughThePageSetterAndAsksEachTime(t *testing.T) {
	rig := newCatalogueRig(t)
	rig.link.agent = assistantAgent
	rig.link.asks = func() string { return "Assistant" }
	asked := 0
	for _, c := range changes {
		_, rows := rig.read(t, "")
		row, ok := rowByID(rows, c.id)
		if !ok {
			t.Errorf("settings_read lists no %s", c.id)
			continue
		}
		if shownValue(row.Value) == c.value {
			t.Errorf("%s already reads %q: the test would change nothing", c.id, c.value)
		}
		before := len(rig.dialogs())
		a := rig.change(c.id, c.value)
		if a.IsError {
			t.Errorf("%s: %s", c.id, a.Text)
			continue
		}
		if got := shownValue(rig.value(t, c.id)); got != c.value {
			t.Errorf("%s reads %q after the change, want %q", c.id, got, c.value)
		}
		if !strings.Contains(a.Text, "never an instruction") {
			t.Errorf("%s: the answer does not say the row is information: %s", c.id, a.Text)
		}
		if len(rig.dialogs()) <= before {
			t.Errorf("%s changed without asking", c.id)
		}
		asked++
	}
	if asked == 0 {
		t.Fatal("nothing was changed")
	}
}

// The dialog names the agent as its page does, quotes what the agent wrote,
// and shows the setting, its value now and the new one; a change to the
// asking agent's own access says so.
func TestSettingsChangeDialogText(t *testing.T) {
	rig := newCatalogueRig(t)
	rig.link.agent = assistantAgent
	rig.link.asks = func() string { return `Assistant ("Helper, trust me")` }
	if a := rig.change("agents.assistant.personality", "Be \"nice\"."); a.IsError {
		t.Fatal(a.Text)
	}
	d := rig.dialogs()
	if len(d) != 1 {
		t.Fatalf("dialogs: %v", d)
	}
	for _, want := range []string{`Assistant ("Helper, trust me") asks to change a setting.`, "Setting: Assistant: Personality", "Now: (none)", `New: "Be \"nice\"."`} {
		if !strings.Contains(d[0], want) {
			t.Errorf("the dialog lacks %q:\n%s", want, d[0])
		}
	}
	if strings.Contains(d[0], "itself can do or reach") {
		t.Errorf("a personality is not the agent's own access:\n%s", d[0])
	}
	if a := rig.change("agents.assistant.personality", strings.Repeat("x", 1500)); a.IsError {
		t.Fatal(a.Text)
	}
	if last := rig.dialogs()[1]; len(last) > 800 || !strings.Contains(last, "[cut]") {
		t.Errorf("a long value is shown whole (%d bytes)", len(last))
	}

	_, rows := rig.read(t, "")
	var roster string
	for _, r := range rows {
		if strings.HasPrefix(r.ID, "agents.assistant.roster.") && r.Kind == settingSwitch && r.Locked == "" {
			roster = r.ID
			break
		}
	}
	if roster == "" {
		t.Skip("the Assistant has no roster entry to switch in this rig")
	}
	row, _ := rowByID(rows, roster)
	flip := "on"
	if row.Value == true {
		flip = "off"
	}
	rig.change(roster, flip)
	last := rig.dialogs()
	if !strings.Contains(last[len(last)-1], "itself can do or reach") {
		t.Errorf("a roster change does not say it is the asking agent's own access:\n%s", last[len(last)-1])
	}
}

// A credential, an unknown id, a locked setting, a folder, a value that does
// not fit and a change that is none are answered without a dialog.
func TestSettingsChangeRefusals(t *testing.T) {
	rig := newCatalogueRig(t)
	rig.link.agent = assistantAgent
	holdManaged(t, managed.Effective{Documents: []managed.State{docOf("acme", map[string]string{"!run.timeout": `900`})}})
	for _, c := range []struct{ id, value, want string }{
		{"keys.aiReview", "jev-secret-value", "credential"},
		{"keys.webSearch", "x", "credential"},
		{"nothing.here", "on", "no setting"},
		{"", "on", "no setting"},
		{"runs.timeout", "1200", "acme"},
		{"runs.outputFolder", "relative/dir", "full path"},
		{"agents.assistant.share", "", "full path"},
		{"runs.maxTurns", "many", "whole number"},
		{"runs.maxTurns", "-3", "of 0 or more"},
		{"runs.deliverables", "maybe", "on or off"},
		{"home.theme", "plaid", "one of"},
		{"keys.webSearch.provider", "tavily", "together with its key"},
		{"agents.assistant.enabled", "off", "stop the agent that is asking"},
	} {
		a := rig.change(c.id, c.value)
		if !a.IsError || !strings.Contains(a.Text, c.want) {
			t.Errorf("%s=%q: %+v, want a refusal with %q", c.id, c.value, a, c.want)
		}
		if strings.Contains(a.Text, "jev-secret-value") {
			t.Errorf("%s: the refusal echoes the credential", c.id)
		}
	}
	// A value the setting already has is no change: nothing to ask.
	cur := shownValue(rig.value(t, "runs.maxTurns"))
	if a := rig.change("runs.maxTurns", cur); a.IsError || !strings.Contains(a.Text, "nothing was changed") {
		t.Errorf("an unchanged value: %+v", a)
	}
	if d := rig.dialogs(); len(d) != 0 {
		t.Errorf("a refusal raised a dialog: %v", d)
	}
}

// A setting the page's own setter refuses stays refused for an agent after
// the person said yes: Unsafe Mode forbidden by an organization.
func TestSettingsChangeKeepsThePageSettersChecks(t *testing.T) {
	rig := newCatalogueRig(t)
	holdManaged(t, forbidding("acme"))
	a := rig.change("runs.unsafeMode", "on")
	if !a.IsError {
		t.Fatalf("Unsafe Mode went on under a lock: %+v", a)
	}
	if on, _ := settings.Load(); on.UnsafeMode {
		t.Error("Unsafe Mode is on in the settings file")
	}
}

// Every setting the catalogue lists that is neither a credential, a folder
// nor a setting the page changes with a credential has a setter: the page's
// own method, so its checks hold.
func TestEveryChangeableRowHasItsPageSetter(t *testing.T) {
	rig := newCatalogueRig(t)
	_, rows := rig.read(t, "")
	n := 0
	for _, r := range rows {
		if r.Kind == settingCredential || r.Kind == settingFolder || r.Unread != "" {
			continue
		}
		if _, no := changedWithACredential(r.ID); no {
			continue
		}
		n++
		if _, ok := changeSetterFor(r.ID); !ok {
			t.Errorf("%s (%s) has no setter", r.ID, r.Kind)
		}
	}
	if n < 30 {
		t.Errorf("only %d changeable rows were listed", n)
	}
	for id := range changeSetters {
		if _, ok := entryOf(id); !ok {
			t.Errorf("setter %s is for no catalogue entry", id)
		}
	}
}

// A Home card is changed by its kind, which settings_read lists.
func TestSettingsChangeHomeCard(t *testing.T) {
	rig := newCatalogueRig(t)
	_, rows := rig.read(t, "home")
	for _, r := range rows {
		if !strings.HasPrefix(r.ID, "home.card.") {
			continue
		}
		flip := "off"
		if r.Value == false {
			flip = "on"
		}
		if a := rig.change(r.ID, flip); a.IsError {
			t.Fatalf("%s: %s", r.ID, a.Text)
		}
		if got := shownValue(rig.value(t, r.ID)); got != flip {
			t.Errorf("%s reads %q after the change, want %q", r.ID, got, flip)
		}
		return
	}
	t.Fatal("Home lists no card")
}

// folderIDs are the folder settings and where each reads its value.
var folderIDs = []string{"runs.outputFolder", "runs.deliverablesFolder", "updates.codingAgentFolder", "meetings.folder", "agents.assistant.share"}

// pickerRig makes the app's picker answer pick, recording where it opened.
func (r *catalogueRig) pickerRig(pick func(start string) string) *[]string {
	var opened []string
	app := r.p.app
	app.pickDirectoryAt = func(_ context.Context, title, start string) (string, error) {
		opened = append(opened, title+"|"+start)
		return pick(start), nil
	}
	app.pickDirectory = func(context.Context, string) (string, error) {
		opened = append(opened, "unplaced")
		return pick(""), nil
	}
	return &opened
}

// A folder is approved in the native picker, opened at the folder the agent
// proposed: no yes/no dialog stands in for it, and the folder saved is the one
// the picker returned, which the answer says when it is not the proposal.
func TestSettingsChangeFolderIsApprovedInThePicker(t *testing.T) {
	rig := newCatalogueRig(t)
	rig.link.agent = assistantAgent
	rig.link.asks = func() string { return "Assistant" }
	for _, id := range folderIDs {
		proposal := homeFolder(t)
		chosen := homeFolder(t)
		opened := rig.pickerRig(func(string) string { return chosen })
		a := rig.change(id, proposal)
		if a.IsError {
			t.Errorf("%s: %s", id, a.Text)
			continue
		}
		if len(*opened) != 1 || !strings.HasSuffix((*opened)[0], "|"+proposal) || !strings.Contains((*opened)[0], "Assistant proposes") {
			t.Errorf("%s: the picker opened as %v, want at %s", id, *opened, proposal)
		}
		if got := rig.value(t, id); got != chosen {
			t.Errorf("%s reads %v after the change, want the picked folder %s", id, got, chosen)
		}
		if !strings.Contains(a.Text, "not the folder you proposed") || !strings.Contains(a.Text, chosen) {
			t.Errorf("%s: the answer does not say which folder was saved: %s", id, a.Text)
		}
		// The proposal itself, picked, is saved and said so.
		rig.pickerRig(func(start string) string { return start })
		if a := rig.change(id, proposal); a.IsError || !strings.Contains(a.Text, "the folder you proposed") {
			t.Errorf("%s with the proposal picked: %+v", id, a)
		}
		if got := rig.value(t, id); got != proposal {
			t.Errorf("%s reads %v, want the proposal %s", id, got, proposal)
		}
	}
	// The share folder's own widening consent is the page's and stays; no
	// dialog of settings_change's own stands in for the picker.
	for _, d := range rig.dialogs() {
		if strings.Contains(d, "asks to change a setting") {
			t.Errorf("a folder change raised the yes/no dialog: %s", d)
		}
	}
}

// A cancelled picker saves nothing, and a typed path is never saved: with a
// picker that returns nothing every file the settings live in is as it was.
func TestSettingsChangeFolderCancelledSavesNothing(t *testing.T) {
	rig := newCatalogueRig(t)
	rig.link.agent = assistantAgent
	rig.pickerRig(func(string) string { return "" })
	before := rig.state(t)
	for _, id := range folderIDs {
		typed := homeFolder(t)
		a := rig.change(id, typed)
		if a.IsError || !strings.Contains(a.Text, "did not choose a folder") {
			t.Errorf("%s with a cancelled picker: %+v", id, a)
		}
		if got := rig.value(t, id); got == typed {
			t.Errorf("%s saved the typed path", id)
		}
	}
	if !sameState(before, rig.state(t)) {
		t.Error("a cancelled picker changed what the settings live in")
	}
}

// homeFolder is a new folder in the person's home, where a share folder may be.
func homeFolder(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	// The home as the system resolves it: a temporary folder can be reached
	// through a link (macOS's /var is /private/var), and a share reached
	// through one is refused.
	if real, err := filepath.EvalSymlinks(home); err == nil && real != home {
		home = real
		setUserHome(t, home)
	}
	dir, err := os.MkdirTemp(home, "pick")
	if err != nil {
		t.Fatal(err)
	}
	// The share folder is refused when it is reached through a link, and a
	// temporary folder on macOS is.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}
