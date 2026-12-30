package meeting

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// errFull is the error a full disk gives a write.
var errFull = errors.New("no space left on device")

// fullDisk writes to f until room bytes have gone in, and then fails as a
// full disk does: what fits is written, and the rest is not.
type fullDisk struct {
	f    *os.File
	room int
}

func (d *fullDisk) Write(b []byte) (int, error) {
	n, err := d.f.Write(b[:min(len(b), d.room)])
	d.room -= n
	if err == nil && n < len(b) {
		err = &fs.PathError{Op: "write", Path: d.f.Name(), Err: errFull}
	}
	return n, err
}

// fill leaves the recording's tracks room bytes each, on top of what they
// have been given so far.
func fill(t *testing.T, m *Manager, room int) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, tr := range m.rec.tracks {
		tr.mu.Lock()
		if err := tr.w.Flush(); err != nil {
			t.Error(err)
		}
		tr.w = bufio.NewWriterSize(&fullDisk{f: tr.f, room: room}, 64<<10)
		tr.mu.Unlock()
	}
}

// wavEngine is the fake transcriber refusing what is not a WAV file, as a
// real one does.
type wavEngine struct{ *fakeEngine }

func (e wavEngine) Transcribe(ctx context.Context, req TranscribeRequest) (Transcription, error) {
	if _, err := readPCM16(req.Audio); err != nil {
		return Transcription{}, fmt.Errorf("%s: %w", filepath.Base(req.Audio), err)
	}
	return e.fakeEngine.Transcribe(ctx, req)
}

func newDiskHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarnessWith(t, func(m *Manager) { m.Engine = wavEngine{m.Engine.(*fakeEngine)} })
	h.set(func(s *Settings) { s.KeepAudio = true })
	h.rec.tracks = []fakeTrackSpec{{Me, "mic", speech(2 * SampleRate)}, {Them, "far", speech(2 * SampleRate)}}
	h.eng.byFile["mic.wav"] = []Segment{{Start: 0, End: 1, Text: "Morning."}}
	h.eng.byFile["far.wav"] = []Segment{{Start: 1, End: 2, Text: "Hello."}}
	return h
}

func (h *harness) unwrittenNotices() []Notice {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(h.raised), func(n Notice) bool { return n.Tag != tagUnwritten })
}

// TestADiskThatFillsEndsTheRecordingAndKeepsIt: with nobody pressing Stop,
// a recording that cannot be written ends, the person is told once in a
// notification that stays, and what reached the disk is a whole WAV file
// that is transcribed.
func TestADiskThatFillsEndsTheRecordingAndKeepsIt(t *testing.T) {
	h := newDiskHarness(t)
	mt, err := h.m.Record(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	reserve := filepath.Join(h.m.store().folder(mt.ID), reserveFile)
	if fi, err := os.Stat(reserve); err != nil || fi.Size() != reserveSize {
		t.Errorf("the room kept while recording: %v %v", fi, err)
	}
	fill(t, h.m, 3*SampleRate*2)
	for _, tr := range h.rec.capture.tracks {
		tr.Write(speech(10 * SampleRate))
	}
	waitFor(t, "the transcript", func() bool { return h.meeting(t, mt.ID).State == StateDone })

	if st := h.m.Status(); st.Recording != nil {
		t.Errorf("still shown as recording: %+v", st.Recording)
	}
	told := h.unwrittenNotices()
	if len(told) != 1 || !told[0].Resident || !strings.Contains(told[0].Body, "disk: no space left on device. What was recorded until then is kept") {
		t.Errorf("the person was told %+v", told)
	}
	got := h.meeting(t, mt.ID)
	for _, tr := range got.Tracks {
		samples, err := readPCM16(h.m.store().TrackPath(got, tr))
		if err != nil || len(samples) != 5*SampleRate {
			t.Errorf("%s holds %d samples (%v), want the %d that reached the disk", tr.File, len(samples), err, 5*SampleRate)
		}
	}
	if text, err := os.ReadFile(got.Transcript); err != nil || !strings.Contains(string(text), "Morning.") || !strings.Contains(string(text), "Hello.") {
		t.Errorf("the transcript: %q %v", text, err)
	}
	if _, err := os.Stat(reserve); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the room kept while recording was not given back: %v", err)
	}
}

// TestStopSaysTheEndWasNotWritten: the last samples of a recording that
// ends by Stop go to the disk then, and the person is told when they do not
// fit.
func TestStopSaysTheEndWasNotWritten(t *testing.T) {
	h := newDiskHarness(t)
	mt, err := h.m.Record(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	fill(t, h.m, 0)
	for _, tr := range h.rec.capture.tracks {
		tr.Write(speech(100))
	}
	if err := h.m.Stop(); err != nil {
		t.Fatal(err)
	}
	if told := h.unwrittenNotices(); len(told) != 1 {
		t.Errorf("the person was told %+v", told)
	}
	waitFor(t, "the transcript", func() bool { return h.meeting(t, mt.ID).State == StateDone })
}

// TestARecordingIsPutRightBeforeEachTranscription: a header that could not
// be written is written when the meeting is tried again, and a track with
// nothing in it costs the others nothing.
func TestARecordingIsPutRightBeforeEachTranscription(t *testing.T) {
	h := newDiskHarness(t)
	h.eng.mu.Lock()
	h.eng.err = errFull
	h.eng.mu.Unlock()
	mt, err := h.m.Record(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.m.Stop(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the failure", func() bool { return h.meeting(t, mt.ID).State == StateFailed })

	folder := h.m.store().folder(mt.ID)
	f, err := os.OpenFile(filepath.Join(folder, "mic.wav"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, werr := f.WriteAt(make([]byte, wavHeaderSize), 0)
	if err := errors.Join(werr, f.Close(), os.Truncate(filepath.Join(folder, "far.wav"), 0)); err != nil {
		t.Fatal(err)
	}
	h.eng.mu.Lock()
	h.eng.err = nil
	h.eng.mu.Unlock()
	// The failure is saved before its job is taken off the list.
	waitFor(t, "the first try to end", func() bool { return len(h.m.Status().Transcribing) == 0 })
	if err := h.m.Retry(mt.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the transcript", func() bool {
		got := h.meeting(t, mt.ID)
		if got.State == StateFailed {
			t.Fatalf("the second try: %s", got.Error)
		}
		return got.State == StateDone
	})
	if text, err := os.ReadFile(h.meeting(t, mt.ID).Transcript); err != nil || !strings.Contains(string(text), "Morning.") {
		t.Errorf("the transcript: %q %v", text, err)
	}
}

// TestNoRecordingStartsOnAFullDisk: with no room for a recording, Record
// says so, opens no device and leaves nothing behind.
func TestNoRecordingStartsOnAFullDisk(t *testing.T) {
	h := newDiskHarness(t)
	writeReserve = func(path string, _ []byte, _ fs.FileMode) error {
		return &fs.PathError{Op: "write", Path: path, Err: errFull}
	}
	t.Cleanup(func() { writeReserve = os.WriteFile })
	if _, err := h.m.Record(context.Background()); err == nil || err.Error() != "a recording cannot be written to this computer's disk: no space left on device" {
		t.Errorf("Record answered %v", err)
	}
	if n := h.rec.count(); n != 0 {
		t.Errorf("the recorder was asked %d times", n)
	}
	if entries, err := os.ReadDir(h.m.store().Dir); err != nil || len(entries) != 0 {
		t.Errorf("left behind: %v %v", entries, err)
	}
	if st := h.m.Status(); st.Recording != nil {
		t.Errorf("shown as recording: %+v", st.Recording)
	}
}

// TestRepairLeavesARightHeaderAlone: a whole recording is not written to.
func TestRepairLeavesARightHeaderAlone(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.wav")
	if err := os.WriteFile(p, append(wavHeader(4), make([]byte, 8)...), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := repairWAV(p); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(p); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("a right header was written again (%v)", err)
	}
	if err := os.Truncate(p, 10); err != nil {
		t.Fatal(err)
	}
	if err := repairWAV(p); err == nil || errors.Is(err, io.EOF) {
		t.Errorf("a file with no room for a header: %v", err)
	}
}
