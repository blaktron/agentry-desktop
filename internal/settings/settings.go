// Package settings is the desktop app's own configuration: the list of known
// registries and the default one, stored at ~/.config/agentry/desktop.yaml
// (AGENTRY_CONFIG_DIR relocates it, like every other agentry client file).
//
// Credentials are NOT desktop-specific: PATs live in the OS keychain under
// the same service/account convention the CLI uses (service "agentry",
// account = registry host), so signing in from either client signs in both.
// The app uses at most two of them, one for SecureAgentry and one for a
// self-hosted registry, each only for its own registry (signins.go).
// When no keychain is available the token falls back into this file, 0600 —
// the same posture as the CLI's config-file fallback.
//
// This file is deliberately separate from the CLI's config.yaml: two programs
// upserting one YAML file with different feature sets is how a config file
// gets corrupted, and the credential interop happens in the keychain anyway.
package settings

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"
	"gopkg.in/yaml.v3"

	"github.com/blaktron/agentry-cli/pkg/configdir"
	"github.com/blaktron/agentry-cli/pkg/dirpublish"
	"github.com/blaktron/agentry-cli/pkg/runner/localrun"
	"github.com/blaktron/agentry-cli/pkg/runner/policy"
	"github.com/blaktron/agentry-cli/pkg/runner/spec"
)

// DefaultRegistryURL is the registry the app starts pointed at: a registry on
// this machine in a build from source. Base URLs stay configurable: this is
// only the out-of-the-box value. A var, not a const, so a release build bakes
// its own registry in (-X .../internal/settings.DefaultRegistryURL=…), and the
// app downloaded from a site's /download page starts pointed at that site.
var DefaultRegistryURL = "http://localhost:8080"

// KeyringService matches the CLI's go-keyring service name; the account key
// is the registry host, so multiple registries coexist and both clients see
// the same credential. The CLI's model keys live under the same service as
// provider:<name>, so the service names everything an uninstall
// with "also remove my sign-in" takes (ForgetKeychain).
const KeyringService = "agentry"

// Registry is one configured registry.
type Registry struct {
	// URL is the registry base URL (no trailing slash).
	URL string `yaml:"url" json:"url"`
	// Token holds the PAT ONLY when the OS keychain was unavailable at
	// sign-in (file fallback, 0600). Never serialized to the frontend.
	Token string `yaml:"token,omitempty" json:"-"`
}

// Settings is ~/.config/agentry/desktop.yaml.
type Settings struct {
	DefaultRegistry string     `yaml:"defaultRegistry,omitempty" json:"defaultRegistry"`
	Registries      []Registry `yaml:"registries,omitempty" json:"registries"`
	// Onboarded is set once the first-run wizard has been completed or
	// explicitly skipped. While it is false and no registry is signed in,
	// the desktop app opens the guided setup on start.
	Onboarded bool `yaml:"onboarded,omitempty" json:"onboarded"`
	// BackgroundNoted says the app has told the person, once, that it keeps
	// running in the tray or menu bar when its window closes while a
	// persistent agent is enabled.
	BackgroundNoted bool `yaml:"backgroundNoted,omitempty" json:"-"`
	// TaskNotificationsOff is the Agents page's "Notify me when
	// a task runs" switched off. Absent is on: a persistent agent's task runs
	// while nobody is looking at the window, and the notification is how the
	// person learns it ran.
	TaskNotificationsOff bool `yaml:"taskNotificationsOff,omitempty" json:"-"`
	// FinishedNotificationsOff is the Agents page's "Notify me
	// when something I started finishes" switched off. Absent is on: a run,
	// a draft, a knowledge build, a scheduled run or an install that ends
	// while another page is open, or the window is hidden, raises a
	// notification, and that is how the person learns it ended.
	FinishedNotificationsOff bool `yaml:"finishedNotificationsOff,omitempty" json:"-"`
	// AssistantRunsWithoutAsking is the Agents page's "Let the
	// Assistant run QuickAgents without asking". A plain bool because it
	// defaults OFF: while it is off, the Assistant's first run of each
	// QuickAgent version, and each new address a run fetches, asks in a
	// native dialog. Save does not write it: SetAssistantRunsWithoutAsking is
	// its one writer, after the native confirmation when it turns it on.
	AssistantRunsWithoutAsking bool `yaml:"assistantRunsWithoutAsking,omitempty" json:"-"`
	// AgentView is the view a persistent agent's page is drawn in, chosen
	// from that page's View menu for every agent: one of AgentViews, "" for
	// Terminal. Read it through AgentViewNow.
	AgentView string `yaml:"agentView,omitempty" json:"-"`
	// WhatsNewSeen is the version (X.Y.Z) whose What's new the person last
	// closed, or the version a fresh install started at. The app writes it
	// itself through SetWhatsNewSeen; a newer version's installer never
	// does.
	WhatsNewSeen string `yaml:"whatsNewSeen,omitempty" json:"-"`
	// CheckForUpdates is Settings → "Check for newer versions". A POINTER
	// because the default is on and this file is parsed leniently: absent
	// must mean "on", and a plain bool cannot tell an absent field from a
	// deliberate false. Read it through UpdateCheckEnabled rather than
	// dereferencing it.
	CheckForUpdates *bool `yaml:"checkForUpdates,omitempty" json:"checkForUpdates,omitempty"`
	// InstallUpdatesOnQuit is Settings → "Install automatically when I quit". A
	// plain bool, not a pointer, because this one defaults OFF: absent and
	// false mean the same thing, and it is off by default so that nothing
	// replaces the application without the person having said so at least once.
	InstallUpdatesOnQuit bool `yaml:"installUpdatesOnQuit,omitempty" json:"installUpdatesOnQuit,omitempty"`
	// InstallIntoCodingAgent is Settings → Updates and installs → Coding tools → "Also install
	// into <coding agent>": with it on, a one-click Install also writes
	// the coding-agent export — the Claude skill or AGENTS.md, whichever
	// the operator policy implies — beside the runner-home install. A
	// plain bool because it defaults OFF: nothing is written outside the
	// runner home until the person has said so once.
	InstallIntoCodingAgent bool `yaml:"installIntoCodingAgent,omitempty" json:"installIntoCodingAgent,omitempty"`
	// CodingAgentProjectDir is the project directory the AGENTS.md export
	// is written to (<dir>/AGENTS.md and <dir>/agents/<name>), chosen
	// through the native picker and nowhere else; "" means none chosen
	// yet. The Claude skill has no such setting: it lives in
	// ~/.claude/skills, where Claude Code reads.
	CodingAgentProjectDir string `yaml:"codingAgentProjectDir,omitempty" json:"codingAgentProjectDir,omitempty"`
	// RunWhere is Settings → Runs → Where to run: RunWhereHere or
	// RunWhereAgentry, "" meaning this computer. It only pre-selects the run
	// setup's Where step; the credit hold and every consent are still asked
	// on each run.
	RunWhere string `yaml:"runWhere,omitempty" json:"runWhere,omitempty"`
	// EngineChoice is Settings → Runs → Container engine: the
	// engine detection asks alone, by the place it answers at ("managed",
	// "podman", "context:<name>", "socket:<path>"); "" for automatic, the
	// first that answers in detection's order.
	EngineChoice string `yaml:"engineChoice,omitempty" json:"engineChoice,omitempty"`
	// DefaultOutputDir is Settings → Runs → Output folder, chosen
	// through the native picker on that page and nowhere else, "" for none.
	// A run's gate admits it as an output folder because it is read from
	// this file, never as an input root.
	DefaultOutputDir string `yaml:"defaultOutputDir,omitempty" json:"defaultOutputDir,omitempty"`
	// ChatIdleTimeoutSeconds is Settings → Runs → Chat idle timeout:
	// a chat on this computer ends after this much silence from the person.
	// 0, the default, is none: such a chat has no idle timeout, wall clock
	// or count of the person's turns, and ends when the person ends it or
	// quits. It lives here, not in the runner policy, which the CLI's chats
	// read and which keeps their limits.
	ChatIdleTimeoutSeconds int `yaml:"chatIdleTimeoutSeconds,omitempty" json:"chatIdleTimeoutSeconds,omitempty"`
	// RunsAtOnce is Settings → Runs → Runs at once: how many runs on this
	// computer may run at the same time, the rest waiting their turn. 0, the
	// default, is one. The app reads it clamped to the ceiling this
	// computer's memory sets (internal/sysmem).
	RunsAtOnce int `yaml:"runsAtOnce,omitempty" json:"runsAtOnce,omitempty"`
	// UnsafeMode is Settings → Runs → Unsafe Mode: while it is on, a
	// run on this computer is compiled without this machine's exec
	// catalogue, its declared commands installed from the Unsafe Mode image
	// instead. A plain bool because it defaults OFF. It lives in this file
	// and never in the runner policy, so the CLI and a run In Agentry cannot
	// read it.
	// Save does not write it: only SetUnsafeMode does, which the app calls
	// after a native confirmation and the image's pull (the page
	// cannot turn it on, and no other setting's save can carry it).
	UnsafeMode bool `yaml:"unsafeMode,omitempty" json:"unsafeMode,omitempty"`
	// BuiltinNoLimit is Settings → Runs → Timeout and turns → "No time
	// or turn limit for the built-in agents" (on by default, and over the turns
	// too): while it is on, a run on this computer of a built-in package (the
	// Drafter, the Knowledge Creator, the Examiner and the Voice Writer) has no
	// whole-run timeout and no turn cap the app shows; only
	// BuiltinFailsafeTurns, never shown, ends a run that loops. The cost cap
	// still applies. A POINTER because the default is on: absent means on. It
	// lives in this file and never in the runner policy, so the CLI, a
	// QuickAgent's run and a run In Agentry cannot read it, and no installed
	// package can claim it. Read it through BuiltinBudgets.
	BuiltinNoLimit *bool `yaml:"builtinNoLimit,omitempty" json:"builtinNoLimit,omitempty"`
	// RememberRuns is Settings → Runs → Remember recent runs:
	// while it is on, Go keeps the last 50 runs on this computer in
	// runs.yaml (internal/runhistory) for Home's Recent runs and the run
	// page. A POINTER because the default is on: absent means on. Read it
	// through RememberRunsEnabled. Turning it off clears the history.
	RememberRuns *bool `yaml:"rememberRuns,omitempty" json:"rememberRuns,omitempty"`
	// Deliverables is Settings → Runs → Deliverables: while it is on,
	// every QuickAgent run and chat on this computer copies the files it was
	// for into DeliverablesDir, and a run In Agentry that is brought down
	// does the same. A POINTER because the default is on: absent means on.
	// Read it through DeliverablesEnabled.
	Deliverables *bool `yaml:"deliverables,omitempty" json:"deliverables,omitempty"`
	// DeliverablesDir is the folder the deliverables go to, chosen through
	// the native picker on that page and nowhere else, "" for the default
	// (an Agentry folder inside the Documents folder).
	DeliverablesDir string `yaml:"deliverablesDir,omitempty" json:"deliverablesDir,omitempty"`

	// Home is the Home page's cards, in order (home.go). Absent means the
	// defaults. Read it through HomeLayoutNow; it is written only by the
	// Home setters, each of which changes one thing.
	Home *HomeLayout `yaml:"home,omitempty" json:"-"`
	// Theme is Settings → Home → Theme: one of Themes, "" for System.
	Theme string `yaml:"theme,omitempty" json:"theme,omitempty"`
	// TextSize is Settings → Home → Accessibility's text size: one of
	// TextSizes, 0 for the default (accessibility.go).
	TextSize int `yaml:"textSize,omitempty" json:"textSize,omitempty"`
	// Motion is Settings → Home → Accessibility's motion choice:
	// MotionReduce, or "" to follow the computer.
	Motion string `yaml:"motion,omitempty" json:"motion,omitempty"`
	// HomeAgent is the persistent agent Home's agent card runs, by its
	// name: "" for Agentry Helper, the default (home.go).
	HomeAgent string `yaml:"homeAgent,omitempty" json:"homeAgent,omitempty"`

	// ScreeningOff are the library applications whose own script screening
	// the person turned off with the switch earlier versions had. This
	// version reads it once, when the first start adds the library's
	// applications found on this computer, and gives those the preset
	// without its screening variable; the person's list holds it after.
	// SetScreeningOff is its one writer, as SetUnsafeMode is the switch's.
	ScreeningOff []string `yaml:"screeningOff,omitempty" json:"-"`

	// MeetingNotes is the Meeting notes page's settings.
	MeetingNotes MeetingNotes `yaml:"meetingNotes,omitempty" json:"-"`

	// ComputerUse is Plugins → Your computer's computer use: whether a
	// QuickAgent may see and use windows on this computer at all, and
	// whether what it saw is kept. SetComputerUse and SetKeepWhatAgentSaw
	// are their one writers.
	ComputerUse ComputerUse `yaml:"computerUse,omitempty" json:"-"`
}

// ComputerUse is computer use's two switches.
type ComputerUse struct {
	// On lets a run that declares computer use bind it; off refuses it.
	On bool `yaml:"on,omitempty"`
	// Keep saves each screenshot the agent took in the run's own folder.
	Keep bool `yaml:"keep,omitempty"`
}

// MeetingNotes is Meeting notes' settings: the switch, the language
// profile and model, the folder transcripts go to and whether recordings
// are kept for a week.
type MeetingNotes struct {
	// On is the feature's switch, off by default. Save does not write it:
	// only SetMeetingNotesOn does, which the app calls after a native
	// confirmation of what turning it on means.
	On bool `yaml:"on,omitempty"`
	// Profile is the language profile's id, "" for English.
	Profile string `yaml:"profile,omitempty"`
	// Model is the model the person chose, "" for automatic.
	Model string `yaml:"model,omitempty"`
	// Hardware is "gpu" when the person took the offer of the graphics
	// card, "cpu" when they declined it or chose the processor, and "" until
	// they answer, which is the processor.
	Hardware string `yaml:"hardware,omitempty"`
	// OutputDir is the folder transcripts go to, chosen through the native
	// picker and nowhere else, "" for Meeting notes inside the
	// Deliverables folder's default place.
	OutputDir string `yaml:"outputDir,omitempty"`
	// KeepAudio keeps each recording for seven days after its transcript;
	// off by default, when the audio is deleted once the transcript is
	// written.
	KeepAudio bool `yaml:"keepAudio,omitempty"`
	// Automatic are the meeting apps, by their key, whose calls are
	// recorded without asking. Save does not write it: only
	// SetMeetingAutomatic does, which the app calls after a native
	// confirmation when an app is added.
	Automatic []string `yaml:"automatic,omitempty"`
	// MaxHours ends a recording that has run this many hours; 0 for four.
	MaxHours int `yaml:"maxHours,omitempty"`
	// SendToAssistant copies each transcript into the Assistant's share
	// folder and asks it to summarise it; off by default. Save does not
	// write it: only SetMeetingSendToAssistant does, which the app calls
	// after a native confirmation when it turns it on.
	SendToAssistant bool `yaml:"sendToAssistant,omitempty"`
	// AskFirst leaves each transcript in the share for the person to hand
	// to the Assistant, from Home or Meeting notes, instead of sending it.
	AskFirst bool `yaml:"askFirst,omitempty"`
	// Mic is the microphone recordings use where they do not follow a
	// meeting app's own, by the audio system's name for it; "" for the
	// system's default.
	Mic string `yaml:"mic,omitempty"`
	// SpeakersOff turns off telling the speakers of a meeting in the room
	// apart, which is on by default.
	SpeakersOff bool `yaml:"speakersOff,omitempty"`
	// CallSpeakers tells the voices on a call's far side apart, off by
	// default: its lines are then Them.
	CallSpeakers bool `yaml:"callSpeakers,omitempty"`
}

// BuiltinFailsafeTurns is the turn cap of a built-in's run on this computer
// while Run defaults' no-limit switch is on: far more than a built-in,
// tested not to run away, takes to finish its job, there only to end a run
// that loops. The app never shows it; a runner policy that allows more
// keeps its own.
const BuiltinFailsafeTurns = 200

// BuiltinLimits are the budgets of a built-in's run on this computer. Run
// is what its engine is given; Shown is what the app says it has (the
// progress line, a build's log, the Create knowledge warning), which leaves
// the failsafe out: no limit reads as none.
type BuiltinLimits struct {
	Run   spec.Budgets
	Shown spec.Budgets
}

// BuiltinNoLimitOn says whether Run defaults' no-limit switch for the
// built-in agents is on. Unset means on.
func (s Settings) BuiltinNoLimitOn() bool {
	return s.BuiltinNoLimit == nil || *s.BuiltinNoLimit
}

// BuiltinBudgets are the budgets a run of the built-in b on this computer
// starts from. With the switch off they are the CLI's b.LocalBudgets over
// the runner policy's p (its timeout floor) and the policy's turns.
// With it on, the default, the run has no timeout and runs to the hidden
// BuiltinFailsafeTurns, and the app shows it no limit at all. Every
// built-in the app runs here takes its budgets from this, so the four
// cannot drift apart. A settings file that cannot be read keeps the floor
// and the policy's turns: nothing loses a limit by failing.
func BuiltinBudgets(b localrun.Builtin, p policy.Budgets) BuiltinLimits {
	out := b.LocalBudgets(p)
	if st, err := Load(); err != nil || !st.BuiltinNoLimitOn() {
		return BuiltinLimits{Run: out, Shown: out}
	}
	out.TimeoutSeconds = 0
	shown := out
	shown.MaxTurns = 0
	if out.MaxTurns < BuiltinFailsafeTurns {
		out.MaxTurns = BuiltinFailsafeTurns
	}
	return BuiltinLimits{Run: out, Shown: shown}
}

// MaxChatIdleTimeoutSeconds is the longest Chat idle timeout, a week: a
// chat that should wait longer wants none.
const MaxChatIdleTimeoutSeconds = 7 * 24 * 60 * 60

// CheckChatIdleTimeout says whether seconds is a Chat idle timeout: 0 for
// none, or whole minutes from 1 minute to a week, which is what Run defaults
// offers. The setting's save refuses anything else, and a chat refuses to
// start on a desktop.yaml edited by hand to hold it.
func CheckChatIdleTimeout(seconds int) error {
	if seconds < 0 || seconds > MaxChatIdleTimeoutSeconds || seconds%60 != 0 {
		return fmt.Errorf("the Chat idle timeout is none, or whole minutes from 1 minute to a week, not %d seconds", seconds)
	}
	return nil
}

// Where a run goes when Run defaults says nothing else.
const (
	RunWhereHere    = "here"
	RunWhereAgentry = "agentry"
	// RunWhereRunhostPrefix starts the run setup's default of a remote
	// runhost: runhost:<name>.
	RunWhereRunhostPrefix = "runhost:"
)

// UpdateCheckEnabled says whether the app should look for a newer Agentry
// Desktop. Unset means yes: a person who has never opened Settings should
// still be told a release exists.
func (s Settings) UpdateCheckEnabled() bool {
	return s.CheckForUpdates == nil || *s.CheckForUpdates
}

// RememberRunsEnabled says whether Go keeps a history of runs on this
// computer. Unset means yes.
func (s Settings) RememberRunsEnabled() bool {
	return s.RememberRuns == nil || *s.RememberRuns
}

// DeliverablesEnabled says whether runs copy their deliverables out to the
// Deliverables folder. Unset means yes.
func (s Settings) DeliverablesEnabled() bool {
	return s.Deliverables == nil || *s.Deliverables
}

// Path returns the settings file path.
func Path() (string, error) {
	dir, err := configdir.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "desktop.yaml"), nil
}

// fileMu keeps this process's reads of the settings file and its changes
// to it apart. A change holds it across the read, the change and the write,
// so two at once both count; a read holds it because Windows refuses to
// replace a file this process has open, and a replacement that has to move
// the old file aside first (dirpublish.ReplaceFile, when a scanner holds
// it) leaves an instant with no file.
var fileMu sync.RWMutex

// Load reads the settings; a missing file yields the shippable default
// (the production registry, nothing signed in). A file that is there and
// cannot be read, or is empty, is an error: read as the default, it would
// be written over by the next change. A registry the machine settings pin
// is the default whatever the file says.
func Load() (Settings, error) {
	fileMu.RLock()
	defer fileMu.RUnlock()
	return read()
}

// read is Load for a caller that holds fileMu.
func read() (Settings, error) {
	path, err := Path()
	if err != nil {
		return Settings{}, err
	}
	raw, err := os.ReadFile(path) //nolint:gosec // fixed, user-owned config path
	if err != nil {
		if os.IsNotExist(err) {
			return Settings{
				DefaultRegistry: DefaultRegistryURL,
				Registries:      []Registry{{URL: DefaultRegistryURL}},
			}.applyPin(), nil
		}
		return Settings{}, fmt.Errorf("the settings file cannot be read: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return Settings{}, unusable(path, "cannot be read", err)
	}
	if doc.IsZero() {
		return Settings{}, unusable(path, "is empty", nil)
	}
	var s Settings
	if err := doc.Decode(&s); err != nil {
		return Settings{}, unusable(path, "cannot be read", err)
	}
	return s.applyPin(), nil
}

// unusable is the error for a settings file that is there and holds no
// settings this app can read: what is wrong with it, and what the person
// can do, since the app neither guesses at it nor writes over it.
func unusable(path, what string, err error) error {
	const todo = "Agentry Desktop leaves it as it is: put back a copy you kept, or delete the file to start with fresh settings"
	if err != nil {
		return fmt.Errorf("the settings file %s %s (%w). %s", path, what, err, todo)
	}
	return fmt.Errorf("the settings file %s %s. %s", path, what, todo)
}

// Update changes the settings: change gets the ones in the file now, and
// what it leaves in them is written, with nothing else read or written in
// between. Its error leaves the file as it was, and so does a change that
// changes nothing. change must not call this package's Load, Update or a
// function that does: they wait for it to return.
//
// Update never changes the Unsafe Mode switch, an application server's
// lifted script screening, Meeting notes' switch, its automatic list or its
// sending to the Assistant, computer use's switches, or whether the
// Assistant runs QuickAgents without asking: whatever change does, the file
// keeps the values it has. Each is turned on only after a native
// confirmation, by its one writer: SetUnsafeMode, SetScreeningOff,
// SetMeetingNotesOn, SetMeetingAutomatic, SetMeetingSendToAssistant,
// SetComputerUse, SetKeepWhatAgentSaw and SetAssistantRunsWithoutAsking.
func Update(change func(*Settings) error) error {
	return update(func(s *Settings) error {
		held := *s
		held.ScreeningOff = slices.Clone(s.ScreeningOff)
		held.MeetingNotes.Automatic = slices.Clone(s.MeetingNotes.Automatic)
		if err := change(s); err != nil {
			return err
		}
		s.UnsafeMode = held.UnsafeMode
		s.ScreeningOff = held.ScreeningOff
		s.MeetingNotes.On = held.MeetingNotes.On
		s.MeetingNotes.Automatic = held.MeetingNotes.Automatic
		s.MeetingNotes.SendToAssistant = held.MeetingNotes.SendToAssistant
		s.ComputerUse = held.ComputerUse
		s.AssistantRunsWithoutAsking = held.AssistantRunsWithoutAsking
		return nil
	})
}

// update is Update for the one writers of the switches Update keeps.
func update(change func(*Settings) error) error {
	fileMu.Lock()
	defer fileMu.Unlock()
	s, err := read()
	if err != nil {
		return err
	}
	before, err := yaml.Marshal(s)
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if err := change(&s); err != nil {
		return err
	}
	after, err := yaml.Marshal(s)
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if bytes.Equal(before, after) {
		return nil
	}
	return write(after)
}

// Save puts s in place of every setting but the switches Update keeps. It
// is for settings made whole, as a test's are: saving a copy read earlier
// undoes whatever was written since, so a change goes through Update.
func Save(s Settings) error {
	return Update(func(cur *Settings) error {
		*cur = s
		return nil
	})
}

// SetComputerUse writes computer use's switch, and nothing else. The caller
// is the one binding that may: YourComputerAPI.SetComputerUse, after the
// native confirmation when it turns it on.
func SetComputerUse(on bool) error {
	return update(func(s *Settings) error { s.ComputerUse.On = on; return nil })
}

// SetKeepWhatAgentSaw writes whether screenshots are kept, and nothing
// else.
func SetKeepWhatAgentSaw(on bool) error {
	return update(func(s *Settings) error { s.ComputerUse.Keep = on; return nil })
}

// SetWhatsNewSeen writes the version whose What's new the person last saw,
// and nothing else.
func SetWhatsNewSeen(version string) error {
	return Update(func(s *Settings) error { s.WhatsNewSeen = version; return nil })
}

// SetMeetingNotesOn writes Meeting notes' switch and nothing else. The
// caller is the one binding that may: MeetingAPI's TurnOn after the native
// confirmation, and its TurnOff.
func SetMeetingNotesOn(on bool) error {
	return update(func(s *Settings) error { s.MeetingNotes.On = on; return nil })
}

// SetMeetingAutomatic adds a meeting app to the list whose calls are
// recorded without asking, or takes it off, and writes nothing else. The
// caller is the one binding that may: MeetingAPI's SetAutomatic, after the
// native confirmation when it adds.
func SetMeetingAutomatic(key string, on bool) error {
	return update(func(s *Settings) error {
		list := slices.DeleteFunc(slices.Clone(s.MeetingNotes.Automatic), func(k string) bool { return k == key })
		if on {
			list = append(list, key)
		}
		s.MeetingNotes.Automatic = list
		return nil
	})
}

// SetMeetingSendToAssistant writes whether transcripts go to the Assistant,
// and nothing else. The caller is the one binding that may: MeetingAPI's
// SetSendToAssistant, after the native confirmation when it turns it on.
func SetMeetingSendToAssistant(on bool) error {
	return update(func(s *Settings) error { s.MeetingNotes.SendToAssistant = on; return nil })
}

// SetUnsafeMode writes the Unsafe Mode switch and nothing else. The caller
// is the one binding that may: RunAPI.SetUnsafeMode, after the native
// confirmation and the image's pull when it is turning it on.
func SetUnsafeMode(on bool) error {
	return update(func(s *Settings) error { s.UnsafeMode = on; return nil })
}

// SetAssistantRunsWithoutAsking writes whether the Assistant's runs start
// without the agreed-run dialog, and nothing else. The caller is the one
// binding that may: PersistentAPI.SetAssistantRunsWithoutAsking, after the
// native confirmation when it turns it on.
func SetAssistantRunsWithoutAsking(on bool) error {
	return update(func(s *Settings) error { s.AssistantRunsWithoutAsking = on; return nil })
}

// SetScreeningOff writes whether a library application's own script
// screening is lifted, and nothing else. No binding of this version calls
// it: the person's list of applications holds each server's variables.
func SetScreeningOff(id string, lifted bool) error {
	return update(func(s *Settings) error {
		s.ScreeningOff = slices.DeleteFunc(s.ScreeningOff, func(x string) bool { return x == id })
		if lifted {
			s.ScreeningOff = append(s.ScreeningOff, id)
			slices.Sort(s.ScreeningOff)
		}
		return nil
	})
}

// IsScreeningOff says the person lifted the application server's own
// script screening.
func (s Settings) IsScreeningOff(id string) bool { return slices.Contains(s.ScreeningOff, id) }

// write replaces the settings file whole, by rename, so a crash or a full
// disk leaves the previous one. Its permissions are 0600: it may carry a
// token when the keychain is unavailable.
func write(raw []byte) error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	// The replacement keeps the permissions of the file that is there.
	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("chmod %s: %w", path, err)
	}
	if err := dirpublish.ReplaceFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("the settings could not be saved, and the ones there are kept: %w", err)
	}
	return nil
}

// SetOnboarded records that the first-run wizard has been completed or
// skipped, so it does not reopen on the next start. It is idempotent: a
// no-op when the flag is already set, and it writes a fresh settings file
// (with the shippable default registry) when none exists yet.
func SetOnboarded() error {
	return Update(func(s *Settings) error { s.Onboarded = true; return nil })
}

// Normalize canonicalizes a registry URL for storage and comparison.
func Normalize(regURL string) string {
	return strings.TrimRight(strings.TrimSpace(regURL), "/")
}

// Find returns the entry matching regURL (trailing slashes ignored), or nil.
func (s *Settings) Find(regURL string) *Registry {
	want := Normalize(regURL)
	for i := range s.Registries {
		if Normalize(s.Registries[i].URL) == want {
			return &s.Registries[i]
		}
	}
	return nil
}

// Upsert replaces the entry with e.URL or appends a new one.
func (s *Settings) Upsert(e Registry) {
	e.URL = Normalize(e.URL)
	if cur := s.Find(e.URL); cur != nil {
		*cur = e
		return
	}
	s.Registries = append(s.Registries, e)
}

// Remove deletes the entry for regURL, reporting whether one was present.
func (s *Settings) Remove(regURL string) bool {
	want := Normalize(regURL)
	for i := range s.Registries {
		if Normalize(s.Registries[i].URL) == want {
			s.Registries = append(s.Registries[:i], s.Registries[i+1:]...)
			if Normalize(s.DefaultRegistry) == want {
				s.DefaultRegistry = ""
				if len(s.Registries) > 0 {
					s.DefaultRegistry = s.Registries[0].URL
				}
			}
			return true
		}
	}
	return false
}

// Host extracts the host (the keyring account key) from a registry URL.
func Host(regURL string) (string, error) {
	u, err := url.Parse(regURL)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid registry URL %q", regURL)
	}
	return u.Host, nil
}

// ValidateURL rejects anything that is not a plain http(s) base URL. Its
// refusals name the address without any userinfo typed into it, since a
// message is shown on screen and may be pasted elsewhere.
func ValidateURL(regURL string) error {
	u, err := url.Parse(regURL)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("invalid registry URL: %w", err)
	}
	shown := ShownURL(regURL)
	if u.Host == "" || u.Hostname() == "" {
		return fmt.Errorf("registry URL %q has no host", shown)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		// The keychain token is keyed by host, so a plain-http registry at
		// a real host would carry the same PAT in clear.
		// A dev stack on this machine keeps http.
		if h := u.Hostname(); h == "localhost" || strings.HasSuffix(h, ".localhost") {
			return nil
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
			return nil
		}
		return fmt.Errorf("registry URL %q must use https off this machine: the token would travel in clear", shown)
	default:
		return fmt.Errorf("registry URL must be https (or http on this machine), got %q", shown)
	}
}

// ShownURL is an address as a message may show it: as typed, less any
// userinfo (a name, a password or a token before the "@"). An address that
// does not parse is not shown at all.
func ShownURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "the address entered"
	}
	u.User = nil
	return u.String()
}

// TokenFor resolves the PAT for a registry: the OS keychain first, then the
// settings-file fallback. Empty means anonymous.
//
// Only the two sign-ins this app keeps are ever returned, each for a URL of
// its own registry's origin (SignInFor): a registry only the CLI signed in
// to, or a listed registry that is neither sign-in, gets nothing. The token is read under
// the sign-in's own registry host, not the host as the caller spelled it.
// A URL ValidateURL refuses gets no token either: the keychain keys a token
// by host alone, so without this an http:// spelling of a signed-in https
// registry, which a page can pass, would be handed that registry's token to
// send in clear.
func TokenFor(regURL string) string {
	token, _ := lookupToken(regURL)
	return token
}

// TokenSource reports where the credential TokenFor would return for regURL
// lives: "keyring", "file", or "" (none).
func TokenSource(regURL string) string {
	_, src := lookupToken(regURL)
	return src
}

func lookupToken(regURL string) (token, source string) {
	if ValidateURL(regURL) != nil {
		return "", ""
	}
	// A settings file that cannot be read names no self-hosted registry;
	// the SecureAgentry sign-in needs nothing from it.
	s, err := Load()
	if err != nil {
		s = Settings{}
	}
	_, reg := s.SignInFor(regURL)
	if reg == "" {
		return "", ""
	}
	if host, err := Host(reg); err == nil {
		if token, err := keyring.Get(KeyringService, host); err == nil && token != "" {
			return token, "keyring"
		}
	}
	if e := s.Find(reg); e != nil && e.Token != "" {
		return e.Token, "file"
	}
	return "", ""
}

// StoreToken saves a PAT for a registry: keychain first, settings-file
// fallback. It returns where the token landed ("keyring" or "file"). The
// registry must be one of the two this app signs in to (SignInFor), and
// the token is stored under that sign-in's registry host.
func StoreToken(regURL, token string) (string, error) {
	cur, err := Load()
	if err != nil {
		return "", err
	}
	_, reg := cur.SignInFor(regURL)
	if reg == "" {
		if err := cur.Admit(regURL); err != nil {
			return "", err
		}
		return "", fmt.Errorf("add %s to Settings before signing in to it", DisplayOrigin(regURL))
	}
	regURL = reg
	host, err := Host(regURL)
	if err != nil {
		return "", err
	}
	if kerr := keyring.Set(KeyringService, host, token); kerr == nil {
		// A stale file-fallback copy must not linger once the keychain works.
		err := Update(func(s *Settings) error {
			if e := s.Find(regURL); e != nil {
				e.Token = ""
			}
			return nil
		})
		if err != nil {
			return "keyring", fmt.Errorf("token stored in keychain, but clearing the file fallback failed: %w", err)
		}
		return "keyring", nil
	}
	err = Update(func(s *Settings) error {
		e := s.Find(regURL)
		if e == nil {
			s.Upsert(Registry{URL: regURL})
			e = s.Find(regURL)
		}
		e.Token = token
		return nil
	})
	if err != nil {
		return "", err
	}
	return "file", nil
}

// DeleteToken removes the stored PAT for a registry from both stores,
// under the address as given and under the registry of the sign-in it
// belongs to, so another spelling of the same origin signs it out too.
func DeleteToken(regURL string) error {
	s, err := Load()
	if err != nil {
		return err
	}
	urls := []string{regURL}
	if _, reg := s.SignInFor(regURL); reg != "" && reg != Normalize(regURL) {
		urls = append(urls, reg)
	}
	for _, u := range urls {
		if host, err := Host(u); err == nil {
			// ErrNotFound is fine; any other keychain error still lets the
			// file fallback be cleared below.
			_ = keyring.Delete(KeyringService, host)
		}
	}
	return Update(func(s *Settings) error {
		for _, u := range urls {
			if e := s.Find(u); e != nil {
				e.Token = ""
			}
		}
		return nil
	})
}

// ForgetKeychain removes every keychain entry under KeyringService: the
// registry tokens of both clients and the CLI's model keys. Nothing stored
// is not an error. It is the uninstaller's "also remove my sign-in"
// (internal/uninstall) and nothing in the running app calls it.
func ForgetKeychain() error {
	err := keyring.DeleteAll(KeyringService)
	if err == nil || errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
