package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestConcurrentChangesAllCount: changes made at once each add to what the
// others wrote, and a read beside them finds whole settings every time.
func TestConcurrentChangesAllCount(t *testing.T) {
	isolate(t)
	if err := Save(Settings{DefaultRegistry: "https://example.test", Onboarded: true, Registries: []Registry{{URL: "https://example.test"}}}); err != nil {
		t.Fatal(err)
	}
	const writers, each = 8, 25
	done := make(chan struct{})
	var readers, changes sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				s, err := Load()
				if err != nil {
					t.Errorf("a read beside the changes: %v", err)
					return
				}
				if !s.Onboarded || s.Find("https://example.test") == nil {
					t.Errorf("a read beside the changes found %+v", s)
					return
				}
			}
		})
	}
	for w := range writers {
		changes.Go(func() {
			for i := range each {
				err := Update(func(s *Settings) error {
					s.Registries = append(s.Registries, Registry{URL: fmt.Sprintf("https://r%d-%d.test", w, i)})
					return nil
				})
				if err != nil {
					t.Errorf("change %d of writer %d: %v", i, w, err)
				}
			}
		})
	}
	changes.Wait()
	close(done)
	readers.Wait()
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Registries) != 1+writers*each {
		t.Errorf("%d registries after %d changes, want %d", len(s.Registries), writers*each, 1+writers*each)
	}
}

// TestAFileWithNoSettingsIsNeverWrittenOver: a settings file that is there
// but empty, or that cannot be read, is an error that names it and says what
// to do, for a read and for every kind of change, and stays as it is. With
// it deleted the app starts fresh.
func TestAFileWithNoSettingsIsNeverWrittenOver(t *testing.T) {
	for name, content := range map[string]string{
		"empty":           "",
		"blank lines":     "\n \n",
		"only a comment":  "# mine\n",
		"zeros":           strings.Repeat("\x00", 64),
		"not settings":    "registries: [\n",
		"another content": "just words\n",
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			path, err := Path()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			for what, do := range map[string]func() error{
				"Load":             func() error { _, err := Load(); return err },
				"Update":           func() error { return Update(func(s *Settings) error { s.Onboarded = true; return nil }) },
				"Save":             func() error { return Save(Settings{Onboarded: true}) },
				"SetOnboarded":     SetOnboarded,
				"SetUnsafeMode":    func() error { return SetUnsafeMode(true) },
				"SetTheme":         func() error { return SetTheme("dark") },
				"PinToHome":        func() error { return PinToHome("acme/helper", "") },
				"SetHomeCardShown": func() error { return SetHomeCardShown(HomeLearn, false) },
			} {
				err := do()
				if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "delete the file to start with fresh settings") {
					t.Errorf("%s: %v", what, err)
				}
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != content {
				t.Errorf("the file is now %q (%v)", got, err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if s, err := Load(); err != nil || s.DefaultRegistry != DefaultRegistryURL {
				t.Errorf("with the file deleted: %+v, %v", s, err)
			}
		})
	}
}

// TestUpdateWritesOnlyAChange: a change that fails, or that changes
// nothing, writes nothing, and the file a change writes is private and
// alone in its folder.
func TestUpdateWritesOnlyAChange(t *testing.T) {
	isolate(t)
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := Update(func(*Settings) error { return nil }); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("no")
	if err := Update(func(s *Settings) error { s.Onboarded = true; return refused }); !errors.Is(err, refused) {
		t.Errorf("a refused change answered %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a settings file is there after no change: %v", err)
	}
	if err := SetOnboarded(); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetOnboarded(); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("setting what is already set wrote the file again (%v)", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("the settings folder holds %v (%v)", entries, err)
	}
}

// TestUpdateKeepsTheSwitchesWithOneWriter: a change cannot touch the
// switches that are turned on only after a confirmation.
func TestUpdateKeepsTheSwitchesWithOneWriter(t *testing.T) {
	isolate(t)
	if err := SetMeetingAutomatic("zoom", true); err != nil {
		t.Fatal(err)
	}
	if err := SetScreeningOff("blender", true); err != nil {
		t.Fatal(err)
	}
	err := Update(func(s *Settings) error {
		s.Onboarded = true
		s.UnsafeMode = true
		s.AssistantRunsWithoutAsking = true
		s.ComputerUse = ComputerUse{On: true, Keep: true}
		s.MeetingNotes.On = true
		s.MeetingNotes.SendToAssistant = true
		s.MeetingNotes.Automatic[0] = "teams"
		s.ScreeningOff[0] = "gimp"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !s.Onboarded || s.UnsafeMode || s.AssistantRunsWithoutAsking || s.ComputerUse != (ComputerUse{}) ||
		s.MeetingNotes.On || s.MeetingNotes.SendToAssistant ||
		len(s.MeetingNotes.Automatic) != 1 || s.MeetingNotes.Automatic[0] != "zoom" ||
		len(s.ScreeningOff) != 1 || s.ScreeningOff[0] != "blender" {
		t.Errorf("after a change that touched them: %+v", s)
	}
}

// TestOnlyTestsSaveWholeSettings: the app's code changes settings with
// Update. A Save of settings loaded earlier undoes what another change
// wrote in between.
func TestOnlyTestsSaveWholeSettings(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "frontend") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path) //nolint:gosec // this repository's own source
		if err != nil {
			return err
		}
		if strings.Contains(string(src), "settings.Save(") {
			t.Errorf("%s calls settings.Save: use settings.Update", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
