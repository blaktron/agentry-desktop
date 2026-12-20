package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/blaktron/agentry-cli/pkg/configdir"

	"github.com/blaktron/agentry-desktop/internal/deliverables"
	"github.com/blaktron/agentry-desktop/internal/meeting"
	"github.com/blaktron/agentry-desktop/internal/notify"
	"github.com/blaktron/agentry-desktop/internal/settings"
)

// eventMeetingChanged tells the Meeting notes page to read its state again.
const eventMeetingChanged = "meeting:changed"

// meetingNoticeKey is the key of Meeting notes' notifications: a click
// opens its page.
const meetingNoticeKey = "meeting-notes"

// eventOpenMeetings asks the page to open Meeting notes.
const eventOpenMeetings = "meeting:open"

// MeetingOutputFolder is the folder inside the Agentry folder in Documents
// that transcripts go to unless the person chose another.
const MeetingOutputFolder = "Meeting notes"

// meetingWarnings are what turning Meeting notes on means, listed on the
// page and said again in the native dialog that turns it on.
var meetingWarnings = meetingWarningsFor(runtime.GOOS, meeting.HardwareTier())

// meetingWarningsFor says what the far side holds as the platform records
// it (Windows records a whole output device, never one app's sound alone),
// what macOS asks, and the size of the model the tier downloads.
func meetingWarningsFor(goos, tier string) []string {
	far := "When no meeting app can be recorded on its own, it records everything your computer plays, other sounds included, and the transcript says so."
	if goos == "windows" {
		far = "It records everything played on the speakers or headset the meeting app uses, other sounds there included, or everything your computer plays when no meeting app is found, and the transcript says which."
	}
	model := "about 200 MB"
	if tier != meeting.TierCPU {
		model = "about 570 MB"
	}
	out := []string{
		meeting.ConsentSentence,
		"While it records a meeting, it captures your microphone even when you muted yourself in the meeting app. Use Pause for anything you do not want kept.",
		far,
	}
	if goos == "darwin" {
		out = append(out, "The first time it records, macOS asks whether Agentry Desktop may use the microphone and record system audio. Without both, the transcript misses that side.")
	}
	return append(out, "It downloads a speech model of "+model+" the first time. No audio leaves this computer, and no transcript does unless you give your transcripts to your Assistant.")
}

// MeetingAPI is Meeting notes: record a meeting by hand, or offer one the
// audio stack shows under way and record it on Record (at once for an app
// the person chose), transcribe it on this computer, and write the
// transcript to a folder.
type MeetingAPI struct {
	app *App

	once sync.Once
	mgr  *meeting.Manager
	// unavailable says why this copy cannot record, "" when it can.
	unavailable string
	// sidecar is where this copy carries the transcriber; a test sets it.
	sidecar string
	// newRecorder, newDetector, notifyShow and notifyWithdraw are the
	// platform's, a test's seams.
	newRecorder    func() meeting.Recorder
	newDetector    func() meeting.Detector
	notifyShow     func(notify.Notice) error
	notifyWithdraw func(tag string) error
	// onState is told when the switch changes, and onIndicate the
	// recording as it starts, pauses, resumes and ends: the background app
	// follows both (background.go).
	hooks      sync.Mutex
	onState    func()
	onIndicate func(*meeting.RecordingStatus)
	// root is the feature's data folder; "" is meeting-notes in the
	// config folder.
	root string
	// client fetches the models; nil is meeting.DownloadClient's.
	client *http.Client
	// assistant is the Assistant transcripts are handed to, and delivery
	// the one worker that hands them on.
	assistant meetingAssistant
	delivery  meetingDelivery
}

// manager builds the feature's manager once.
func (m *MeetingAPI) manager() *meeting.Manager {
	m.once.Do(func() {
		cat, err := meeting.LoadCatalogue()
		if err != nil {
			m.unavailable = err.Error()
			return
		}
		root := m.root
		if root == "" {
			base, err := configdir.Dir()
			if err != nil {
				m.unavailable = err.Error()
				return
			}
			root = filepath.Join(base, "meeting-notes")
		}
		sidecar := m.sidecar
		if sidecar == "" {
			sidecar = meeting.SidecarPath()
		}
		rec := meeting.NewRecorder
		if m.newRecorder != nil {
			rec = m.newRecorder
		}
		detector := meeting.NewDetector
		if m.newDetector != nil {
			detector = m.newDetector
		}
		show := notify.Show
		if m.notifyShow != nil {
			show = m.notifyShow
		}
		withdraw := notify.Withdraw
		if m.notifyWithdraw != nil {
			withdraw = m.notifyWithdraw
		}
		if s := meeting.PlatformSupport(); s != "" {
			m.unavailable = s
		} else if err := meeting.CheckSidecar(sidecar); err != nil {
			m.unavailable = err.Error() + "."
		}
		// The speaker separation, where this copy carries it; without it a
		// meeting in the room's lines stay Room, and its transcript says so.
		var diarizer meeting.Diarizer
		if d := meeting.DiarizerPath(); meeting.CheckSidecar(d) == nil {
			diarizer = meeting.DiarizeSidecar{Path: d}
		}
		m.mgr = &meeting.Manager{
			Root: root, Catalogue: cat, Recorder: rec(),
			Engine:      meeting.Sidecar{Path: sidecar},
			Diarizer:    diarizer,
			Models:      &meeting.Models{Dir: filepath.Join(root, "models"), Client: m.client},
			Settings:    meetingSettings,
			Tier:        meeting.HardwareTier(),
			MeasuresGPU: meeting.OffersGPU(),
			EngineID:    func() string { return sidecarID(sidecar) },
			EngineReady: func() error { return meeting.CheckSidecar(sidecar) },
			Notify: func(n meeting.Notice) error {
				// A notice that tells, rather than asks (no buttons, not
				// kept on screen), is listed on the Notifications page.
				if n.Tag == "" && len(n.Actions) == 0 && !n.Resident {
					m.app.noticed(meetingEntry(n.Title, n.Body), false)
				}
				out := notify.Notice{Title: n.Title, Body: n.Body, Key: meetingNoticeKey, Tag: n.Tag, Resident: n.Resident}
				for _, a := range n.Actions {
					out.Actions = append(out.Actions, notify.Action{ID: a.ID, Label: a.Label})
				}
				err := show(out)
				if err != nil {
					log.Printf("meeting notes: notification: %v", err)
				}
				return err
			},
			Withdraw: func(tag string) {
				if err := withdraw(tag); err != nil {
					log.Printf("meeting notes: notification: %v", err)
				}
			},
			Indicate: func(st *meeting.RecordingStatus) {
				m.hooks.Lock()
				f := m.onIndicate
				m.hooks.Unlock()
				if f != nil {
					f(st)
				}
			},
			Changed:     func() { emitEvent(m.app, eventMeetingChanged) },
			Transcribed: m.transcribed,
		}
		// Calls are watched for only where this copy records.
		if m.unavailable == "" {
			m.mgr.Detector = detector()
		}
	})
	return m.mgr
}

// sidecarID names the transcriber as installed, by its size and time: an
// update that brings another one has its graphics devices measured again.
func sidecarID(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", st.Size(), st.ModTime().Unix())
}

// meetingSettings reads Meeting notes' settings, the output folder
// defaulted.
func meetingSettings() meeting.Settings {
	st, err := settings.Load()
	if err != nil {
		return meeting.Settings{}
	}
	mn := st.MeetingNotes
	out := mn.OutputDir
	if out == "" {
		out, _ = defaultMeetingFolder()
	}
	return meeting.Settings{
		On: mn.On, Profile: mn.Profile, Model: mn.Model, Hardware: meeting.Hardware(mn.Hardware), OutputDir: out, KeepAudio: mn.KeepAudio,
		Automatic: mn.Automatic, MaxLength: time.Duration(maxHours(mn.MaxHours)) * time.Hour, Mic: mn.Mic,
		SpeakersOff: mn.SpeakersOff, CallSpeakers: mn.CallSpeakers,
	}
}

// meetingMaxHours are the longest recordings the page offers, in hours.
var meetingMaxHours = []int{1, 2, 3, 4, 6, 8}

// maxHours is the stored longest recording, four hours when it is unset or
// not one the page offers.
func maxHours(h int) int {
	if slices.Contains(meetingMaxHours, h) {
		return h
	}
	return int(meeting.DefaultMaxLength / time.Hour)
}

// keepsRunning says whether Meeting notes keeps the app running in the
// background: it is on where this copy records, so calls are noticed with
// the window closed.
func (m *MeetingAPI) keepsRunning() bool {
	return m != nil && m.manager() != nil && m.unavailable == "" && meetingSettings().On
}

// setHooks is the background app's: what the switch and the recording
// tell it.
func (m *MeetingAPI) setHooks(onState func(), onIndicate func(*meeting.RecordingStatus)) {
	if m == nil {
		return
	}
	m.hooks.Lock()
	defer m.hooks.Unlock()
	m.onState, m.onIndicate = onState, onIndicate
}

func (m *MeetingAPI) stateChanged() {
	if mgr := m.manager(); mgr != nil {
		mgr.Refresh()
	}
	m.hooks.Lock()
	f := m.onState
	m.hooks.Unlock()
	if f != nil {
		f()
	}
}

// recording is the recording in progress, for the tray; nil for none.
func (m *MeetingAPI) recording() *meeting.RecordingStatus {
	if m == nil || m.manager() == nil {
		return nil
	}
	return m.mgr.Status().Recording
}

// micHint says where the microphone setting applies: rooms, and Record with
// no meeting app found. A call keeps its own microphone: the one the app
// reads on Linux and Windows, where the audio system says which, and the
// default input on a Mac, where it does not.
func micHint(goos string) string {
	call := "A call a meeting app makes is recorded from the microphone that app uses."
	if goos == "darwin" {
		call = "A call a meeting app makes is recorded from the Mac's default input, as set in System Settings."
	}
	return "Used for meetings in the room, and for Record when no meeting app is found. " + call
}

// recordsRoomsNow says whether a meeting in the room can be recorded now:
// the feature is on here, its recorder records rooms, and nothing is
// recorded.
func (m *MeetingAPI) recordsRoomsNow() bool {
	if !m.keepsRunning() {
		return false
	}
	return m.mgr.RecordsRooms() && m.mgr.Status().Recording == nil
}

// handleAction answers a press on one of Meeting notes' notification
// buttons: the notification server's report of the person's press, which
// counts as their own (Record, Not now, Pause, Resume, Stop).
func (m *MeetingAPI) handleAction(action string) {
	if m == nil {
		return
	}
	mgr, err := m.available()
	if err != nil {
		return
	}
	if err := mgr.HandleAction(action); err != nil {
		log.Printf("meeting notes: %s: %v", action, err)
	}
}

func defaultMeetingFolder() (string, error) {
	root, err := deliverables.DefaultRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, MeetingOutputFolder), nil
}

// start is the feature's part of OnStartup: an earlier session's leftovers
// recovered, old audio swept, and the transcription worker started, even
// in a copy that cannot record, so no audio outlives its keep; with the
// feature on where it records, the model checked, fetched or measured if
// it was not. Nothing here opens an audio device.
func (m *MeetingAPI) start(ctx context.Context) {
	mgr := m.manager()
	if mgr == nil {
		return
	}
	mgr.Start(ctx)
	// A turn cut short by the last quit is the person's to ask again.
	if ms, err := mgr.Meetings(); err == nil {
		for _, mt := range ms {
			if mt.Delivery == meeting.DeliverySending {
				_, _ = mgr.Update(mt.ID, func(x *meeting.Meeting) { x.Delivery = meeting.DeliveryWaiting })
			}
		}
	}
	if m.unavailable == "" && meetingSettings().On {
		mgr.Prepare(ctx)
	}
}

// shutdown keeps a recording in progress for the next launch to transcribe.
func (m *MeetingAPI) shutdown() {
	if m.mgr != nil {
		m.mgr.Shutdown()
	}
}

// suspendForUpdate is shutdown before an installer replaces the app, with
// what starts the feature again should the installer not start.
func (m *MeetingAPI) suspendForUpdate() (resume func()) {
	m.shutdown()
	return func() {
		if m.mgr != nil {
			m.start(m.app.ctxOrBackground())
		}
	}
}

// available is the manager when this copy can record, else why not.
func (m *MeetingAPI) available() (*meeting.Manager, error) {
	mgr, err := m.built()
	if err != nil || m.unavailable != "" {
		return nil, errors.New(m.unavailable)
	}
	return mgr, nil
}

// built is the manager, for what a copy that cannot record still does
// with the meetings it has: list, delete, open.
func (m *MeetingAPI) built() (*meeting.Manager, error) {
	if mgr := m.manager(); mgr != nil {
		return mgr, nil
	}
	return nil, errors.New(m.unavailable)
}

// MeetingChoice is a language profile or a model in a list to pick from.
type MeetingChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// SizeBytes is a model's download.
	SizeBytes int64 `json:"sizeBytes,omitempty"`
}

// MeetingRecordingView is the recording in progress.
type MeetingRecordingView struct {
	ID      string `json:"id"`
	Started string `json:"started"`
	App     string `json:"app"`
	// WholeDevice: no meeting app could be recorded on its own, so the
	// far side is everything the computer plays.
	WholeDevice bool `json:"wholeDevice"`
	Paused      bool `json:"paused"`
	// Automatic: it started without asking, the app being on the
	// automatic list.
	Automatic bool `json:"automatic"`
	// Armed: it started without asking, in a window the Assistant armed;
	// Title is that meeting's, from the calendar.
	Armed bool   `json:"armed"`
	Title string `json:"title,omitempty"`
	// Warning is what the person should put right for the recording to
	// hear both sides, and WarningSettings the privacy settings that do it
	// (meeting.SettingsMicrophone, meeting.SettingsAudio,
	// meeting.SettingsPrivacy), "" for none.
	Warning         string `json:"warning,omitempty"`
	WarningSettings string `json:"warningSettings,omitempty"`
	// InRoom: a meeting in the room, the microphone alone. Microphone is
	// the microphone recorded, where the recorder says, and MicMissing
	// that the one chosen was missing so the default is.
	InRoom     bool   `json:"inRoom"`
	Microphone string `json:"microphone,omitempty"`
	MicMissing bool   `json:"micMissing"`
	// MicLost is the microphone that went away during the recording and is
	// not read again, and MicNone that no microphone is read because of it.
	MicLost string `json:"micLost,omitempty"`
	MicNone bool   `json:"micNone"`
}

// MeetingOfferView is a detected call offered for recording.
type MeetingOfferView struct {
	ID      string `json:"id"`
	App     string `json:"app"`
	Expires string `json:"expires"`
}

// MeetingAppView is a meeting app whose call was detected here, and whether
// its calls are recorded without asking.
type MeetingAppView struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Automatic bool   `json:"automatic"`
}

// MeetingView is one meeting in the list.
type MeetingView struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	App         string `json:"app"`
	WholeDevice bool   `json:"wholeDevice"`
	// InRoom: a meeting in the room, recorded through the microphone alone.
	InRoom          bool   `json:"inRoom"`
	Started         string `json:"started"`
	DurationSeconds int64  `json:"durationSeconds"`
	// State is recording, pending, transcribing, done or failed.
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// Progress is a transcription's, 0 to 100, while it runs.
	Progress       int    `json:"progress"`
	TranscriptName string `json:"transcriptName,omitempty"`
	HasTranscript  bool   `json:"hasTranscript"`
	HasAudio       bool   `json:"hasAudio"`
	AudioUntil     string `json:"audioUntil,omitempty"`
	// FromCalendar: an armed window recorded it, so its title is the
	// calendar's.
	FromCalendar bool `json:"fromCalendar"`
	// Delivery is where handing it to the Assistant stands: "" (not
	// handed to it), waiting, sending, sent or failed; DeliveryError says
	// why it failed.
	Delivery      string `json:"delivery,omitempty"`
	DeliveryError string `json:"deliveryError,omitempty"`
	// Speakers is how many voices a meeting in the room's transcript tells
	// apart, Diarization how that went (done, off, unavailable or failed,
	// "" before), and People the count given when it was recorded.
	Speakers    int    `json:"speakers,omitempty"`
	Diarization string `json:"diarization,omitempty"`
	People      int    `json:"people,omitempty"`
}

// MeetingWindowView is a window the Assistant armed.
type MeetingWindowView struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Invitees []string `json:"invitees"`
	App      string   `json:"app,omitempty"`
	Opens    string   `json:"opens"`
	Closes   string   `json:"closes"`
	By       string   `json:"by,omitempty"`
	// State is waiting, open, recording or closed; Recorded how many calls
	// it recorded.
	State    string `json:"state"`
	Recorded int    `json:"recorded"`
}

// MeetingGPUView is the graphics card transcriptions may use here.
type MeetingGPUView struct {
	// Name is the device's, as its driver names it.
	Name string `json:"name"`
	// Fast: it was measured fast enough for the better model.
	Fast bool `json:"fast"`
	// On: transcriptions use it now.
	On bool `json:"on"`
	// Offer: the better model on it is offered, and the offer not yet
	// answered; ModelName and SizeBytes are that model's.
	Offer     bool   `json:"offer"`
	ModelName string `json:"modelName"`
	SizeBytes int64  `json:"sizeBytes"`
}

// MeetingAssistantView is the Assistant as Meeting notes hands it
// transcripts.
type MeetingAssistantView struct {
	// Enabled: the person has an Assistant; Name is how a sentence names
	// it, and Running whether it runs, here or in another client.
	Enabled bool   `json:"enabled"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
	// SendToAssistant and AskFirst are the person's choices.
	SendToAssistant bool `json:"sendToAssistant"`
	AskFirst        bool `json:"askFirst"`
}

// MeetingNotesView is the Meeting notes page.
type MeetingNotesView struct {
	// Available: this copy records here. Unavailable says why not.
	Available   bool   `json:"available"`
	Unavailable string `json:"unavailable,omitempty"`
	On          bool   `json:"on"`
	// Warnings are what turning it on means.
	Warnings  []string              `json:"warnings"`
	Recording *MeetingRecordingView `json:"recording,omitempty"`
	// Preparing is the model's download or calibration, PrepareStep what
	// it is doing, PrepareError what stopped it.
	Preparing    bool   `json:"preparing"`
	PrepareStep  string `json:"prepareStep,omitempty"`
	PrepareDone  int64  `json:"prepareDone,omitempty"`
	PrepareTotal int64  `json:"prepareTotal,omitempty"`
	PrepareError string `json:"prepareError,omitempty"`
	// Model is the model transcription uses now; ModelReady whether it is
	// downloaded.
	Model      string `json:"model"`
	ModelName  string `json:"modelName"`
	ModelReady bool   `json:"modelReady"`
	// ModelChoice is the person's choice, "" for automatic.
	ModelChoice string          `json:"modelChoice"`
	Models      []MeetingChoice `json:"models"`
	Profile     string          `json:"profile"`
	Profiles    []MeetingChoice `json:"profiles"`
	// ChecksGPU: graphics cards are measured here, for the better model;
	// GPUChecked: they were. GPU is the card measured fastest, nil where
	// none ran a transcription.
	ChecksGPU  bool            `json:"checksGPU"`
	GPUChecked bool            `json:"gpuChecked"`
	GPU        *MeetingGPUView `json:"gpu,omitempty"`
	OutputDir  string          `json:"outputDir"`
	// OutputDirChosen: the person chose the folder.
	OutputDirChosen bool `json:"outputDirChosen"`
	KeepAudio       bool `json:"keepAudio"`
	// TellSpeakersApart is the setting, on by default; SeparatesSpeakers
	// that this copy carries the speaker separation. MinPeople and
	// MaxPeople bound the count Record in the room takes.
	TellSpeakersApart bool `json:"tellSpeakersApart"`
	// TellCallSpeakersApart tells the voices on a call's far side apart,
	// off by default.
	TellCallSpeakersApart bool          `json:"tellCallSpeakersApart"`
	SeparatesSpeakers     bool          `json:"separatesSpeakers"`
	MinPeople             int           `json:"minPeople"`
	MaxPeople             int           `json:"maxPeople"`
	Meetings              []MeetingView `json:"meetings"`
	// Detects: calls are noticed and offered here.
	Detects bool              `json:"detects"`
	Offer   *MeetingOfferView `json:"offer,omitempty"`
	// Apps are the meeting apps seen here, for the automatic list.
	Apps []MeetingAppView `json:"apps"`
	// MaxHours is the longest a recording runs, and MaxHoursChoices what
	// may be chosen.
	MaxHours        int   `json:"maxHours"`
	MaxHoursChoices []int `json:"maxHoursChoices"`
	// StartsAtSignIn: Agentry starts, hidden, when the person signs in, so
	// calls are noticed from then on.
	StartsAtSignIn bool `json:"startsAtSignIn"`
	// Windows are the windows the Assistant armed, the soonest first.
	Windows []MeetingWindowView `json:"windows"`
	// Assistant is the Assistant transcripts may be handed to.
	Assistant MeetingAssistantView `json:"assistant"`
	// RecordsRooms: a meeting in the room can be recorded here, through
	// the microphone alone.
	RecordsRooms bool `json:"recordsRooms"`
	// Mic is the microphone chosen, "" for the system's default, and
	// Microphones those that may be chosen.
	Mic         string          `json:"mic"`
	Microphones []MeetingChoice `json:"microphones"`
	// MicHint says where the microphone setting applies on this computer.
	MicHint string `json:"micHint"`
}

// Status reads the page.
func (m *MeetingAPI) Status() (*MeetingNotesView, error) {
	st, err := settings.Load()
	if err != nil {
		return nil, err
	}
	mn := st.MeetingNotes
	v := &MeetingNotesView{
		On: mn.On, Warnings: meetingWarnings, ModelChoice: mn.Model, KeepAudio: mn.KeepAudio,
		TellSpeakersApart: !mn.SpeakersOff, TellCallSpeakersApart: mn.CallSpeakers, MinPeople: meeting.MinPeople, MaxPeople: meeting.MaxPeople,
		OutputDirChosen: mn.OutputDir != "", Models: []MeetingChoice{}, Profiles: []MeetingChoice{}, Meetings: []MeetingView{},
		Apps: []MeetingAppView{}, MaxHours: maxHours(mn.MaxHours), MaxHoursChoices: meetingMaxHours,
		Windows: []MeetingWindowView{}, Mic: mn.Mic, Microphones: []MeetingChoice{}, MicHint: micHint(runtime.GOOS),
	}
	a := m.assistantOf()
	where := a.where()
	v.Assistant = MeetingAssistantView{
		Enabled: where != assistantNotEnabled, Name: a.name(), Running: where == assistantHere || where == assistantElsewhere,
		SendToAssistant: mn.SendToAssistant, AskFirst: mn.AskFirst,
	}
	v.StartsAtSignIn, _ = startsAtSignIn()
	mgr := m.manager()
	v.Available, v.Unavailable = mgr != nil && m.unavailable == "", m.unavailable
	if mgr == nil {
		return v, nil
	}
	v.SeparatesSpeakers = mgr.Diarizer != nil
	s := meetingSettings()
	v.OutputDir = s.OutputDir
	v.RecordsRooms = v.Available && mgr.RecordsRooms()
	// The audio system is asked for its microphones only while the
	// feature is on: off, Meeting notes reaches no device at all.
	if v.RecordsRooms && s.On {
		mics, err := mgr.Microphones()
		if err != nil {
			log.Printf("meeting notes: microphones: %v", err)
		}
		for _, mic := range mics {
			v.Microphones = append(v.Microphones, MeetingChoice{ID: mic.ID, Name: mic.Name})
		}
	}
	cat := mgr.Catalogue
	profile := cat.Profile(mn.Profile)
	v.Profile = profile.ID
	for _, p := range cat.Profiles {
		v.Profiles = append(v.Profiles, MeetingChoice{ID: p.ID, Name: p.Name})
	}
	for _, id := range mgr.ModelChoices(s) {
		a := cat.Models[id]
		v.Models = append(v.Models, MeetingChoice{ID: id, Name: a.Name, SizeBytes: a.Size})
	}
	status := mgr.Status()
	v.Model, v.ModelName, v.ModelReady = status.Model, status.ModelName, status.ModelReady
	v.ChecksGPU, v.GPUChecked = v.Available && mgr.MeasuresGPU, status.GPUChecked
	if g := status.GPU; g != nil && v.ChecksGPU {
		better := mgr.GPUModel(s)
		v.GPU = &MeetingGPUView{
			Name: g.Name, Fast: g.Fast(), On: status.OnGPU, Offer: status.GPUOffer,
			ModelName: better.Name, SizeBytes: better.Size,
		}
	}
	v.Preparing, v.PrepareStep, v.PrepareDone, v.PrepareTotal, v.PrepareError = status.Prepare.Busy, status.Prepare.Step, status.Prepare.Done, status.Prepare.Total, status.Prepare.Error
	if r := status.Recording; r != nil {
		v.Recording = &MeetingRecordingView{
			ID: r.ID, Started: r.Started.Format(time.RFC3339), App: r.App, WholeDevice: r.FarSide == meeting.FarSideWholeDevice,
			Paused: r.Paused, Automatic: r.How == meeting.Automatically, Armed: r.How == meeting.InWindow, Title: r.Title,
			InRoom: r.How == meeting.InRoom, Microphone: r.Microphone, MicMissing: r.MicMissing,
			MicLost: r.MicLost, MicNone: r.MicNone,
		}
		if w := r.Warning; w != nil {
			v.Recording.Warning, v.Recording.WarningSettings = w.Text, w.Settings
		}
	}
	v.Detects = v.Available && mgr.Detector != nil
	if o := status.Offer; o != nil {
		v.Offer = &MeetingOfferView{ID: o.ID, App: o.App, Expires: o.Expires.Format(time.RFC3339)}
	}
	for _, a := range mgr.Apps() {
		v.Apps = append(v.Apps, MeetingAppView{Key: a.Key, Name: a.Name, Automatic: slices.Contains(mn.Automatic, a.Key)})
	}
	ms, err := mgr.Meetings()
	if err != nil {
		return nil, err
	}
	for _, mt := range ms {
		mv := MeetingView{
			ID: mt.ID, Title: mt.Title, App: mt.App, WholeDevice: mt.FarSide == meeting.FarSideWholeDevice, InRoom: mt.InRoom(),
			Started: mt.Started.Format(time.RFC3339), State: mt.State, Error: mt.Error, Progress: -1,
			HasAudio: mgr.HasAudio(mt),
			Speakers: mt.Speakers, Diarization: mt.Diarization, People: mt.People,
		}
		if !mt.Ended.IsZero() {
			mv.DurationSeconds = int64(mt.Ended.Sub(mt.Started).Seconds())
		}
		if p, ok := status.Transcribing[mt.ID]; ok {
			mv.Progress = p
		}
		if mt.Transcript != "" {
			mv.TranscriptName = filepath.Base(mt.Transcript)
			_, err := os.Stat(mt.Transcript)
			mv.HasTranscript = err == nil
		}
		if mv.HasAudio && !mt.AudioUntil.IsZero() {
			mv.AudioUntil = mt.AudioUntil.Format(time.RFC3339)
		}
		mv.FromCalendar, mv.Delivery, mv.DeliveryError = mt.Window != "", mt.Delivery, mt.DeliveryError
		v.Meetings = append(v.Meetings, mv)
	}
	sort.SliceStable(v.Meetings, func(i, j int) bool { return v.Meetings[i].Started > v.Meetings[j].Started })
	now := time.Now()
	for _, w := range mgr.Windows() {
		v.Windows = append(v.Windows, windowView(w, status.Recording, now))
	}
	return v, nil
}

// windowView is an armed window as the pages draw it.
func windowView(w meeting.Window, rec *meeting.RecordingStatus, now time.Time) MeetingWindowView {
	state := "closed"
	switch {
	case rec != nil && slices.Contains(w.Meetings, rec.ID):
		state = "recording"
	case now.Before(w.Opens):
		state = "waiting"
	case w.Open(now):
		state = "open"
	}
	inv := w.Invitees
	if inv == nil {
		inv = []string{}
	}
	return MeetingWindowView{
		ID: w.ID, Title: w.Title, Invitees: inv, App: w.App, By: w.By,
		Opens: w.Opens.Format(time.RFC3339), Closes: w.Closes.Format(time.RFC3339), State: state, Recorded: len(w.Meetings),
	}
}

// TurnOn turns Meeting notes on after the native dialog says what that
// means, then downloads and measures the model in the background.
func (m *MeetingAPI) TurnOn() (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if err := m.app.askConsent("Turn on Meeting notes?", "Meeting notes records your meetings on this computer and transcribes them here. "+strings.Join(meetingWarnings, " ")); err != nil {
		return nil, err
	}
	if err := settings.SetMeetingNotesOn(true); err != nil {
		return nil, err
	}
	// Its Home card: the last meetings, Record, the armed windows.
	if err := settings.AddMeetingsToHome(); err != nil {
		log.Printf("meeting notes: Home card: %v", err)
	}
	mgr.Start(m.app.ctxOrBackground())
	mgr.Prepare(m.app.ctxOrBackground())
	m.stateChanged()
	return m.Status()
}

// TurnOff turns Meeting notes off. A recording in progress is stopped
// first and kept; it is transcribed when the feature is on again.
func (m *MeetingAPI) TurnOff() (*MeetingNotesView, error) {
	// The switch goes off first, so the Stop below starts nothing new.
	if err := settings.SetMeetingNotesOn(false); err != nil {
		return nil, err
	}
	if mgr := m.manager(); mgr != nil && mgr.Status().Recording != nil {
		if err := mgr.Stop(); err != nil {
			return nil, err
		}
	}
	m.stateChanged()
	return m.Status()
}

// Prepare downloads and measures the model again, after a failure.
func (m *MeetingAPI) Prepare() (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if !meetingSettings().On {
		return nil, meeting.ErrOff
	}
	mgr.Prepare(m.app.ctxOrBackground())
	return m.Status()
}

// Record starts recording a meeting, after the native dialog has asked:
// the page asking is not the person pressing Record.
func (m *MeetingAPI) Record() (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if !meetingSettings().On {
		return nil, meeting.ErrOff
	}
	if err := m.app.askConsent("Record this meeting?", "Agentry records your microphone and the meeting app's sound until you press Stop or the meeting app stops. "+meeting.ConsentSentence); err != nil {
		return nil, err
	}
	if _, err := mgr.Record(m.app.ctxOrBackground()); err != nil {
		return nil, err
	}
	return m.Status()
}

// RecordRoom starts recording a meeting in the room through the microphone
// alone, after the native dialog has asked: the page asking is not the
// person pressing Record in the room. people is how many people are in the
// room, MinPeople to MaxPeople, or 0 to leave it to be estimated when the
// speakers are told apart.
func (m *MeetingAPI) RecordRoom(people int) (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if !meetingSettings().On {
		return nil, meeting.ErrOff
	}
	if !mgr.RecordsRooms() {
		return nil, meeting.ErrNoRooms
	}
	if err := meeting.CheckPeople(people); err != nil {
		return nil, err
	}
	if err := m.app.askConsent("Record a meeting in the room?", "Agentry records your microphone, and nothing your computer plays, until you press Stop or the recording reaches its longest length. "+meeting.ConsentSentence+" Tell everyone in the room."); err != nil {
		return nil, err
	}
	if _, err := mgr.RecordRoom(m.app.ctxOrBackground(), people); err != nil {
		return nil, err
	}
	return m.Status()
}

// SetMic chooses the microphone recordings use where they do not follow a
// meeting app's own: one the audio system lists now, or "" for the
// system's default. Anything else is refused, so a recording never reads
// a source that is not a microphone.
func (m *MeetingAPI) SetMic(id string) (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	// Off, Meeting notes reaches no device, not even to list them.
	if !meetingSettings().On {
		return nil, meeting.ErrOff
	}
	if id != "" {
		mics, err := mgr.Microphones()
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(mics, func(mic meeting.Microphone) bool { return mic.ID == id }) {
			return nil, errors.New("that microphone is not connected")
		}
	}
	if err := saveMeetingNotes(func(mn *settings.MeetingNotes) error { mn.Mic = id; return nil }); err != nil {
		return nil, err
	}
	return m.Status()
}

// RecordOffer records the detected call offered, after the native dialog
// has asked: the page asking is not the person pressing Record. The offer's
// own notification button needs no dialog, being the person's press.
func (m *MeetingAPI) RecordOffer(id string) (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if !meetingSettings().On {
		return nil, meeting.ErrOff
	}
	o := mgr.Status().Offer
	if o == nil || o.ID != id {
		return nil, meeting.ErrNoOffer
	}
	if err := m.app.askConsent("Record this meeting?", "Agentry records your microphone and "+o.App+" until you press Stop or the call ends. "+meeting.ConsentSentence); err != nil {
		return nil, err
	}
	if _, err := mgr.AcceptOffer(m.app.ctxOrBackground(), id); err != nil {
		return nil, err
	}
	return m.Status()
}

// NotNow lets the offered call go unrecorded; it is not offered again.
func (m *MeetingAPI) NotNow(id string) (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if err := mgr.DeclineOffer(id); err != nil && !errors.Is(err, meeting.ErrNoOffer) {
		return nil, err
	}
	return m.Status()
}

// SetAutomatic records a meeting app's calls without asking, or asks again.
// Adding one is confirmed in the native dialog, since from then on its
// calls record unprompted; the app must be one whose call was detected
// here.
func (m *MeetingAPI) SetAutomatic(key string, on bool) (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	var app *meeting.KnownApp
	for _, a := range mgr.Apps() {
		if a.Key == key {
			app = &a
			break
		}
	}
	if app == nil {
		return nil, fmt.Errorf("no meeting app %q has been seen here", key)
	}
	if on {
		msg := "Every call in " + app.Name + " will be recorded as soon as it starts, without asking. The tray and a notification show each recording, with Pause and Stop. " + meeting.ConsentSentence
		if browserApp(key) {
			msg = "Every call in " + app.Name + ", on any site, will be recorded as soon as it starts, without asking. The tray and a notification show each recording, with Pause and Stop. " + meeting.ConsentSentence
		}
		if err := m.app.askConsent("Record "+app.Name+" automatically?", msg); err != nil {
			return nil, err
		}
	}
	if err := settings.SetMeetingAutomatic(key, on); err != nil {
		return nil, err
	}
	return m.Status()
}

// browserApp says whether a meeting app is a web browser, whose calls come
// from any site.
func browserApp(key string) bool { return meeting.BrowserApp(key) }

// SetMaxHours sets the longest a recording runs.
func (m *MeetingAPI) SetMaxHours(h int) (*MeetingNotesView, error) {
	if !slices.Contains(meetingMaxHours, h) {
		return nil, fmt.Errorf("a recording can run %v hours at most, not %d", meetingMaxHours, h)
	}
	if err := saveMeetingNotes(func(mn *settings.MeetingNotes) error { mn.MaxHours = h; return nil }); err != nil {
		return nil, err
	}
	return m.Status()
}

// SetStartsAtSignIn starts Agentry, hidden, when the person signs in, or
// stops doing so.
func (m *MeetingAPI) SetStartsAtSignIn(on bool) (*MeetingNotesView, error) {
	if _, err := setStartsAtSignIn(on); err != nil {
		return nil, err
	}
	return m.Status()
}

// Pause stops capturing until Resume; the transcript marks the gap.
func (m *MeetingAPI) Pause() (*MeetingNotesView, error) { return m.setPaused(true) }

// Resume captures again after Pause.
func (m *MeetingAPI) Resume() (*MeetingNotesView, error) { return m.setPaused(false) }

func (m *MeetingAPI) setPaused(p bool) (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if err := mgr.SetPaused(p); err != nil {
		return nil, err
	}
	return m.Status()
}

// Stop ends the recording and starts its transcription.
func (m *MeetingAPI) Stop() (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if err := mgr.Stop(); err != nil {
		return nil, err
	}
	return m.Status()
}

// Transcribe tries a failed or waiting meeting's transcription again.
func (m *MeetingAPI) Transcribe(id string) (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if err := mgr.Retry(id); err != nil {
		return nil, err
	}
	return m.Status()
}

// DeleteAudio deletes a meeting's kept audio now.
func (m *MeetingAPI) DeleteAudio(id string) (*MeetingNotesView, error) {
	mgr, err := m.built()
	if err != nil {
		return nil, err
	}
	if err := mgr.DeleteAudio(id); err != nil {
		return nil, err
	}
	return m.Status()
}

// Forget takes a meeting off the list, with any audio it keeps; its
// transcript stays in the output folder.
func (m *MeetingAPI) Forget(id string) (*MeetingNotesView, error) {
	mgr, err := m.built()
	if err != nil {
		return nil, err
	}
	if err := mgr.Forget(id); err != nil {
		return nil, err
	}
	return m.Status()
}

// transcriptOf is a finished meeting's transcript, by the meeting's id:
// the page names a meeting, never a path.
func (m *MeetingAPI) transcriptOf(id string) (string, error) {
	mgr, err := m.built()
	if err != nil {
		return "", err
	}
	ms, err := mgr.Meetings()
	if err != nil {
		return "", err
	}
	for _, mt := range ms {
		if mt.ID == id && mt.Transcript != "" {
			if _, err := os.Stat(mt.Transcript); err != nil {
				return "", fmt.Errorf("the transcript %s is no longer there", filepath.Base(mt.Transcript))
			}
			return mt.Transcript, nil
		}
	}
	return "", fmt.Errorf("no transcript for that meeting")
}

// OpenTranscript opens a meeting's transcript in the system's program for
// Markdown.
func (m *MeetingAPI) OpenTranscript(id string) error {
	p, err := m.transcriptOf(id)
	if err != nil {
		return err
	}
	return openWithSystemViewer(p)
}

// ShowTranscript shows a meeting's transcript in the file manager.
func (m *MeetingAPI) ShowTranscript(id string) error {
	p, err := m.transcriptOf(id)
	if err != nil {
		return err
	}
	return revealFileInFileManager(p)
}

// OpenOutputFolder shows the transcripts' folder, making it first.
func (m *MeetingAPI) OpenOutputFolder() error {
	dir := meetingSettings().OutputDir
	if dir == "" || !filepath.IsAbs(dir) {
		return fmt.Errorf("%q is not a folder this app can show", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return openFolderInFileManager(dir)
}

// meetingPrivacyPanes are the System Settings panes a recording's warning
// links to, by the warning's Settings: the only addresses
// OpenPrivacySettings opens.
var meetingPrivacyPanes = map[string]string{
	meeting.SettingsMicrophone: "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone",
	meeting.SettingsAudio:      "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
	meeting.SettingsPrivacy:    "x-apple.systempreferences:com.apple.preference.security?Privacy",
}

// OpenPrivacySettings opens the macOS privacy settings a recording's
// warning names: Microphone, Screen & System Audio Recording, or Privacy &
// Security itself for both.
func (m *MeetingAPI) OpenPrivacySettings(which string) error {
	pane, ok := meetingPrivacyPanes[which]
	if !ok || runtime.GOOS != "darwin" {
		return fmt.Errorf("no privacy settings named %q to open here", which)
	}
	cmd := exec.Command("/usr/bin/open", pane)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// saveMeetingNotes changes Meeting notes' settings, never its switch.
func saveMeetingNotes(change func(*settings.MeetingNotes) error) error {
	st, err := settings.Load()
	if err != nil {
		return err
	}
	if err := change(&st.MeetingNotes); err != nil {
		return err
	}
	return settings.Save(st)
}

// SetProfile picks the language profile; a model chosen for another
// profile goes back to automatic.
func (m *MeetingAPI) SetProfile(id string) (*MeetingNotesView, error) {
	mgr, err := m.built()
	if err != nil {
		return nil, err
	}
	if mgr.Catalogue.Profile(id).ID != id {
		return nil, fmt.Errorf("no language profile %q", id)
	}
	err = saveMeetingNotes(func(mn *settings.MeetingNotes) error {
		mn.Profile = id
		if mn.Model != "" && !mgr.Catalogue.Allowed(id, mn.Model) {
			mn.Model = ""
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	m.prepareIfOn(mgr)
	return m.Status()
}

// SetModel picks the model, "" for automatic.
func (m *MeetingAPI) SetModel(id string) (*MeetingNotesView, error) {
	mgr, err := m.built()
	if err != nil {
		return nil, err
	}
	err = saveMeetingNotes(func(mn *settings.MeetingNotes) error {
		if id != "" && !mgr.Catalogue.Allowed(mgr.Catalogue.Profile(mn.Profile).ID, id) {
			return fmt.Errorf("the language profile does not offer the model %q", id)
		}
		mn.Model = id
		return nil
	})
	if err != nil {
		return nil, err
	}
	m.prepareIfOn(mgr)
	return m.Status()
}

// prepareIfOn downloads what a changed profile or model needs.
func (m *MeetingAPI) prepareIfOn(mgr *meeting.Manager) {
	if m.unavailable == "" && meetingSettings().On {
		mgr.Prepare(m.app.ctxOrBackground())
	}
}

// UseGPU answers the offer of the graphics card, or changes the answer in
// Settings: on, transcriptions run on the graphics card measured fastest,
// with the better model (the model goes back to automatic); off, on the
// processor, keeping a model chosen for it, and the offer is not made
// again.
func (m *MeetingAPI) UseGPU(on bool) (*MeetingNotesView, error) {
	mgr, err := m.built()
	if err != nil {
		return nil, err
	}
	hw := meeting.HardwareCPU
	if on {
		if mgr.Status().GPU == nil {
			return nil, errors.New("no graphics card here ran a transcription when Agentry measured it")
		}
		hw = meeting.HardwareGPU
	}
	err = saveMeetingNotes(func(mn *settings.MeetingNotes) error {
		mn.Hardware = string(hw)
		if on || (mn.Model != "" && !slices.Contains(mgr.Catalogue.Choices(mgr.Catalogue.Profile(mn.Profile).ID, meeting.TierCPU), mn.Model)) {
			mn.Model = ""
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	m.prepareIfOn(mgr)
	return m.Status()
}

// CheckGPU measures the graphics cards again, after a new driver or card.
func (m *MeetingAPI) CheckGPU() (*MeetingNotesView, error) {
	mgr, err := m.available()
	if err != nil {
		return nil, err
	}
	if err := mgr.ForgetGPU(); err != nil {
		return nil, err
	}
	m.prepareIfOn(mgr)
	return m.Status()
}

// SetTellSpeakersApart turns telling the speakers of a meeting in the room
// apart on or off; it is on by default.
func (m *MeetingAPI) SetTellSpeakersApart(on bool) (*MeetingNotesView, error) {
	if err := saveMeetingNotes(func(mn *settings.MeetingNotes) error { mn.SpeakersOff = !on; return nil }); err != nil {
		return nil, err
	}
	return m.Status()
}

// SetTellCallSpeakersApart turns telling the voices on a call's far side
// apart on or off; it is off by default. Turned on, its models are fetched
// now, as a meeting in the room's are when one starts.
func (m *MeetingAPI) SetTellCallSpeakersApart(on bool) (*MeetingNotesView, error) {
	if err := saveMeetingNotes(func(mn *settings.MeetingNotes) error { mn.CallSpeakers = on; return nil }); err != nil {
		return nil, err
	}
	if mgr := m.manager(); mgr != nil && on {
		mgr.PrepareCallSpeakers()
	}
	return m.Status()
}

// SetKeepAudio keeps recordings for seven days, or deletes kept audio at
// the next sweep when turned off.
func (m *MeetingAPI) SetKeepAudio(on bool) (*MeetingNotesView, error) {
	if err := saveMeetingNotes(func(mn *settings.MeetingNotes) error { mn.KeepAudio = on; return nil }); err != nil {
		return nil, err
	}
	return m.Status()
}

// ChooseOutputDir opens the native picker for the transcripts' folder and
// keeps what it returned; the binding takes no path, so the folder is the
// picker's and never the page's.
func (m *MeetingAPI) ChooseOutputDir() (*MeetingNotesView, error) {
	return m.chooseOutputDir(m.app.pickDirectoryUnmarked)
}

// chooseOutputDir keeps the folder pick returns.
func (m *MeetingAPI) chooseOutputDir(pick func(title string) (string, error)) (*MeetingNotesView, error) {
	dir, err := pick("Choose the folder for meeting transcripts")
	if err != nil {
		return nil, err
	}
	if dir != "" {
		if err := saveMeetingNotes(func(mn *settings.MeetingNotes) error { mn.OutputDir = dir; return nil }); err != nil {
			return nil, err
		}
	}
	return m.Status()
}

// ResetOutputDir puts the transcripts back in the default folder.
func (m *MeetingAPI) ResetOutputDir() (*MeetingNotesView, error) {
	if err := saveMeetingNotes(func(mn *settings.MeetingNotes) error { mn.OutputDir = ""; return nil }); err != nil {
		return nil, err
	}
	return m.Status()
}
