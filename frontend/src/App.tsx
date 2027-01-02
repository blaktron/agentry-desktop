import { useCallback, useEffect, useRef, useState } from "react";
import * as SettingsAPI from "../bindings/github.com/blaktron/agentry-desktop/internal/app/settingsapi";
import * as HomeAPI from "../bindings/github.com/blaktron/agentry-desktop/internal/app/homeapi";
import { applyTheme } from "./theme";
import { AppVersion, OpenExternal } from "../bindings/github.com/blaktron/agentry-desktop/internal/app/app";
import * as WhatsNewAPI from "../bindings/github.com/blaktron/agentry-desktop/internal/app/whatsnewapi";
import * as RunhostsAPI from "../bindings/github.com/blaktron/agentry-desktop/internal/app/runhostsapi";
import { DismissSelfUpdate, SelfUpdateStatus } from "../bindings/github.com/blaktron/agentry-desktop/internal/app/selfupdateapi";
import { UpdatesStatus } from "../bindings/github.com/blaktron/agentry-desktop/internal/app/installapi";
import * as RunAPI from "../bindings/github.com/blaktron/agentry-desktop/internal/app/runapi";
import { UnsafeLive } from "../bindings/github.com/blaktron/agentry-desktop/internal/app/runapi";
import * as PersistentAPI from "../bindings/github.com/blaktron/agentry-desktop/internal/app/persistentapi";
import * as MeetingAPI from "../bindings/github.com/blaktron/agentry-desktop/internal/app/meetingapi";
import { EventsOn } from "./host";
import * as app from "../bindings/github.com/blaktron/agentry-desktop/internal/app/models";
import Browse from "./pages/Browse";
import Home from "./pages/Home";
import AgentPage from "./pages/AgentPage";
import Library from "./pages/Library";
import Publisher, { type FollowFork } from "./pages/Publisher";
import Knowledge, { type KnowledgePlace } from "./pages/Knowledge";
import Voice, { type VoiceView } from "./pages/Voice";
import VoiceFlow from "./pages/VoiceFlow";
import DesignerFlow from "./pages/DesignerFlow";
import KnowledgeCreate from "./pages/KnowledgeCreate";
import DraftFlow from "./pages/DraftFlow";
import { stageRecordedDraft } from "./drafts";
import RunFlow from "./pages/RunFlow";
import ReviewFlow from "./pages/ReviewFlow";
import HostedRunFlow from "./pages/HostedRunFlow";
import ChatFlow from "./pages/ChatFlow";
import RunPanel, { SCHEDULED_EVENT } from "./pages/RunPanel";
import Scheduled from "./pages/Scheduled";
import RunPage, { type RunPageSource } from "./pages/RunPage";
import { type RunSetup, attachHostedRun } from "./runs";
import { CornerHost } from "./progress";
import { attachHosted } from "./drafts";
import Validate from "./pages/Validate";
import Build from "./pages/Build";
import BugReportDialog from "./pages/BugReportDialog";
import Settings, { SECTIONS, SETTINGS_FOR, settingsPlace, SettingsPart, SettingsSection } from "./pages/Settings";
import Agents from "./pages/Agents";
import Plugins from "./pages/Plugins";
import { RunhostPage, RunhostsPage } from "./pages/Runhosts";
import ComputerUse from "./pages/ComputerUse";
import Wizard, { WizardOutcome } from "./pages/Wizard";
import { skippedItems, type SkippedItem } from "./firstRun";
import type { WizardStep } from "./wizardPath";
import WhatsNew from "./pages/WhatsNew";
import type { WhatsNewData } from "./whatsNew";
import { Recover } from "./Recover";
import { TextSizeKeys } from "./TextSizeKeys";
import { usePageArrival } from "./pageArrival";
import { SidebarNav } from "./nav";
import PersistentAgentPage from "./pages/PersistentAgentPage";
import MeetingNotes from "./pages/MeetingNotes";
import { useAgents } from "./agents";
import { agentNavEntries, CODER_AGENT, coderRunning, viewingAgent } from "./persistentAgents";
import { UnsafeBadge, UnsafeGlow } from "./unsafe";
import { Button, ErrorBox, Notice, Wordmark } from "./ui";
import { machineGate } from "./managed";
import Notifications from "./pages/Notifications";
import * as NotificationsAPI from "../bindings/github.com/blaktron/agentry-desktop/internal/app/notificationsapi";
import { bellCount, bellLabel, noticeRoute, showingKeys, type NoticeRoute } from "./notifications";
import { useHostedRun, useLocalRun } from "./runs";
import { requestEdit, sameRegistry } from "./edit";

export type Route =
  // The page the app opens on: a card per thing that is the person's own.
  | { page: "home" }
  // The Library: what is installed on this computer, with Browse beneath it.
  | { page: "library" }
  // q: the Library's search, carried to Browse and searched there.
  | { page: "browse"; q?: string }
  // registry: an installed record's own registry may differ from the active
  // one; back: where the ← link returns to.
  // run: open the page with its run setup open (a pin's Run on Home).
  // schedule: the run setup opens with When on Repeat (Schedule a new run).
  | { page: "agent"; ns: string; name: string; registry?: string; back?: "browse" | "library" | "home" | "publisher" | "scheduled" | "notifications"; run?: boolean; schedule?: boolean }
  // The schedules on this computer; focus: one just made.
  | { page: "scheduled"; focus?: string }
  // The persistent agents: turn them on, start, stop and configure them.
  | { page: "agents" }
  // A persistent agent's page, by its name.
  | { page: "persistent"; id: string }
  // The optional features, a card each.
  | { page: "plugins" }
  // Meeting notes: record a meeting, transcribe it here.
  | { page: "meetings" }
  // Your computer: the applications agents may use on this computer.
  | { page: "computer" }
  // Runhosts: the person's own servers that run their QuickAgents.
  | { page: "runhosts" }
  // A runhost's page, by the name this computer calls it.
  | { page: "runhost"; name: string }
  // A run Recent runs lists, as a page: read by its id, from the history Go
  // keeps (local) or the registry (hosted).
  | { page: "run"; source: RunPageSource; id: string; registry?: string; back?: "home" | "scheduled" | "notifications" }
  // What the app noticed, and the account's notices: the bell's page.
  | { page: "notifications" }
  | { page: "knowledge" }
  // view: the Local or Cloud Voice page, as a Voice Writer run's window
  // opens it.
  | { page: "voice"; view?: VoiceView }
  | { page: "validate" }
  // view: the start page, or Describe it (Home's Draft a QuickAgent).
  | { page: "build"; view?: "describe" }
  // The QuickAgents the signed-in person publishes.
  // follow: a fork just made from an agent page, which the section opens on
  // and follows.
  | { page: "publisher"; follow?: FollowFork }
  // section: one of Settings' section pages, or the landing's cards when
  // absent; part: the anchor within it.
  | { page: "settings"; section?: SettingsSection; part?: SettingsPart };

// The agent page's way back, by where it was opened from.
const BACK_LABEL = { browse: "← back to Browse", library: "← back to Library", home: "← back to Home", publisher: "← back to Publisher", scheduled: "← back to Scheduled", notifications: "← back to Notifications" } as const;

// Tells Go what results are on screen (NotificationsAPI.SetShowing), so an
// ending whose result is already in front raises no desktop notification:
// the page open and the runs whose dialogs are up. Its own component, so the
// run stores' every event re-renders this and not the app.
function ShowingReporter({ route }: { route: Route }) {
  const local = useLocalRun();
  const hosted = useHostedRun();
  const localRunId = local.shown ? local.run?.runId ?? null : null;
  const hostedRunId = hosted.shown && !hosted.asCard ? hosted.run?.id ?? null : null;
  useEffect(() => {
    const report = () => {
      NotificationsAPI.SetShowing(showingKeys(route, { localRunId, hostedRunId }, document.hasFocus(), document.visibilityState === "visible")).catch(() => {});
    };
    report();
    window.addEventListener("focus", report);
    window.addEventListener("blur", report);
    document.addEventListener("visibilitychange", report);
    return () => {
      window.removeEventListener("focus", report);
      window.removeEventListener("blur", report);
      document.removeEventListener("visibilitychange", report);
    };
  }, [route, localRunId, hostedRunId]);
  return null;
}

function BellIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9" />
      <path d="M13.7 21a2 2 0 0 1-3.4 0" />
    </svg>
  );
}

// The one Create knowledge or Add documents flow, above the pages so a build
// goes on in its corner card while the person uses the rest of the app.
// One at a time, as the run lock allows one build.
type KnowledgeFlow = { registry: string; addTo?: string; place?: KnowledgePlace };

export default function App() {
  const [route, setRoute] = useState<Route>({ page: "home" });
  // The content area: a page change moves the focus to its heading and
  // names the window after it.
  const content = useRef<HTMLElement>(null);
  usePageArrival(JSON.stringify(route), content);
  const [knowledgeFlow, setKnowledgeFlow] = useState<KnowledgeFlow | null>(null);
  const [flowMinimized, setFlowMinimized] = useState(false);
  const [flowInFlight, setFlowInFlight] = useState(false);
  // Bumped when a build ends (and when its flow closes), so the Knowledge
  // list is read again.
  const [knowledgeRev, setKnowledgeRev] = useState(0);
  // Bumped by the draft's "Open the draft", so the Build tab opens the
  // draft that landed whatever view it is on.
  const [openDraftRev, setOpenDraftRev] = useState(0);
  // Bumped by the QuickAgent page's Edit, so the Build tab opens the
  // release it asked for (edit.ts).
  const [openEditRev, setOpenEditRev] = useState(0);
  // The corner the running flows' cards stack in (progress.tsx).
  const [corner, setCorner] = useState<HTMLElement | null>(null);
  // A run on this computer's setup, opened again by Back to the setup from
  // the run's flow, with the answers as they were; Run again opens it the
  // same way and starts the run at once (runNow).
  const [reopened, setReopened] = useState<(RunSetup & { runNow?: boolean }) | null>(null);
  const runAgain = (s: RunSetup) => setReopened({ ...s, runNow: true });
  const [previewRequest, setPreviewRequest] = useState<{ registry: string; name: string } | null>(null);
  const clearPreviewRequest = useCallback(() => setPreviewRequest(null), []);
  const [settings, setSettings] = useState<app.SettingsView | null>(null);
  // Why the settings could not be read, until they are.
  const [settingsError, setSettingsError] = useState<string | null>(null);
  // The Report bug card over the page: false, or the text it opens with
  // ("" for an empty box; a failed run's facts from its Report).
  const [reportingBug, setReportingBug] = useState<string | false>(false);
  const [registry, setRegistry] = useState<string>("");
  const [version, setVersion] = useState<string>("");
  // A newer Agentry Desktop, when the last check found one. Reading the
  // status never starts a check: the app looks on launch and daily in the
  // background, and this only renders what it found.
  const [newer, setNewer] = useState<app.SelfUpdateView | null>(null);
  // How many installed QuickAgents have a newer version, from the launch
  // check and the agent page's own checks: the
  // number on Library. Reading it never starts a check.
  const [installedUpdates, setBriefUpdates] = useState(0);
  const [showWizard, setShowWizard] = useState(false);
  // What's new, on the first start after Agentry Desktop moved to a newer
  // version: asked for once the first-run gate has decided, and never shown
  // over the wizard.
  const [whatsNew, setWhatsNew] = useState<WhatsNewData | null>(null);
  // The "nothing set up" reminder: raised
  // when the wizard closed with "I'll do it later", shown on Home until
  // dismissed (opening Settings from it leaves it standing for the return
  // trip), and never persisted — the next launch starts clean, and the onboarding
  // flag keeps the wizard closed.
  const [setupMissing, setSetupMissing] = useState<string[] | null>(null);
  // What a skipped wizard left undone, each with the step that does it.
  const [skipped, setSkipped] = useState<SkippedItem[] | null>(null);
  // The step the wizard opens at: a banner's item opens its own.
  const [wizardStep, setWizardStep] = useState<WizardStep>("welcome");
  // A run or chat compiled in Unsafe Mode that is still live on this computer:
  // turning the switch off changes the next run, not
  // this one, so the edge and the badge stay until Go says it has ended.
  // The event is the newer word: a poll's answer that set out before the
  // latest event arrived is dropped, not allowed to undo it.
  const [unsafeLive, setUnsafeLive] = useState(false);
  // The persistent agents, for the sidebar's entries.
  const agents = useAgents();
  // The bell's count: the unread notifications here and the account's,
  // read on a slow cadence and whenever Go says the record changed.
  const [unread, setUnread] = useState(0);
  // Whether this copy records meetings here, for Meeting notes' entry.
  const [meetings, setMeetings] = useState(false);
  useEffect(() => {
    MeetingAPI.Status().then((v) => setMeetings(v.available)).catch(() => setMeetings(false));
  }, []);
  const unsafeEvents = useRef(0);
  // A run setup that made a schedule opens the Scheduled page on it.
  // The theme Go keeps; /theme.js put it on before the first paint, and
  // this follows a change made while the app was closed by another copy.
  useEffect(() => {
    HomeAPI.Theme().then((t) => applyTheme(t, document.documentElement)).catch(() => {});
  }, []);

  useEffect(() => {
    const opened = (e: Event) => setRoute({ page: "scheduled", focus: String((e as CustomEvent).detail ?? "") });
    window.addEventListener(SCHEDULED_EVENT, opened);
    return () => window.removeEventListener(SCHEDULED_EVENT, opened);
  }, []);
  // Main's settings_open: Go names a section, and the page opens where it
  // is now; a name the page does not know opens nothing.
  // The tray's item for a running agent, and a click on one of its task's
  // notifications, open its page.
  useEffect(() => EventsOn("tray:open-agent", (name: string) => {
    if (typeof name === "string" && name) setRoute({ page: "persistent", id: name });
  }), []);
  // Go raises no task notification for the agent whose page is in front.
  useEffect(() => {
    const report = () => {
      PersistentAPI.SetViewing(viewingAgent(route, document.hasFocus(), document.visibilityState === "visible")).catch(() => {});
    };
    report();
    window.addEventListener("focus", report);
    window.addEventListener("blur", report);
    document.addEventListener("visibilitychange", report);
    return () => {
      window.removeEventListener("focus", report);
      window.removeEventListener("blur", report);
      document.removeEventListener("visibilitychange", report);
    };
  }, [route]);
  // A click on Meeting notes' notification opens its page.
  useEffect(() => EventsOn("meeting:open", () => setRoute({ page: "meetings" })), []);
  // A click on one of the Notifications page's desktop notifications opens
  // the result it is about, and the entry is read.
  useEffect(() => EventsOn("notifications:open", (v: app.NotificationView) => {
    const r = noticeRoute(v);
    if (r) openNotice(r);
    else setRoute({ page: "notifications" });
    NotificationsAPI.MarkRead("", v.id, 0).catch(() => {});
  }), []);
  const readUnread = useCallback(() => {
    NotificationsAPI.Unread(registry).then((v) => setUnread(v.unread)).catch(() => {});
  }, [registry]);
  useEffect(() => {
    readUnread();
    const t = setInterval(readUnread, 60_000);
    return () => clearInterval(t);
  }, [readUnread]);
  useEffect(() => EventsOn("notifications:changed", readUnread), [readUnread]);
  useEffect(() => EventsOn("auth:changed", readUnread), [readUnread]);
  useEffect(() => EventsOn("applink:open-settings", (section: string) => {
    const at = settingsPlace(typeof section === "string" ? section : undefined);
    if (at) setRoute(at);
  }), []);
  useEffect(() => EventsOn("runner:unsafe-live", (live: boolean) => {
    unsafeEvents.current++;
    setUnsafeLive(live);
  }), []);

  const refreshSettings = useCallback(async () => {
    const s = await SettingsAPI.Get();
    setSettings(s);
    setSettingsError(null);
    setRegistry((cur) => {
      if (cur && s.registries.some((r) => r.url === cur)) return cur;
      return s.defaultRegistry || (s.registries[0]?.url ?? "");
    });
    return s;
  }, []);

  // A draft In Agentry already running for this account is followed from
  // the start, in its corner card.
  useEffect(() => {
    if (registry) attachHosted(registry);
  }, [registry]);
  // So is a run or a chat In Agentry, in its own card.
  useEffect(() => {
    if (registry) void attachHostedRun(registry);
  }, [registry]);

  // A registry answered 401 to the sign-in this app holds: the settings
  // view now says so, and everything drawn from it reads as signed out.
  useEffect(() => EventsOn("auth:changed", () => { refreshSettings().catch(() => {}); }), [refreshSettings]);
  // The organization's managed settings changed: the settings view (Unsafe
  // Mode's edge among it) is read again.
  useEffect(() => EventsOn("managed:changed", () => { refreshSettings().catch(() => {}); }), [refreshSettings]);

  // The first read of the settings: at start, and again when it failed and
  // the person asks for it.
  const readSettings = useCallback(() => {
    refreshSettings()
      .then((s) => {
        // First-run gate: open the guided setup when the machine is
        // unconfigured — not yet onboarded and nothing signed in.
        const wizard = !s.onboarded && !s.registries.some((r) => r.hasToken) && !machineGate(s.machine);
        if (wizard) setShowWizard(true);
        // This computer's administrator requires a sign-in: the app opens
        // on it.
        if (machineGate(s.machine)) setRoute({ page: "settings", ...SETTINGS_FOR.homeSignIn });
        // Asked behind the wizard too: a fresh install records the version
        // it started at, so its next start has nothing new to show.
        WhatsNewAPI.Pending()
          .then((v) => !wizard && v.cards.length > 0 && setWhatsNew(v))
          .catch(() => {});
      })
      .catch((e) => { setSettings(null); setSettingsError(String(e)); });
  }, [refreshSettings]);
  useEffect(() => {
    readSettings();
    AppVersion().then(setVersion).catch(() => {});
    // After an update of the app, each runhost is brought to the CLI it now
    // carries; each runhost's page says how its own went.
    RunhostsAPI.PostUpdate().catch(() => {});
  }, [readSettings]);

  // A runhost's schedules run with nobody here: their runs are collected
  // when this computer reaches the runhost, at start and every ten minutes,
  // and land in the run history as any run.
  useEffect(() => {
    const collect = () => { RunhostsAPI.CollectSchedules().catch(() => {}); };
    const first = setTimeout(collect, 20_000);
    const every = setInterval(collect, 10 * 60_000);
    return () => { clearTimeout(first); clearInterval(every); };
  }, []);

  // The background check writes its result as it finishes, so the chrome asks
  // again on a slow cadence rather than once: a line that only ever appeared
  // on the next launch would be a line most people never saw.
  useEffect(() => {
    const read = () => {
      SelfUpdateStatus().then(setNewer).catch(() => {});
      UpdatesStatus().then((v) => setBriefUpdates(v.available)).catch(() => {});
      // The settings file too: the red edge and the badge follow the Unsafe
      // Mode switch Go reads, which another window of this app can change.
      refreshSettings().catch(() => {});
      const seen = unsafeEvents.current;
      UnsafeLive().then((live) => seen === unsafeEvents.current && setUnsafeLive(live)).catch(() => {});
    };
    read();
    const t = setInterval(read, 60_000);
    return () => clearInterval(t);
  }, [refreshSettings]);

  // Closing the wizard (finished or skipped) marks onboarding done so it
  // does not reopen on the next start; Settings can reopen it on demand.
  const finishWizard = useCallback(async (outcome: WizardOutcome) => {
    try {
      await SettingsAPI.MarkOnboarded();
    } catch {
      // Non-fatal: the flag is a convenience, not a gate on functionality.
    }
    const s = await refreshSettings().catch(() => null);
    setShowWizard(false);
    setWizardStep("welcome");
    setSetupMissing(outcome.kind === "later" ? outcome.missing : null);
    setSkipped(null);
    if (outcome.kind === "skipped") {
      const signedIn = !!s?.registries.some((r) => r.hasToken);
      // A read that fails is "not set up": the banner says what to check.
      const status = await RunAPI.SetupStatus().catch(() => null);
      const where = await SettingsAPI.RunDefaults().then((d) => d.where).catch(() => "");
      const chosenInAgentry = where === "agentry" && signedIn;
      const items = skippedItems({ signedIn, providerSetUp: !!status?.providerSetUp || chosenInAgentry });
      setSkipped(items.length > 0 ? items : null);
    }
    // Every ending lands on Home, whose cards the place runs go now picks.
    setRoute({ page: "home" });
  }, [refreshSettings]);

  const nav = (r: Route) => setRoute(r);
  // Opens what a notification is about. A section a notification kept from
  // an older app names opens where it is now; one the app never had opens
  // the landing.
  function openNotice(r: NoticeRoute) {
    if (r.page === "settings") {
      setRoute(settingsPlace(r.section, r.part) ?? { page: "settings" });
      return;
    }
    setRoute(r as Route);
  }
  // A banner item opens the wizard at its own step.
  function openSetupStep(step: WizardStep) {
    setSkipped(null);
    setSetupMissing(null);
    setWizardStep(step);
    setShowWizard(true);
  }
  // Home shows it.
  const setupBanner = skipped ? (
    <div className="setup-banner">
      <Notice tone="info">
        <strong>Setup was skipped.</strong> You can browse public QuickAgents now. Still to do:
        <ul className="setup-banner-list">
          {skipped.map((m) => (
            <li key={m.step}>
              {m.text}{" "}
              <Button variant="ghost" onClick={() => openSetupStep(m.step)}>{m.action}</Button>
            </li>
          ))}
        </ul>
        <div className="row">
          <Button variant="ghost" onClick={() => setSkipped(null)}>Dismiss</Button>
        </div>
      </Notice>
    </div>
  ) : setupMissing && (
    <div className="setup-banner">
      <Notice tone="warn">
        <strong>Setup isn't finished.</strong> You can browse public QuickAgents now. To run or
        build one, these are still to do:
        <ul className="setup-banner-list">
          {setupMissing.map((m) => <li key={m}>{m}</li>)}
        </ul>
        <div className="row">
          <Button variant="primary" onClick={() => nav({ page: "settings", ...SETTINGS_FOR.setupNotice })}>Open Settings</Button>
          <Button variant="ghost" onClick={() => setSetupMissing(null)}>Dismiss</Button>
        </div>
      </Notice>
    </div>
  );
  const unsafeShown = !!settings?.unsafeMode || unsafeLive;
  // The active registry holds a token: the sidebar shows Publisher.
  const signedIn = !!settings?.registries.some((r) => r.url === registry && r.hasToken);

  return (
    <CornerHost.Provider value={corner}>
      <div className="shell">
        <TextSizeKeys />
        <div className="sidebar">
          <div className="brand">
            <Wordmark sub="Desktop" />
            <button
              type="button"
              className={`bell${route.page === "notifications" ? " active" : ""}`}
              aria-label={bellLabel(unread)}
              title={bellLabel(unread)}
              aria-current={route.page === "notifications" ? "page" : undefined}
              onClick={() => nav({ page: "notifications" })}
              data-bell
            >
              <BellIcon />
              {bellCount(unread) && <span className="bell-count" data-bell-count>{bellCount(unread)}</span>}
            </button>
          </div>
          <SidebarNav
            page={route.page}
            onNav={(page) => nav({ page } as Route)}
            installedUpdates={installedUpdates}
            signedIn={signedIn}
            agents={agentNavEntries(agents)}
            agent={route.page === "persistent" ? route.id : undefined}
            onOpenAgent={(id) => nav({ page: "persistent", id })}
            meetings={meetings}
            sections={SECTIONS}
            section={route.page === "settings" ? route.section : undefined}
            onOpenSection={(id) => nav({ page: "settings", section: id as SettingsSection })}
          />
          <div className="foot">
            {/* Unsafe Mode in words, beside the red edge below. */}
            {unsafeShown && (
              <UnsafeBadge running={!settings?.unsafeMode} onOpen={() => setRoute({ page: "settings", ...SETTINGS_FOR.unsafeMode })} />
            )}
            {/* The Coding agent's own badge while its segment lives; the red
                edge stays Unsafe Mode's. */}
            {coderRunning(agents) && (
              <button type="button" className="badge warn coder-badge" title="The Coding agent is running: it can run programs, reach the web and your dev server." onClick={() => nav({ page: "persistent", id: CODER_AGENT })}>
                Coding agent running
              </button>
            )}
            {/* Report bug, directly above the version: a card over the
                page, filed with the active registry as the person signed
                in there. */}
            <button type="button" className="report-bug" onClick={() => setReportingBug("")}>Report bug</button>
            {version && <div>v{version}</div>}
            {newer?.available && !newer.dismissed && (
              <div className="update-line">
                <button
                  type="button"
                  onClick={() => setRoute({ page: "settings", ...SETTINGS_FOR.selfUpdate })}
                  title={
                    newer.available.retired
                      ? `Agentry Desktop ${newer.available.version} is signed with a key that has since been retired: genuine but out of date, and it will not be installed — open Settings`
                      : `Agentry Desktop ${newer.available.version} is available — open Settings`
                  }
                >
                  {/* The caveat Settings gives, in the chrome too: a release
                      signed by a retired key is shown, never offered as an
                      update. */}
                  {newer.available.version} is available{newer.available.retired && " (retired key, not installed)"}
                </button>
                <button
                  type="button"
                  className="dismiss"
                  aria-label="Not now"
                  title="Not now — this comes back next time the app starts"
                  onClick={() => DismissSelfUpdate().then(setNewer).catch(() => {})}
                >
                  ×
                </button>
              </div>
            )}
            <div className="nowrap" title={registry}>{registry.replace(/^https?:\/\//, "")}</div>
          </div>
        </div>
        {reportingBug !== false && (
          <BugReportDialog
            registry={registry}
            signedIn={signedIn}
            initialText={reportingBug}
            onClose={() => setReportingBug(false)}
            onSignIn={() => {
              setReportingBug(false);
              nav({ page: "settings", ...SETTINGS_FOR.bugReportSignIn });
            }}
          />
        )}
        {/* A persistent agent's page lays its three panes over the whole
            content area, with no scroller of the content's own. */}
        <main ref={content} className={route.page === "persistent" ? "content content-full" : "content"}>
          {/* A settings file that cannot be read is left as it is: what is
              wrong and what to do, over every page. */}
          {settingsError && (
            <div className="machine-gate" data-settings-error>
              <ErrorBox error={settingsError} onRetry={readSettings} />
            </div>
          )}
          {/* This computer's administrator requires a sign-in nothing runs
              without: said over every page, with the way to it. */}
          {machineGate(settings?.machine) && !(route.page === "settings") && (
            <div className="machine-gate" data-machine-gate>
              <Notice tone="warn">
                {machineGate(settings?.machine)}{" "}
                <Button variant="link" onClick={() => nav({ page: "settings", ...SETTINGS_FOR.homeSignIn })}>Sign in</Button>
              </Notice>
            </div>
          )}
          {/* A render fault shows its way back here, under a sidebar that
              still works. */}
          <Recover subject="This page" resetKey={JSON.stringify(route)}>
            {route.page === "home" && (
              <Home
                registry={registry}
                settings={settings}
                banner={setupBanner}
                open={{
                  library: () => nav({ page: "library" }),
                  browse: () => nav({ page: "browse" }),
                  agent: (reg, ns, name) => nav({ page: "agent", ns, name, registry: reg, back: "home" }),
                  profile: () => nav({ page: "settings", ...SETTINGS_FOR.homeProfile }),
                  signIn: () => nav({ page: "settings", ...SETTINGS_FOR.homeSignIn }),
                  runDefaults: () => nav({ page: "settings", ...SETTINGS_FOR.homeRunDefaults }),
                  run: (row) => nav({ page: "run", source: row.source === "hosted" ? "hosted" : "local", id: row.id, registry: row.registry, back: "home" }),
                  runHistory: () => nav({ page: "settings", ...SETTINGS_FOR.homeRunHistory }),
                  deliverables: () => nav({ page: "settings", ...SETTINGS_FOR.homeDeliverables }),
                  runAgent: (reg, ns, name) => nav({ page: "agent", ns, name, registry: reg, back: "home", run: true }),
                  settings: () => nav({ page: "settings", ...SETTINGS_FOR.homeSettings }),
                  scheduled: () => nav({ page: "scheduled" }),
                  meetings: () => nav({ page: "meetings" }),
                  persistentAgents: () => nav({ page: "agents" }),
                  persistentAgent: (id) => nav({ page: "persistent", id }),
                  provider: () => nav({ page: "settings", ...SETTINGS_FOR.mainModel }),
                  draft: () => nav({ page: "build", view: "describe" }),
                  createKnowledge: (place) => {
                    nav({ page: "knowledge" });
                    if (!knowledgeFlow || !flowInFlight) setKnowledgeFlow({ registry, place });
                    setFlowMinimized(false);
                  },
                  knowledge: () => nav({ page: "knowledge" }),
                  voice: () => nav({ page: "voice" }),
                  setup: () => setShowWizard(true),
                  runhosts: (name) => nav(name ? { page: "runhost", name } : { page: "runhosts" }),
                  reviewKey: () => nav({ page: "settings", ...SETTINGS_FOR.reviewKey }),
                }}
              />
            )}
            {route.page === "scheduled" && (
              <Scheduled
                registry={registry}
                onSignIn={() => nav({ page: "settings", ...SETTINGS_FOR.homeSignIn })}
                focus={route.focus}
                onOpenRun={(id, hosted) => nav({ page: "run", source: hosted ? "hosted" : "local", id, ...(hosted ? { registry } : {}), back: "scheduled" })}
                onScheduleAgent={(reg, ns, name) => nav({ page: "agent", ns, name, registry: reg, back: "scheduled", run: true, schedule: true })}
              />
            )}
            {route.page === "run" && (
              <RunPage
                key={`${route.source}:${route.registry || registry}:${route.id}`}
                source={route.source}
                id={route.id}
                registry={route.registry || registry}
                backLabel={BACK_LABEL[route.back ?? "home"]}
                onBack={() => nav({ page: route.back ?? "home" })}
                onOpenPlace={(page) => nav({ page })}
                onOpenDraft={(draft) => {
                  stageRecordedDraft(draft);
                  setRegistry(route.registry || registry);
                  setOpenDraftRev((n) => n + 1);
                  nav({ page: "build" });
                }}
                onRunAgain={(reg, ns, name) => nav({ page: "agent", ns, name, registry: reg, back: "home", run: true })}
                onReport={setReportingBug}
              />
            )}
            {route.page === "persistent" && <PersistentAgentPage key={route.id} name={route.id} registry={registry} onOpenRun={(id) => nav({ page: "run", source: "local", id })} />}
            {route.page === "agents" && <Agents registry={registry} onOpenAgent={(id) => nav({ page: "persistent", id })} />}
            {route.page === "plugins" && <Plugins onOpen={(page) => nav({ page })} />}
            {route.page === "meetings" && <MeetingNotes />}
            {route.page === "computer" && <ComputerUse />}
            {route.page === "runhosts" && <RunhostsPage onOpen={(name) => nav({ page: "runhost", name })} />}
            {route.page === "runhost" && <RunhostPage key={route.name} name={route.name} onBack={() => nav({ page: "runhosts" })} />}
            {route.page === "notifications" && <Notifications registry={registry} onOpen={openNotice} />}
            {route.page === "browse" && (
              // Browse takes its query only when it mounts, so the key gives
              // a new search from the Library a fresh Browse.
              <Browse key={route.q ?? ""} registry={registry} initialQuery={route.q} onOpenAgent={(ns, name) => nav({ page: "agent", ns, name })} />
            )}
            {route.page === "agent" && (
              <AgentPage
                registry={route.registry ?? registry}
                ns={route.ns}
                name={route.name}
                backLabel={BACK_LABEL[route.back ?? "browse"]}
                onBack={() => nav({ page: route.back ?? "browse" })}
                openRun={route.run}
                openSchedule={route.schedule}
                // Edit opens in the Build tab, which submits to the app's
                // registry: offered only for that registry's QuickAgents.
                onOpenReviewKey={() => nav({ page: "settings", ...SETTINGS_FOR.reviewKey })}
                // Fork goes into the app's registry, so it is offered there
                // only, and only while it is signed in.
                onFork={signedIn && sameRegistry(route.registry ?? registry, registry)
                  ? (fns, fname, sentence) => nav({ page: "publisher", follow: { namespace: fns, name: fname, sentence } })
                  : undefined}
                onOpenAgent={(ons, oname) => nav({ page: "agent", ns: ons, name: oname, registry: route.registry, back: route.back })}
                onOpenPersistentAgent={(id) => nav({ page: "persistent", id })}
                onEdit={!sameRegistry(route.registry ?? registry, registry) ? undefined : () => {
                  requestEdit({ registry: route.registry ?? registry, namespace: route.ns, name: route.name });
                  setOpenEditRev((n) => n + 1);
                  nav({ page: "build" });
                }}
              />
            )}
            {route.page === "library" && (
              <Library
                registry={registry}
                onBrowse={(q) => nav({ page: "browse", q })}
                onOpenAgent={(reg, ns, name) => nav({ page: "agent", ns, name, registry: reg, back: "library" })}
              />
            )}
            {route.page === "publisher" && (
              <Publisher
                key={route.follow ? `${route.follow.namespace}/${route.follow.name}` : "publisher"}
                registry={registry}
                follow={route.follow}
                onOpenAgent={(ns, name) => nav({ page: "agent", ns, name, back: "publisher" })}
                onEdit={(ns, name) => {
                  requestEdit({ registry, namespace: ns, name });
                  setOpenEditRev((n) => n + 1);
                  nav({ page: "build" });
                }}
                onOpenSettings={() => nav({ page: "settings", ...SETTINGS_FOR.publisherSignIn })}
              />
            )}
            {route.page === "voice" && (
              <Voice
                key={route.view ?? "start"}
                initialPage={route.view}
                registry={registry}
                onOpenSettings={() => nav({ page: "settings", ...SETTINGS_FOR.knowledgeSignIn })}
              />
            )}
            {route.page === "knowledge" && (
            <Knowledge
              registry={registry}
              onOpenSettings={() => nav({ page: "settings", ...SETTINGS_FOR.knowledgeSignIn })}
              onCreate={(addTo, place) => {
                // A build in flight is brought back rather than a second
                // started (one build at a time); a flow that is over, or not
                // yet started, gives way to the one asked for, preset to the
                // place whose page asked.
                if (!knowledgeFlow || !flowInFlight) setKnowledgeFlow({ registry, addTo, place });
                setFlowMinimized(false);
              }}
              rev={knowledgeRev}
              previewRequest={previewRequest}
              onPreviewRequestSeen={clearPreviewRequest}
            />
          )}
            {route.page === "build" && (
              <Build key={route.view ?? "start"} initialView={route.view ?? "start"} registry={registry} openDraftRev={openDraftRev} openEditRev={openEditRev} onOpenAgent={(ns, name) => nav({ page: "agent", ns, name })} onOpenSettings={() => nav({ page: "settings", ...SETTINGS_FOR.describeKey })} onOpenReviewKey={() => nav({ page: "settings", ...SETTINGS_FOR.reviewKey })} onOpenLibrary={() => nav({ page: "library" })} onOpenPersistentAgent={(id) => nav({ page: "persistent", id })} />
            )}
            {route.page === "validate" && <Validate registry={registry} onOpenSettings={() => nav({ page: "settings", ...SETTINGS_FOR.reviewKey })} />}
            {route.page === "settings" && (
              <Settings
                settings={settings}
                activeRegistry={registry}
                onChanged={refreshSettings}
                onSelectRegistry={setRegistry}
                onRunSetup={() => setShowWizard(true)}
                section={route.section}
                part={route.part}
                onOpen={(section, part) => nav({ page: "settings", section, part })}
                onOpenRunhosts={() => nav({ page: "runhosts" })}
              />
            )}
          </Recover>
        </main>
        <DraftFlow
          registry={registry}
          onOpenDraft={() => {
            setRoute({ page: "build" });
            setOpenDraftRev((n) => n + 1);
          }}
        />
        <RunFlow onBackToSetup={setReopened} onRunAgain={runAgain} onReport={setReportingBug} />
        <HostedRunFlow onBackToSetup={setReopened} onRunAgain={runAgain} onReport={setReportingBug} />
        <ChatFlow onBackToSetup={setReopened} />
        <ReviewFlow />
        <VoiceFlow onOpenVoice={(view) => nav({ page: "voice", view })} />
        <DesignerFlow onOpenDesigns={() => nav({ page: "settings", section: "report-design" })} />
        {reopened && (
          <RunPanel
            {...reopened.panel}
            initialForm={reopened.form}
            initialRun={reopened.runNow}
            onClose={() => setReopened(null)}
          />
        )}
        {knowledgeFlow && (
          <KnowledgeCreate
            registry={knowledgeFlow.registry}
            addTo={knowledgeFlow.addTo}
            place={knowledgeFlow.place}
            minimized={flowMinimized}
            onMinimize={() => setFlowMinimized(true)}
            onRestore={() => setFlowMinimized(false)}
            onInFlight={(v) => {
              setFlowInFlight(v);
              if (!v) setKnowledgeRev((n) => n + 1);
            }}
            onClose={() => {
              setKnowledgeFlow(null);
              setFlowMinimized(false);
              setFlowInFlight(false);
              setKnowledgeRev((n) => n + 1);
            }}
            onPreview={(name) => {
              setKnowledgeFlow(null);
              setFlowMinimized(false);
              setFlowInFlight(false);
              setKnowledgeRev((n) => n + 1);
              // The pack is the build's registry's, which the person may
              // have switched away from while it ran.
              setPreviewRequest({ registry: knowledgeFlow.registry, name });
              setRoute({ page: "knowledge" });
            }}
          />
        )}
        {whatsNew && !showWizard && (
          <WhatsNew
            data={whatsNew}
            mode="start"
            onClose={() => {
              setWhatsNew(null);
              WhatsNewAPI.Dismiss().catch(() => {});
            }}
            onOpenReleases={(url) => OpenExternal(url).catch(() => {})}
          />
        )}
        {showWizard && settings && (
          <Wizard
            settings={settings}
            activeRegistry={registry}
            onChanged={refreshSettings}
            onSelectRegistry={setRegistry}
            onFinish={finishWizard}
            initialStep={wizardStep}
          />
        )}
        <div className="corner-cards" ref={setCorner} />
        <ShowingReporter route={route} />
        {unsafeShown && <UnsafeGlow />}
      </div>
    </CornerHost.Provider>
  );
}
