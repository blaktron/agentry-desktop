package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/configdir"
	"github.com/blaktron/agentry-cli/pkg/runner/engine"
	"github.com/blaktron/agentry-cli/pkg/runner/policy"
	"github.com/blaktron/agentry-cli/pkg/runner/session"

	"github.com/blaktron/agentry-desktop/internal/hostedrun"
	"github.com/blaktron/agentry-desktop/internal/run"
	"github.com/blaktron/agentry-desktop/internal/settings"
)

// Run defaults: the timeout and max turns in the runner policy the CLI
// shares, and where runs go and the output folder in desktop.yaml, written
// only by Go. The saved output folder is admitted at run time because Go
// reads it from its own settings file, as an output folder only; no default
// is a consent.

// runDefaultsApp is an App whose directory picker answers dir, under a
// settings file and a runner home of the test's own.
func runDefaultsApp(t *testing.T, dir string) (*App, *SettingsAPI) {
	t.Helper()
	t.Setenv(configdir.EnvVar, t.TempDir())
	t.Setenv(policy.HomeEnv, t.TempDir())
	app := &App{
		ctx:           context.Background(),
		confirm:       func(context.Context, string, string) (bool, error) { return false, nil },
		pickDirectory: func(context.Context, string) (string, error) { return dir, nil },
	}
	return app, &SettingsAPI{app: app}
}

func TestTheSavedOutputFolderIsAdmittedAsAnOutputFolderOnly(t *testing.T) {
	saved := t.TempDir()
	app, s := runDefaultsApp(t, saved)
	v, err := s.ChooseDefaultOutputDir()
	if err != nil {
		t.Fatal(err)
	}
	if v.OutputDir != saved {
		t.Fatalf("the saved folder reads back as %q, want %q", v.OutputDir, saved)
	}
	st, _ := settings.Load()
	if st.DefaultOutputDir != saved {
		t.Fatalf("desktop.yaml holds %q, want the picker's %q", st.DefaultOutputDir, saved)
	}

	// Signed in to a registry nobody answers at, so a run In Agentry gets
	// past its sign-in check to the path gate and fails, if it passes the
	// gate, only on the upload.
	const reg = "http://127.0.0.1:1"
	st.Upsert(settings.Registry{URL: reg, Token: "agy_run_defaults_test"})
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}

	r := &RunAPI{app: app, runnerHomeDir: t.TempDir()}
	refusedAsTyped := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "not chosen through the file dialog") {
			t.Errorf("%s: err = %v, want the picker refusal", what, err)
		}
	}
	passedTheGate := func(what string, err error) {
		t.Helper()
		if err != nil && strings.Contains(err.Error(), "not chosen through the file dialog") {
			t.Errorf("%s: the saved output folder was refused: %v", what, err)
		}
	}

	// As the output folder of a run, a session or a run In Agentry, the
	// saved folder passes the picked-path gate in a session that never
	// picked it.
	passedTheGate("the gates, output", r.runGates("acme/x@1.0.0", nil, saved, false, false, false))
	_, err = r.StartSession("https://r.example", "acme/x@1.0.0", "go", nil, saved, nil, 0, false, nil, false, false, nil, false, nil, nil, nil, "", "")
	passedTheGate("StartSession", err)
	_, err = r.StartHostedRun(reg, "acme/x@1.0.0", "go", nil, saved, nil, nil, false, false, nil, "")
	passedTheGate("StartHostedRun", err)
	if err == nil || strings.Contains(err.Error(), "sign in") {
		t.Fatalf("StartHostedRun stopped before the path gate: %v", err)
	}
	_, err = r.AttachHostedRun(reg, saved)
	passedTheGate("AttachHostedRun", err)

	// Never as an input: a file inside it, or the folder itself, is refused
	// unless a picker returned it in this session.
	refusedAsTyped("an input inside the saved folder",
		r.runGates("acme/x@1.0.0", []string{filepath.Join(saved, "notes.txt")}, saved, false, false, false))
	refusedAsTyped("the saved folder as an input",
		r.runGates("acme/x@1.0.0", []string{saved}, "", false, false, false))
	_, err = r.StartHostedRun(reg, "acme/x@1.0.0", "go", []string{filepath.Join(saved, "notes.txt")}, saved, nil, nil, false, false, nil, "")
	refusedAsTyped("an input inside the saved folder, In Agentry", err)

	// A path the page sends as "the default" that is not the saved one is
	// refused: a folder under it, a sibling, a traversal.
	for _, p := range []string{filepath.Join(saved, "sub"), saved + "-sibling", filepath.Join(saved, "..", "elsewhere")} {
		refusedAsTyped("output "+p, r.runGates("acme/x@1.0.0", nil, p, false, false, false))
	}

	// Cleared, the folder is a typed path again.
	if _, err := s.ClearDefaultOutputDir(); err != nil {
		t.Fatal(err)
	}
	refusedAsTyped("the cleared folder", r.runGates("acme/x@1.0.0", nil, saved, false, false, false))
}

func TestChoosingTheOutputFolderDoesNotPickItForInputs(t *testing.T) {
	// The Run defaults picker chooses an output folder: it records nothing in
	// this session's picked set, so it admits no input either.
	saved := t.TempDir()
	app, s := runDefaultsApp(t, saved)
	if _, err := s.ChooseDefaultOutputDir(); err != nil {
		t.Fatal(err)
	}
	if err := app.requirePicked("input", filepath.Join(saved, "a.txt")); err == nil {
		t.Fatal("choosing the default output folder admitted an input inside it")
	}
}

// A folder on a network share cannot be given to a run's containers on
// Windows: it is refused as it is picked, in the engine's words, and the
// folder saved before stays. A folder on a drive is saved, and elsewhere the
// rule holds nothing.
func TestAFolderTheContainersCannotBeGivenIsRefusedWhenPicked(t *testing.T) {
	const share, drive = `\\nas\team\runs`, `D:\runs`
	app, s := runDefaultsApp(t, drive)
	containersOS = "windows"
	t.Cleanup(func() { containersOS = runtime.GOOS })
	if v, err := s.ChooseDefaultOutputDir(); err != nil || v.OutputDir != drive {
		t.Fatalf("a folder on a drive: %+v, %v", v, err)
	}
	why := "The output folder " + share + " " + engine.CheckMountable(share, "windows").Error() + "."
	if !strings.Contains(why, "network share") {
		t.Fatalf("the engine's words changed: %s", why)
	}
	app.pickDirectory = func(context.Context, string) (string, error) { return share, nil }
	if _, err := s.ChooseDefaultOutputDir(); err == nil || err.Error() != why {
		t.Fatalf("a folder on a share: %v\nwant %s", err, why)
	}
	if st, err := settings.Load(); err != nil || st.DefaultOutputDir != drive {
		t.Fatalf("the refused folder changed the saved one: %q, %v", st.DefaultOutputDir, err)
	}
	r := &RunAPI{app: app}
	if got := r.OutputFolderRefusal(share); got != why {
		t.Errorf("the run setup is told %q, want %q", got, why)
	}
	for _, dir := range []string{"", drive} {
		if got := r.OutputFolderRefusal(dir); got != "" {
			t.Errorf("the run setup is told %q of %q", got, dir)
		}
	}
	containersOS = "linux"
	if got := r.OutputFolderRefusal(share); got != "" {
		t.Errorf("on Linux the run setup is told %q", got)
	}
}

func TestACancelledPickerKeepsTheSavedFolder(t *testing.T) {
	saved := t.TempDir()
	app, s := runDefaultsApp(t, saved)
	if _, err := s.ChooseDefaultOutputDir(); err != nil {
		t.Fatal(err)
	}
	app.pickDirectory = func(context.Context, string) (string, error) { return "", nil }
	v, err := s.ChooseDefaultOutputDir()
	if err != nil {
		t.Fatal(err)
	}
	if v.OutputDir != saved {
		t.Fatalf("a cancelled picker changed the folder to %q", v.OutputDir)
	}
}

func TestNoDefaultIsAConsent(t *testing.T) {
	// With every default saved, a run that needs a consent still asks it in
	// the native dialog, and the dialog's No still refuses.
	saved := t.TempDir()
	app, s := runDefaultsApp(t, saved)
	if _, err := s.ChooseDefaultOutputDir(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetRunWhere(settings.RunWhereAgentry); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetRunBudgets(300, 10); err != nil {
		t.Fatal(err)
	}
	asked := 0
	app.confirm = func(context.Context, string, string) (bool, error) { asked++; return false, nil }
	r := &RunAPI{app: app, runnerHomeDir: t.TempDir()}
	for name, flags := range map[string][3]bool{
		"unsigned": {true, false, false}, "unscanned": {false, false, true},
	} {
		err := r.runGates("acme/x@1.0.0", nil, saved, flags[0], flags[1], flags[2])
		if err == nil || !strings.Contains(err.Error(), "not confirmed") {
			t.Errorf("%s with every default saved: err = %v, want the dialog's refusal", name, err)
		}
	}
	if asked != 2 {
		t.Fatalf("dialogs raised = %d, want one per consent", asked)
	}
	// A vulnerable server's consent is no default either: with Unsafe Mode
	// off it is refused outright.
	if err := r.runGates("acme/x@1.0.0", nil, saved, false, true, false); err == nil || !strings.Contains(err.Error(), "only in Unsafe Mode") || asked != 2 {
		t.Errorf("vulnerable MCP with every default saved: err = %v, dialogs %d, want the refusal and no dialog", err, asked)
	}
}

func TestWhereToRunIsOneOfTwo(t *testing.T) {
	_, s := runDefaultsApp(t, "")
	v, err := s.RunDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if v.Where != settings.RunWhereHere {
		t.Fatalf("with nothing saved, runs go %q, want this computer", v.Where)
	}
	if v, err = s.SetRunWhere(settings.RunWhereAgentry); err != nil || v.Where != settings.RunWhereAgentry {
		t.Fatalf("SetRunWhere(agentry) = %+v, %v", v, err)
	}
	if st, _ := settings.Load(); st.RunWhere != settings.RunWhereAgentry {
		t.Fatalf("desktop.yaml holds %q", st.RunWhere)
	}
	for _, bad := range []string{"", "cloud", "Agentry", "here;rm"} {
		if _, err := s.SetRunWhere(bad); err == nil {
			t.Errorf("SetRunWhere(%q) was accepted", bad)
		}
	}
	if st, _ := settings.Load(); st.RunWhere != settings.RunWhereAgentry {
		t.Fatalf("a refused value changed desktop.yaml to %q", st.RunWhere)
	}
}

func TestRunDefaultsReadTheBudgetsThePolicyHolds(t *testing.T) {
	_, s := runDefaultsApp(t, "")
	v, err := s.RunDefaults()
	if err != nil {
		t.Fatal(err)
	}
	def := policy.Default().Budgets
	if v.TimeoutSeconds != def.TimeoutSeconds || v.MaxTurns != def.MaxTurns {
		t.Fatalf("with no policy, the defaults read %d s / %d turns, want the policy's %d / %d", v.TimeoutSeconds, v.MaxTurns, def.TimeoutSeconds, def.MaxTurns)
	}
	if v, err = s.SetRunBudgets(1200, 0); err != nil || v.TimeoutSeconds != 1200 || v.MaxTurns != 0 {
		t.Fatalf("SetRunBudgets(1200, 0) = %+v, %v", v, err)
	}
	if _, err := s.SetRunBudgets(0, 5); err == nil {
		t.Fatal("a zero timeout was accepted")
	}
}

func TestEachRunGetsItsOwnFolderInsideTheSavedOne(t *testing.T) {
	// Every run shares the saved folder, so none is handed the folder
	// itself: the agent's output mount is read-write, and one run must not
	// see or change what another left. A folder picked for one run is that
	// run's.
	saved := t.TempDir()
	app, s := runDefaultsApp(t, saved)
	if _, err := s.ChooseDefaultOutputDir(); err != nil {
		t.Fatal(err)
	}
	var got []run.Request
	r := &RunAPI{app: app, runnerHomeDir: t.TempDir(),
		engineRun: func(_ context.Context, req run.Request, _ io.Writer) (*run.Result, error) {
			got = append(got, req)
			return &run.Result{}, nil
		}}
	if _, err := r.RunAgent("https://r.example", "acme/x@1.0.0", "go", nil, saved, nil, 0, 0, false, nil, false, false, nil, false, nil, nil, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	picked := t.TempDir()
	app.markPicked(picked)
	if _, err := r.RunAgent("https://r.example", "acme/x@1.0.0", "go", nil, picked, nil, 0, 0, false, nil, false, false, nil, false, nil, nil, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].OutDirIsRoot || got[1].OutDirIsRoot {
		t.Fatalf("OutDirIsRoot = %v, want the saved folder a root and the picked one not", got)
	}
}

func TestARunInAgentryLandsInItsOwnFolderInsideTheSavedOne(t *testing.T) {
	saved := t.TempDir()
	_, s := runDefaultsApp(t, saved)
	if _, err := s.ChooseDefaultOutputDir(); err != nil {
		t.Fatal(err)
	}
	run := &hostedrun.Run{ID: "3f2a9c1d", Ref: "acme/notes@1.0.0"}
	got, err := hostedOutDir(saved, run)
	if err != nil || got != filepath.Join(saved, "acme-notes-3f2a9c1d") {
		t.Fatalf("hostedOutDir(saved) = %q, %v; want acme-notes-3f2a9c1d inside it", got, err)
	}
	picked := t.TempDir()
	if got, err := hostedOutDir(picked, run); err != nil || got != picked {
		t.Fatalf("hostedOutDir(picked) = %q, %v; want the picked folder as it is", got, err)
	}
}

// Run defaults' Chat idle timeout: none by default, kept in desktop.yaml and
// never in the runner policy the CLI's chats read, refused outside none to a
// week with the file left as it was.
func TestTheChatIdleTimeoutIsKeptInDesktopYAML(t *testing.T) {
	_, s := runDefaultsApp(t, "")
	v, err := s.RunDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if v.ChatIdleTimeoutSeconds != 0 {
		t.Fatalf("a fresh Run defaults has a chat idle timeout of %d s, want none", v.ChatIdleTimeoutSeconds)
	}
	if v, err = s.SetChatIdleTimeout(1800); err != nil || v.ChatIdleTimeoutSeconds != 1800 {
		t.Fatalf("SetChatIdleTimeout(1800) = %+v, %v", v, err)
	}
	if st, _ := settings.Load(); st.ChatIdleTimeoutSeconds != 1800 {
		t.Fatalf("desktop.yaml holds %d, want 1800", st.ChatIdleTimeoutSeconds)
	}
	for _, bad := range []int{-60, 90, settings.MaxChatIdleTimeoutSeconds + 60} {
		if _, err := s.SetChatIdleTimeout(bad); err == nil {
			t.Errorf("SetChatIdleTimeout(%d) was accepted", bad)
		}
	}
	if st, _ := settings.Load(); st.ChatIdleTimeoutSeconds != 1800 {
		t.Fatalf("a refused value changed desktop.yaml to %d", st.ChatIdleTimeoutSeconds)
	}
	if path, _ := policy.DefaultPath(); func() bool { _, err := os.Stat(path); return err == nil }() {
		t.Errorf("the runner policy %s was written; the chat idle timeout is the desktop's own", path)
	}
	if v, err = s.SetChatIdleTimeout(0); err != nil || v.ChatIdleTimeoutSeconds != 0 {
		t.Fatalf("SetChatIdleTimeout(0) = %+v, %v", v, err)
	}
}

// The next chat on this computer takes the Chat idle timeout from
// desktop.yaml, none until one is chosen; a value the save would refuse,
// put there by hand, refuses the chat rather than dropping the limit.
func TestTheNextChatTakesTheChatIdleTimeout(t *testing.T) {
	app, s := runDefaultsApp(t, "")
	var got []int
	r := &RunAPI{app: app, runnerHomeDir: t.TempDir(), newRunID: func() (string, error) { return "ab12cd34", nil }}
	r.engineSession = func(_ context.Context, req run.Request, _ io.Writer) (localSession, error) {
		got = append(got, req.ChatIdleTimeoutSeconds)
		events := make(chan session.Event)
		close(events)
		return &fakeChat{f: &fakeEngine{}, id: req.RunID, events: events}, nil
	}
	chat := func() error {
		_, err := r.StartSession("https://r.example", "acme/agent@1.0.0", "", nil, "", nil, -1, false, nil, false, false, nil, false, nil, nil, nil, "", "")
		if err == nil {
			_, err = r.EndSession(false)
		}
		return err
	}
	if err := chat(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetChatIdleTimeout(600); err != nil {
		t.Fatal(err)
	}
	if err := chat(); err != nil {
		t.Fatal(err)
	}
	if want := []int{0, 600}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the chats were started with idle timeouts %v, want %v", got, want)
	}

	st, _ := settings.Load()
	st.ChatIdleTimeoutSeconds = -5
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if err := chat(); err == nil || !strings.Contains(err.Error(), "Chat idle timeout") {
		t.Fatalf("a hand-edited idle timeout of -5: err = %v, want the chat refused", err)
	}
	if len(got) != 2 {
		t.Fatalf("the refused chat reached the engine: %v", got)
	}
}

// Run defaults' no-limit switch for the built-in agents: on by default,
// written to desktop.yaml by its own binding, read back in the view, and
// never in the runner policy the CLI shares.
func TestTheBuiltinAgentsSwitchIsOnByDefaultAndSavedInDesktopYAMLOnly(t *testing.T) {
	_, s := runDefaultsApp(t, "")
	v, err := s.RunDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if !v.BuiltinNoLimit {
		t.Fatal("the switch is off by default")
	}
	before, _ := os.ReadFile(filepath.Join(os.Getenv(policy.HomeEnv), "policy.yaml"))
	if v, err = s.SetBuiltinNoLimit(false); err != nil || v.BuiltinNoLimit {
		t.Fatalf("turning it off: %+v, %v", v, err)
	}
	if st, _ := settings.Load(); st.BuiltinNoLimitOn() {
		t.Fatal("desktop.yaml does not hold the switch")
	}
	if after, _ := os.ReadFile(filepath.Join(os.Getenv(policy.HomeEnv), "policy.yaml")); string(after) != string(before) {
		t.Fatal("the switch changed the runner policy")
	}
	if v.TimeoutSeconds != policy.Default().Budgets.TimeoutSeconds || v.MaxTurns != policy.Default().Budgets.MaxTurns {
		t.Fatalf("the policy's budgets read %d s and %d turns, want them unchanged", v.TimeoutSeconds, v.MaxTurns)
	}
	if v, err = s.SetRunWhere(settings.RunWhereAgentry); err != nil || v.BuiltinNoLimit {
		t.Fatalf("another setting's save: %+v, %v", v, err)
	}
	if v, err = s.SetBuiltinNoLimit(true); err != nil || !v.BuiltinNoLimit {
		t.Fatalf("turning it on again: %+v, %v", v, err)
	}
}

// withMemory makes this computer's memory total bytes for the test.
func withMemory(t *testing.T, total uint64) {
	t.Helper()
	old := memoryTotal
	memoryTotal = func() (uint64, error) { return total, nil }
	t.Cleanup(func() { memoryTotal = old })
}

// Runs at once is one until it is changed, offered up to the ceiling this
// computer's memory sets, refused past it, and applied to the run slots as
// it is saved; a number the file holds past the ceiling reads as the
// ceiling, and the app starts with the number in effect.
func TestRunsAtOnceFollowsTheMemory(t *testing.T) {
	_, s := runDefaultsApp(t, "")
	s.run = &RunAPI{app: s.app}
	withMemory(t, 32<<30)
	withVM(t, run.VM{}, nil)
	v, err := s.RunDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if v.RunsAtOnce != 1 || v.RunsAtOnceMax != 6 || v.RunsAtOnceLine != "This computer has 32 GB of memory, so up to 6 runs can run at once." {
		t.Fatalf("with nothing saved: %d of %d, %q", v.RunsAtOnce, v.RunsAtOnceMax, v.RunsAtOnceLine)
	}
	for _, bad := range []int{0, -1, 7} {
		if _, err := s.SetRunsAtOnce(bad); err == nil {
			t.Errorf("SetRunsAtOnce(%d) was accepted", bad)
		}
	}
	if v, err = s.SetRunsAtOnce(4); err != nil || v.RunsAtOnce != 4 {
		t.Fatalf("SetRunsAtOnce(4) = %+v, %v", v, err)
	}
	if s.run.runsAtOnce != 4 {
		t.Fatalf("the run slots hold %d", s.run.runsAtOnce)
	}

	// The same file on a smaller computer reads as its ceiling.
	withMemory(t, 16<<30)
	if v, err = s.RunDefaults(); err != nil || v.RunsAtOnce != 2 || v.RunsAtOnceMax != 2 {
		t.Fatalf("on 16 GB: %+v, %v", v, err)
	}
	r := &RunAPI{app: s.app}
	r.applyRunsAtOnce()
	if r.runsAtOnce != 2 {
		t.Fatalf("the app started with %d at once on 16 GB", r.runsAtOnce)
	}
	withMemory(t, 128<<30)
	if v, _ = s.RunDefaults(); v.RunsAtOnceMax != 20 || v.RunsAtOnce != 4 {
		t.Fatalf("on 128 GB: %d of %d", v.RunsAtOnce, v.RunsAtOnceMax)
	}
	withMemory(t, 0)
	if v, _ = s.RunDefaults(); v.RunsAtOnceMax != 2 || !strings.Contains(v.RunsAtOnceLine, "could not be read") {
		t.Fatalf("with the memory unread: %d, %q", v.RunsAtOnceMax, v.RunsAtOnceLine)
	}
}

// withVM makes the engine's virtual machine vm for the test, and its resize
// resize (nil refuses); a resize that succeeds gives the machine its size.
func withVM(t *testing.T, vm run.VM, resize func(memGiB, cpus int) error) {
	t.Helper()
	oldVM, oldResize := engineVM, resizeVM
	engineVM = func(context.Context) run.VM { return vm }
	resizeVM = func(_ context.Context, _ run.VM, memGiB, cpus int, _ io.Writer) error {
		if resize == nil {
			t.Fatal("the machine was resized")
		}
		if err := resize(memGiB, cpus); err != nil {
			return err
		}
		vm.MemoryBytes = uint64(memGiB) << 30
		return nil
	}
	t.Cleanup(func() { engineVM, resizeVM = oldVM, oldResize })
}

// Raising Runs at once past what the engine's virtual machine fits asks to
// give the machine more memory: Yes resizes it and saves the number, No
// saves the number it fits now, and a resize that fails saves nothing.
// Lowering the number, or a machine the app cannot resize, asks nothing.
func TestRaisingRunsAtOnceOffersToRaiseTheVMsMemory(t *testing.T) {
	app, s := runDefaultsApp(t, "")
	s.run = &RunAPI{app: app}
	withMemory(t, 32<<30)
	colima := run.VM{Kind: run.VMManaged, Name: "Agentry's engine", MemoryBytes: 2<<30 - 100<<20, Resizable: true}
	var asked []string
	answer := true
	app.confirm = func(_ context.Context, title, msg string) (bool, error) {
		asked = append(asked, title+" | "+msg)
		return answer, nil
	}
	var resized []int
	withVM(t, colima, func(memGiB, cpus int) error { resized = append(resized, memGiB, cpus); return nil })

	v, err := s.SetRunsAtOnce(3)
	if err != nil || v.RunsAtOnce != 3 {
		t.Fatalf("Yes: %+v, %v", v, err)
	}
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "Give Agentry's engine 8 GB of memory? | 3 runs at once need about 8 GB of memory in Agentry's engine's virtual machine, which has 2 GB now.") ||
		!strings.Contains(asked[0], "With No, Runs at once is set to 1, which its memory fits now.") {
		t.Fatalf("the question: %q", asked)
	}
	if len(resized) != 2 || resized[0] != 8 || resized[1] < 2 {
		t.Fatalf("resized to %v", resized)
	}
	if s.run.runsAtOnce != 3 {
		t.Fatalf("the slots hold %d", s.run.runsAtOnce)
	}

	// Lower: nothing is asked or resized.
	asked, resized = nil, nil
	if v, err = s.SetRunsAtOnce(2); err != nil || v.RunsAtOnce != 2 || len(asked) != 0 || len(resized) != 0 {
		t.Fatalf("lowering: %+v %v asked %d resized %v", v, err, len(asked), resized)
	}

	// No: the number the machine fits now, 3 in its 8 GB.
	answer = false
	if v, err = s.SetRunsAtOnce(5); err != nil || v.RunsAtOnce != 3 || len(resized) != 0 {
		t.Fatalf("No: %+v %v resized %v", v, err, resized)
	}

	// A resize that fails saves nothing.
	answer = true
	withVM(t, colima, func(int, int) error { return errors.New("colima start: exit status 1") })
	if _, err = s.SetRunsAtOnce(5); err == nil || !strings.Contains(err.Error(), "as it was") {
		t.Fatalf("a failed resize: %v", err)
	}
	if st, _ := settings.Load(); st.RunsAtOnce != 3 {
		t.Fatalf("a failed resize saved %d", st.RunsAtOnce)
	}

	// Busy: refused before the resize, nothing saved.
	s.run.holdLock()
	withVM(t, colima, nil)
	if _, err = s.SetRunsAtOnce(5); !errors.Is(err, errBusy) {
		t.Fatalf("while busy: %v", err)
	}
	s.run.release()

	// A machine the app cannot resize: saved as asked, nothing asked.
	asked = nil
	withVM(t, run.VM{Kind: run.VMDockerDesktop, Name: "Docker Desktop", MemoryBytes: 4 << 30}, nil)
	if v, err = s.SetRunsAtOnce(6); err != nil || v.RunsAtOnce != 6 || len(asked) != 0 {
		t.Fatalf("Docker Desktop: %+v %v asked %d", v, err, len(asked))
	}
}

// What Runs at once says of the engine's virtual machine.
func TestTheEngineMemoryLine(t *testing.T) {
	withMemory(t, 32<<30)
	for _, c := range []struct {
		vm    run.VM
		n     int
		line  string
		short bool
	}{
		{run.VM{}, 3, "", false},
		{run.VM{Kind: run.VMManaged, Name: "Agentry's engine"}, 3, "", false},
		{run.VM{Kind: run.VMManaged, Name: "Agentry's engine", MemoryBytes: 6 << 30, Resizable: true}, 2, "Agentry's engine has 6 GB of memory, enough for 2 runs at once.", false},
		{run.VM{Kind: run.VMManaged, Name: "Agentry's engine", MemoryBytes: 2 << 30, Resizable: true}, 3, "Agentry's engine has 2 GB of memory, enough for 1 run at once. 3 runs need about 8 GB: choose the number again to give it that memory.", true},
		{run.VM{Kind: run.VMDockerDesktop, Name: "Docker Desktop", MemoryBytes: 4 << 30}, 6, "Docker Desktop has 4 GB of memory, enough for 1 run at once. 6 runs need about 14 GB: raise its memory in Docker Desktop's own settings.", true},
	} {
		got := engineMemoryView(c.vm, c.n)
		if got.Line != c.line || got.Short != c.short {
			t.Errorf("%s at %d:\n got %q %v\nwant %q %v", c.vm.Name, c.n, got.Line, got.Short, c.line, c.short)
		}
	}
}
