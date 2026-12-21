// A persistent agent's Configuration as cards, as logic: which of the
// grids each roster entry is drawn in, the icon it is drawn with, the words
// and the tone of its state, whether a click switches it, what its menu
// offers, and the Add card that ends each grid. Pure, so the components and
// their tests share it. Every name and line is data the runner, the agent
// or the person wrote, drawn as text.
import type * as app from "../bindings/github.com/blaktron/agentry-desktop/internal/app/models";
import { AGENT_STATES, agentCalled } from "./persistentAgents.ts";

/** The grids, in their order. Mail and calendar is the Assistant's alone:
 *  its enabled mail providers' servers and their switches, and its
 *  calendar feeds. */
export type GridKey = "apps" | "mail" | "accounts" | "skills" | "abilities";

export const GRID_TITLES: Record<GridKey, string> = {
  apps: "Apps and servers",
  mail: "Mail and calendar",
  accounts: "Accounts and secrets",
  skills: "Skills",
  abilities: "Abilities and folders",
};

const GRID_ORDER: GridKey[] = ["apps", "mail", "accounts", "skills", "abilities"];

/** The agent's mail providers, as the page reads them. */
type Providers = Pick<app.PersistentAgentView, "mailProviders">;

/** providerOf is the mail provider whose server an entry is, or one of
 *  whose switches it is (server:<key>:<switch>), if any. */
export function providerOf(e: { id?: string }, agent: Providers): app.PersistentMailProviderView | undefined {
  const id = e.id ?? "";
  return (agent.mailProviders ?? []).find((p) => p.servers.some((s) => id === s || id.startsWith(`${s}:`)));
}

/** gridOf is the grid an entry is drawn in: a mail provider's server and
 *  its switches, and a calendar feed, are mail and calendar; other servers and what they may
 *  change (an offered server's writes, an image server's switches), and the applications
 *  on the person's computer with their code agreement and computer use, are apps; accounts and secrets are what the agent signs in with;
 *  skills are skills; the rest (folders, memory, the heartbeat, commands,
 *  egress, the browser, the dev server, ports, knowledge packs) are its
 *  abilities. A kind this build does not know is an ability. */
export function gridOf(e: Pick<app.PersistentRosterEntry, "kind"> & { id?: string }, agent: Providers = { mailProviders: [] }): GridKey {
  if (providerOf(e, agent)) return "mail";
  switch (e.kind) {
    case "calendar":
      return "mail";
    case "server":
    case "server-writes":
    case "server-switch":
    case "desktop":
    case "desktop-exec":
      return "apps";
    case "account":
    case "secret":
      return "accounts";
    case "skill":
      return "skills";
    default:
      return "abilities";
  }
}

/** The roster kind of a messenger's entry: drawn on the Messengers card,
 *  never in a grid. */
export const MESSENGER_KIND = "messenger";

/** What an Add card adds. */
export type AddKind = "server" | "skill" | "secret" | "account" | "provider" | "calendar";

/** One grid as the Configuration draws it: its entries in the roster's
 *  order and its Add cards, none where the agent takes nothing of that
 *  kind from the person. */
export type Grid = { key: GridKey; title: string; entries: app.PersistentRosterEntry[]; adds: AddKind[] };

/** configGrids are the agent's grids. A grid with no entry and no Add
 *  card is left out. withAdds is false where the cards are only shown, as
 *  on the agent's page. */
export function configGrids(agent: Pick<app.PersistentAgentView, "roster" | "keepsSecrets" | "takesSkills" | "codes" | "mailProviders"> & { readsCalendars?: boolean }, withAdds = true): Grid[] {
  const adds: Record<GridKey, AddKind[]> = {
    apps: ["server"],
    mail: [...(disabledProviders(agent).length > 0 ? (["provider"] as const) : []), ...(agent.readsCalendars ? (["calendar"] as const) : [])],
    accounts: [...(agent.codes ? (["account"] as const) : []), ...(agent.keepsSecrets ? (["secret"] as const) : [])],
    skills: agent.takesSkills ? ["skill"] : [],
    abilities: [],
  };
  return GRID_ORDER.map((key) => ({
    key,
    title: GRID_TITLES[key],
    entries: agent.roster.filter((e) => e.kind !== MESSENGER_KIND && gridOf(e, agent) === key),
    adds: withAdds ? adds[key] : [],
  })).filter((g) => g.entries.length > 0 || g.adds.length > 0);
}

/** What a card is drawn with: one of Agentry's own glyphs, a kept icon of a
 *  server the person added, or a monogram. */
export type CardIcon = { kind: "glyph"; key: string } | { kind: "image"; src: string } | { kind: "monogram"; text: string };

/** The glyphs this build draws: configGlyphs.tsx draws each of them, and
 *  its table is typed by this list, so neither can lack one. */
export const GLYPH_KEYS = [
  "git", "encyclopedia", "docs", "scan", "weather", "map", "mail", "search", "server",
  "folder", "box", "memory", "clock", "terminal", "globe", "browser", "host", "plug", "book", "skill", "key", "person", "mic", "calendar", "chat",
] as const;
export type GlyphKey = (typeof GLYPH_KEYS)[number];
const GLYPHS: ReadonlySet<string> = new Set(GLYPH_KEYS);

// A kept icon is a data: URL of a PNG, JPEG or WebP and nothing else: the
// page loads no image from anywhere.
const IMAGE = /^data:image\/(png|jpeg|webp);base64,[A-Za-z0-9+/]+=*$/;

/** cardIcon is the icon an entry is drawn with: a server the person added
 *  by its kept icon, a built-in's server by Agentry's glyph for it, an
 *  ability by the glyph of what it is, and anything else by a monogram. */
export function cardIcon(e: Pick<app.PersistentRosterEntry, "id" | "kind" | "name" | "icon" | "iconKey">): CardIcon {
  if (e.icon && IMAGE.test(e.icon)) return { kind: "image", src: e.icon };
  if (e.iconKey && GLYPHS.has(e.iconKey)) return { kind: "glyph", key: e.iconKey };
  const byID: Record<string, string> = { share: "folder", data: "box", memory: "memory", heartbeat: "clock", "dependency-scan": "scan", commands: "terminal", egress: "globe", browser: "browser", "desktop:computer": "browser", web: "search", fetch: "globe", unreviewed: "scan" };
  if (Object.hasOwn(byID, e.id)) return { kind: "glyph", key: byID[e.id] };
  const byKind: Record<string, string> = { files: "folder", memory: "memory", tasks: "clock", host: "host", port: "plug", knowledge: "book", skill: "skill", secret: "key", account: "person", meetings: "mic", calendar: "calendar", subagent: "box", voice: "person", messenger: "chat", desktop: "plug", "desktop-exec": "terminal" };
  if (Object.hasOwn(byKind, e.kind)) return { kind: "glyph", key: byKind[e.kind] };
  return { kind: "monogram", text: monogram(e.name) };
}

/** monogram is one or two capitals for a name: the first letters of its
 *  first two words, a package's scope and version left out ("npm:@acme/pdf-tools@1.2.0"
 *  is "PT"). */
export function monogram(name: string): string {
  let n = name.replace(/^(npm|pypi):/i, "").replace(/@[^@/]*$/, "");
  n = n.replace(/^@[^/]+\//, "").replace(/^https?:\/\//i, "");
  const words = n.split(/[^A-Za-z0-9]+/).filter(Boolean);
  const letters = words.slice(0, 2).map((w) => w[0].toUpperCase()).join("");
  return letters || "?";
}

/** How a card's state reads: on (full colour), off (greyed), busy (an
 *  install or a change waiting for the next turn), attention (it needs a
 *  sign-in or a set-up, or the running agent could not start with it and
 *  went on without it) or failed. */
export type Tone = "on" | "off" | "busy" | "attention" | "failed";

export type CardState = { words: string; tone: Tone; retry: boolean; reason?: string };

/** cardState is an entry's state as its card draws it. A server installs
 *  in the agent's background while it runs, and is ready only while the
 *  agent runs here; a failed install keeps its reason and offers Retry. */
export function cardState(agent: Pick<app.PersistentAgentView, "state">, e: Pick<app.PersistentRosterEntry, "kind" | "state" | "on" | "reason">): CardState {
  const live = agent.state === AGENT_STATES.running;
  switch (e.state) {
    case "installing":
      return { words: "Installing…", tone: "busy", retry: false };
    case "failed":
      return { words: "Failed", tone: "failed", retry: true, reason: e.reason || undefined };
    case "needs-sign-in":
      return { words: "Needs a sign-in", tone: "attention", retry: false, reason: e.reason || undefined };
    case "needs-set-up":
      return { words: "Needs setting up", tone: "attention", retry: false, reason: e.reason || undefined };
    case "not-applied":
      return { words: "Not applied", tone: "attention", retry: false, reason: e.reason || undefined };
    case "pending":
      return e.on
        ? { words: e.kind === "server" && live ? "Ready, joins at your next message" : "On at the next turn", tone: "busy", retry: false }
        : { words: "Off at the next turn", tone: "off", retry: false };
    case "on":
      return { words: e.kind === "server" ? (live ? "Ready" : "On") : "On", tone: "on", retry: false };
    default:
      return { words: "Off", tone: "off", retry: false };
  }
}

/** Whether a click on the card switches it: never a fixed entry or one an
 *  organization locks on; one that
 *  is on always, so it can be turned off whatever it waits for; one that is
 *  off unless it waits on an install, a sign-in or a set-up. */
export function cardSwitches(e: Pick<app.PersistentRosterEntry, "fixed" | "state" | "on"> & { locked?: boolean; id?: string; reason?: string }): boolean {
  // An entry an organization's managed settings lock on has no switch.
  if (e.fixed || e.locked) return false;
  // Without AI Review carries the organization's refusal as its reason
  // while it is off: the switch stays off, and the card says why.
  if (bypassRefusal(e)) return false;
  return e.on || (e.state !== "installing" && e.state !== "needs-sign-in" && e.state !== "needs-set-up");
}

/** The id of the roster entry that runs the web tools, the browser and
 *  fetch without AI Review. */
export const UNREVIEWED_ID = "unreviewed";

/** bypassRefusal is the sentence an organization's managed settings give
 *  for refusing Without AI Review, or "" while the entry may be switched:
 *  a card that is off and carries one is shown with a disabled switch. */
export function bypassRefusal(e: Pick<app.PersistentRosterEntry, "on"> & { id?: string; reason?: string }): string {
  return e.id === UNREVIEWED_ID && !e.on && e.reason ? e.reason : "";
}

/** isBypass says the entry is Without AI Review, whose card carries its
 *  sentence as a warning. */
export function isBypass(e: { id?: string }): boolean {
  return e.id === UNREVIEWED_ID;
}

/** siteChange is the change that adds or removes hosts of an entry's site
 *  list: the browser's or fetch's, or null for an entry that takes none. */
export function siteChange(id: string, add: string[], remove: string[]): Partial<app.PersistentChange> | null {
  switch (id) {
    case "browser":
      return { addBrowserSites: add, removeBrowserSites: remove };
    case "fetch":
      return { addFetchSites: add, removeFetchSites: remove };
  }
  return null;
}

/** sitesOf reads the hosts a person typed: separated by commas, spaces
 *  or lines, without repeats. The runner checks each one's form. */
export function sitesOf(text: string): string[] {
  const out: string[] = [];
  for (const h of text.split(/[\s,]+/)) {
    const host = h.trim().toLowerCase();
    if (host && !out.includes(host)) out.push(host);
  }
  return out;
}

/** siteListWords says what an entry's site list does today. */
export function siteListWords(e: Pick<app.PersistentRosterEntry, "id" | "sites">): string {
  const what = e.id === "browser" ? "browser" : "fetch";
  const sites = e.sites ?? [];
  return sites.length === 0 ? `The ${what} reaches any public address.` : `The ${what} reaches only: ${sites.join(", ")}.`;
}

/** What a server's card offers for its sign-in, or null for a server that
 *  does not sign in by OAuth: Sign in, or Sign in again and Remove the
 *  sign-in once the agent keeps a connection. now says the card shows the
 *  button itself, for a server that is on and waits for its sign-in. */
export type SignInOffer = { server: string; label: string; remove: boolean; now: boolean };

export function signInOffer(e: Pick<app.PersistentRosterEntry, "kind" | "state" | "signInServer" | "signedIn">): SignInOffer | null {
  if (e.kind !== "server" || !e.signInServer) return null;
  return {
    server: e.signInServer,
    label: e.signedIn ? "Sign in again" : "Sign in",
    remove: !!e.signedIn,
    now: e.state === "needs-sign-in" && !e.signedIn,
  };
}

/** What Remove does to an entry the person added, or null where it has
 *  none: a built-in's entry is switched, never removed. */
export type RemoveAction =
  | { kind: "change"; change: { removeServer?: string; removeKnowledge?: string; removePort?: string }; what: string }
  | { kind: "skill"; name: string; what: string }
  | { kind: "secret"; name: string; what: string }
  | { kind: "account"; host: string; what: string }
  | { kind: "calendar"; name: string; what: string };

// after is what an entry's id holds after its kind's prefix.
const after = (id: string, prefix: string) => (id.startsWith(prefix) ? id.slice(prefix.length) : "");

/** removeAction is what Remove does to an entry, or null for one the
 *  person did not add. */
export function removeAction(e: Pick<app.PersistentRosterEntry, "id" | "kind" | "name" | "grantedBy">): RemoveAction | null {
  if (e.grantedBy !== "you") return null;
  switch (e.kind) {
    case "server":
      return { kind: "change", change: { removeServer: e.id }, what: `The server ${e.name}` };
    case "knowledge": {
      const pack = after(e.id, "knowledge:") || e.name;
      return { kind: "change", change: { removeKnowledge: pack }, what: `The pack ${pack}` };
    }
    case "port": {
      const port = after(e.id, "port:");
      return port ? { kind: "change", change: { removePort: port }, what: `The port ${port}` } : null;
    }
    case "skill": {
      const name = after(e.id, "skill:");
      return name ? { kind: "skill", name, what: `The skill ${name}` } : null;
    }
    case "secret": {
      const name = after(e.id, "secret:");
      return name ? { kind: "secret", name, what: `The secret ${name}` } : null;
    }
    case "account": {
      const host = after(e.id, "account:");
      return host ? { kind: "account", host, what: `The account on ${host}` } : null;
    }
    case "calendar": {
      const name = after(e.id, "calendar:");
      return name ? { kind: "calendar", name, what: `The calendar feed ${name}` } : null;
    }
  }
  return null;
}

/** What an entry's Set up asks for: the secret an offered server needs, or
 *  an account on a host: the secret's or the account's Add form, its name
 *  or its host filled in. */
export type SetUp = { kind: "secret"; name: string } | { kind: "account"; host: string } | { kind: "google" } | { kind: "microsoft" } | { kind: "fastmail" };

/** An open Add form: what it adds, what it is filled in with, and the grid
 *  it is drawn under. A Set up's form is drawn under the grid of the card
 *  that asked, so it opens where the person is looking, and on a page that
 *  draws no Add card too. */
export type AddForm = { kind: AddKind; secretName?: string; host?: string; grid: GridKey };

/** setUpForm is the form a Set up opens from a card in grid, or null for
 *  Google Workspace, Microsoft 365 and Fastmail, whose set-ups are panels
 *  of their own. */
export function setUpForm(s: SetUp, grid: GridKey): AddForm | null {
  switch (s.kind) {
    case "secret":
      return { kind: "secret", secretName: s.name, grid };
    case "account":
      return { kind: "account", host: s.host, grid };
    default:
      return null;
  }
}

/** addFormOf is the form an Add card in grid opens. */
export function addFormOf(kind: AddKind, grid: GridKey): AddForm {
  return { kind, grid };
}

/** setUpOf is what an entry's Set up asks for, or null for one that
 *  needs none now; Fastmail's always has one. */
export function setUpOf(e: Pick<app.PersistentRosterEntry, "state" | "setUpSecret" | "setUpAccount" | "setUpGoogle" | "setUpMicrosoft" | "setUpFastmail">): SetUp | null {
  // Fastmail's token is a stored secret, but Fastmail is asked about it
  // before it is kept: its own panel, not the secret's form, which also
  // replaces or removes a kept token.
  if (e.setUpFastmail) return { kind: "fastmail" };
  if (e.state !== "needs-set-up") return null;
  if (e.setUpSecret) return { kind: "secret", name: e.setUpSecret };
  if (e.setUpAccount) return { kind: "account", host: e.setUpAccount };
  if (e.setUpGoogle) return { kind: "google" };
  if (e.setUpMicrosoft) return { kind: "microsoft" };
  return null;
}

/** googleWords is what the Google Workspace set-up says it holds: the client,
 *  then the account gog named, never anything of the client itself. */
export function googleWords(g: Pick<app.PersistentGoogleView, "client" | "account" | "stale"> | null | undefined): string {
  if (!g || !g.client) return "No Google Cloud client yet.";
  if (!g.account) return "Your Google Cloud client is kept. Sign in next.";
  if (g.stale) return `Signed in as ${g.account} with your earlier client: sign in again with the new one.`;
  return `Signed in as ${g.account}.`;
}

/** googleScopeWords says what a sign-in asks Google for: read-only unless
 *  the server's "allow changes" switch is on, so switching it on later
 *  needs a new sign-in. */
export function googleScopeWords(roster: Pick<app.PersistentRosterEntry, "id" | "on">[]): string {
  const writes = roster.some((e) => e.id === "server:gog:writes" && e.on);
  return writes
    ? "The sign-in asks Google to let it change things as well as read them, since Allow changes is on."
    : "The sign-in asks Google for read-only access. To let it change things, switch Allow changes on first, then sign in again.";
}

/** What a card's menu offers: Set up, Remove, on a mail provider's
 *  server Disable that provider, and on a calendar feed Rename, with the
 *  feed's name. */
export type CardMenu = { setUp: SetUp | null; remove: RemoveAction | null; disable: app.PersistentMailProviderView | null; rename: string | null };

export function cardMenu(e: app.PersistentRosterEntry, agent: Providers = { mailProviders: [] }): CardMenu {
  const p = providerOf(e, agent);
  const feed = e.kind === "calendar" ? after(e.id, "calendar:") : "";
  return { setUp: setUpOf(e), remove: removeAction(e), disable: p && p.servers.includes(e.id) ? p : null, rename: feed || null };
}

/** disabledProviders are the mail providers the Add a provider card offers. */
export function disabledProviders(agent: Providers): app.PersistentMailProviderView[] {
  return (agent.mailProviders ?? []).filter((p) => !p.enabled);
}

/** providerWords is what the Add a provider panel says of a provider: the
 *  account it is still signed in as, or that it needs setting up. */
export function providerWords(p: Pick<app.PersistentMailProviderView, "accounts">): string {
  return p.accounts.length > 0 ? `Still signed in as ${p.accounts.join(", ")}: enabling it needs no new sign-in.` : "Set it up after enabling it.";
}

/** Who granted an entry, in words: the person, the release's publisher
 *  (an installed agent's declared entries), an organization's managed
 *  settings, or Agentry (a built-in's). */
export function grantedWords(e: Pick<app.PersistentRosterEntry, "grantedBy"> & { organization?: string; locked?: boolean }): string {
  if (e.grantedBy === "you") return "Added by you";
  if (e.grantedBy === "release") return "From the publisher";
  if (e.grantedBy === "organization") {
    const org = e.organization || "your organization";
    return e.locked ? `Managed by ${org}` : `Set by ${org}`;
  }
  return "Built in";
}

/** A secret's name as the CLI takes it: an upper-case letter, then
 *  upper-case letters, digits and underscores, at most 64. The runner
 *  holds the rest of the rule (names it sets itself are refused there). */
export const SECRET_NAME = /^[A-Z][A-Z0-9_]{0,63}$/;

/** Whether the secret form's value is one the CLI takes: 8 bytes to 16 KiB
 *  on one line, no control character. */
export function secretValueOK(v: string): boolean {
  const n = new TextEncoder().encode(v).length;
  // eslint-disable-next-line no-control-regex
  return n >= 8 && n <= 16 * 1024 && !/[\u0000-\u001f\u007f]/.test(v);
}

/** An Entra application (client) id, as the CLI takes it: a GUID. The CLI
 *  also refuses the server's own default client. */
export const ENTRA_ID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** The tenants the set-up offers: "" asks Microsoft which kind the address
 *  is; a tenant's own id is typed instead. */
export const MICROSOFT_TENANTS: { value: string; label: string }[] = [
  { value: "", label: "Ask Microsoft (from my address)" },
  { value: "consumers", label: "A personal account (Outlook.com, Hotmail, Live)" },
  { value: "organizations", label: "A work or school account" },
];

/** microsoftAdminWords is what the Microsoft 365 set-up says of a work or
 *  school account's administrator, for the account kind chosen ("" asks
 *  Microsoft, "org" is one organization's tenant): nothing for a personal
 *  account. who is the agent in a sentence. */
export function microsoftAdminWords(kind: string, who: string): string {
  if (kind === "consumers") return "";
  if (kind === "") {
    return `A work or school account usually needs its administrator to approve your app first. Ask ${who} to write the request.`;
  }
  return `Your organization's administrator will most likely have to approve your app before you can sign in (admin consent for its permissions). Ask ${who} to help you set up Microsoft 365 for a work account: it writes the request for you to send.`;
}

/** microsoftWords is what the Microsoft 365 set-up says it holds: the app,
 *  the person's own Entra app or Agentry's own Microsoft app where the
 *  registry offers one (agentryApp) and no Entra app is kept, then the
 *  account the server named, never anything secret. */
export function microsoftWords(m: Pick<app.PersistentMicrosoftView, "clientID" | "account" | "stale" | "signedInWithAgentryApp"> | null | undefined, agentryApp = false): string {
  if (m?.account && m.signedInWithAgentryApp) {
    return m.stale
      ? `Signed in as ${m.account} with Agentry's Microsoft app: sign in again to use your own app.`
      : `Signed in as ${m.account} with Agentry's Microsoft app.`;
  }
  if (!m || !m.clientID) return agentryApp ? "Agentry's Microsoft app is ready. Sign in next." : "No Entra app yet.";
  if (!m.account) return "Your Entra app is kept. Sign in next.";
  if (m.stale) return `Signed in as ${m.account} with your earlier app: sign in again with the new one.`;
  return `Signed in as ${m.account}.`;
}

/** microsoftCanSignIn says the sign-in has an app to run with: the
 *  person's own Entra app, or Agentry's own Microsoft app where the
 *  registry offers it. */
export function microsoftCanSignIn(m: Pick<app.PersistentMicrosoftView, "clientID"> | null | undefined, agentryApp: boolean): boolean {
  return !!m?.clientID || agentryApp;
}

/** microsoftScopeWords says what a sign-in asks Microsoft for: reading
 *  alone unless Allow changes is on. */
export function microsoftScopeWords(roster: Pick<app.PersistentRosterEntry, "id" | "on">[]): string {
  const writes = roster.some((e) => e.id === "server:ms365:writes" && e.on);
  return writes
    ? "The sign-in asks Microsoft to let it change things as well as read them, since Allow changes is on."
    : "The sign-in asks Microsoft for reading alone. To let it change things, switch Allow changes on first, then sign in again.";
}

/** fastmailWords is what the Fastmail set-up says it holds: whether a
 *  token is kept, never the token. */
export function fastmailWords(f: Pick<app.PersistentFastmailView, "token"> | null | undefined): string {
  return f?.token
    ? "Your Fastmail token is kept in your system keychain. It can do what the token allows."
    : "No Fastmail token yet.";
}

/** calendarFeedOf is the calendar feed a card is, if any. */
export function calendarFeedOf(e: Pick<app.PersistentRosterEntry, "id" | "kind">, agent: { calendarFeeds?: app.PersistentCalendarFeedView[] }): app.PersistentCalendarFeedView | undefined {
  if (e.kind !== "calendar") return undefined;
  return (agent.calendarFeeds ?? []).find((f) => f.entry === e.id);
}

/** calendarFeedLine is a calendar feed's line on its card: the service its
 *  address is on (else its host), whether it is signed in through a
 *  browser, and when the address was last fetched and read, never the
 *  address. */
export function calendarFeedLine(f: Pick<app.PersistentCalendarFeedView, "host" | "service" | "set" | "signedIn">, locale?: string): string {
  const from = (f.service || f.host) + (f.signedIn ? " · signed in" : "");
  const t = f.set ? new Date(f.set) : null;
  if (!t || Number.isNaN(t.getTime())) return from;
  const at = t.toLocaleString(locale, { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
  return `${from} · checked ${at}`;
}

/** Whether a calendar feed's name is one the CLI takes: 1 to 64 bytes once
 *  trimmed, with no control character. The CLI holds the rest of the rule. */
export function calendarNameOK(name: string): boolean {
  const n = new TextEncoder().encode(name.trim()).length;
  // eslint-disable-next-line no-control-regex
  return n >= 1 && n <= 64 && !/[\u0000-\u001f\u007f]/.test(name);
}

/** nextTurnWords says when a change made on a card reaches the agent: at
 *  its next turn while it runs here or in another client, once it has
 *  started while it starts, and null while it is stopped. A set-up holds a
 *  running agent between turns while it writes the server's sign-in. */
export function nextTurnWords(agent: Pick<app.PersistentAgentView, "state" | "displayName" | "title">, setUp = false): string | null {
  const who = agentCalled(agent, true);
  switch (agent.state) {
    case AGENT_STATES.running:
    case AGENT_STATES.elsewhere:
      return setUp
        ? `${who} is running: it waits between turns while the set-up writes its sign-in, and takes it at its next turn.`
        : `${who} is running: it takes this at its next turn.`;
    case AGENT_STATES.starting:
      return `${who} is starting: this waits until it has started, then reaches it at its next turn.`;
    default:
      return null;
  }
}

/** desktopAppID is the application id a desktop:<id> entry names, null for
 *  any other entry, computer use's and a code agreement's included. */
export function desktopAppID(e: Pick<app.PersistentRosterEntry, "kind" | "id">): string | null {
  if (e.kind !== "desktop" || !e.id.startsWith("desktop:")) return null;
  const id = e.id.slice("desktop:".length);
  return id && id !== "computer" && !id.includes(":") ? id : null;
}
