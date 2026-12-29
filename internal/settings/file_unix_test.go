//go:build linux || darwin

package settings

import (
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
)

// noRoomEnv makes this test binary, started again, the process that changes
// the settings with no room for them.
const noRoomEnv = "SETTINGS_TEST_NO_ROOM"

// TestAFailedWriteKeepsTheSettings: with room for only part of the file, as
// on a disk that fills, a save fails and the settings from before it stay.
// A file size limit stands in for the full disk; it holds for a whole
// process, so the save is made in one of its own.
func TestAFailedWriteKeepsTheSettings(t *testing.T) {
	if os.Getenv(noRoomEnv) != "" {
		changeWithNoRoom(t)
		return
	}
	isolate(t)
	if err := Save(Settings{DefaultRegistry: "https://example.test", Onboarded: true, Registries: []Registry{{URL: "https://example.test"}}}); err != nil {
		t.Fatal(err)
	}
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestAFailedWriteKeepsTheSettings$") //nolint:gosec // this test binary
	cmd.Env = append(os.Environ(), noRoomEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("the save with no room: %v\n%s", err, out)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Errorf("the file is now %q (%v), want %q", after, err, before)
	}
	if s, err := Load(); err != nil || !s.Onboarded {
		t.Errorf("the settings after it: %+v, %v", s, err)
	}
}

func changeWithNoRoom(t *testing.T) {
	signal.Ignore(syscall.SIGXFSZ)
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	small := limit
	small.Cur = 64
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &small); err != nil {
		t.Fatal(err)
	}
	err := Update(func(s *Settings) error {
		s.HomeAgent = strings.Repeat("a", 4096)
		return nil
	})
	if rerr := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); rerr != nil {
		t.Fatal(rerr)
	}
	if err == nil || !strings.Contains(err.Error(), "could not be saved") {
		t.Errorf("a save with no room answered %v", err)
	}
}
