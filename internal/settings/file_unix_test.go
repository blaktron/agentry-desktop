//go:build linux || darwin

package settings

import (
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
)

// TestAFailedWriteKeepsTheSettings: with room for only part of the file, as
// on a disk that fills, a save fails and the settings from before it stay.
func TestAFailedWriteKeepsTheSettings(t *testing.T) {
	isolate(t)
	want := Settings{DefaultRegistry: "https://example.test", Onboarded: true, Registries: []Registry{{URL: "https://example.test"}}}
	if err := Save(want); err != nil {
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

	// A file size limit fails the write as a full disk does. Go's own files
	// are written before and after it, not under it.
	signal.Ignore(syscall.SIGXFSZ)
	defer signal.Reset(syscall.SIGXFSZ)
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Skipf("no file size limit here: %v", err)
	}
	small := limit
	small.Cur = 64
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &small); err != nil {
		t.Skipf("no file size limit here: %v", err)
	}
	err = Update(func(s *Settings) error {
		s.HomeAgent = strings.Repeat("a", 4096)
		return nil
	})
	if rerr := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); rerr != nil {
		t.Fatal(rerr)
	}

	if err == nil || !strings.Contains(err.Error(), "could not be saved") {
		t.Errorf("a save with no room answered %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Errorf("the file is now %q (%v), want %q", after, err, before)
	}
	if s, err := Load(); err != nil || !s.Onboarded {
		t.Errorf("the settings after it: %+v, %v", s, err)
	}
}
