// Why a run that failed stopped, as a sentence: the receipt's reason, a code
// from the CLI's closed list with the release's own declared names and, for
// some codes, a detail. A name is drawn as an identifier and never read as
// prose, since a command may be any word the release declared, so a sentence
// here sets each one in backticks and ReasonText (reasonText.tsx) draws those
// as code; Go keeps only names in their code's own grammar, which holds no
// backtick. A code or a detail without a sentence here has none, and the page
// says the exit class alone, as it does for a run that names no reason. Pure,
// so node's own test runner holds it without a browser.

/** The receipt's reason, as Go hands it over (receipt.Reason). */
export type RunReason = { code: string; names?: string[] | null; detail?: string };

/** Where a run on this computer ran, as a sentence names it. A run elsewhere
 *  is "In Agentry" or "on <runhost>". */
export const HERE = "on this computer";

const NOT_STARTED = "so the run did not start";

const quoted = (n: string) => `\`${n}\``;

const list = (items: string[]) => (items.length < 2 ? items.join("") : `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`);

/** The declared servers a reason names, as the start of a sentence. */
function servers(names: string[]): string {
  if (names.length === 0) return "An MCP server this QuickAgent declares";
  return `${list(names.map(quoted))}, ${names.length === 1 ? "an MCP server" : "MCP servers"} this QuickAgent declares,`;
}

const INSTALL: Record<string, string> = {
  "pin-changed": "its package registry now serves another build of the pinned version than the one installed before",
  "store-changed": "its installed files were changed after they were installed",
  image: "the image it runs in could not be found or fetched",
  "install-proxy": "the install's own way to the package registry did not start",
  builder: "its install ran and failed",
  "runtime-check": "the runtime versions it asks for could not be checked",
  record: "its installed files could not be recorded",
};

// The site's sentences for a refused input, naming the question an input
// source answered where the reason names it.
const INPUT: Record<string, (source: string) => string> = {
  malware: () => `The malware check found malware in an input, ${NOT_STARTED}.`,
  "ai-review": () => `AI Review flagged an input, ${NOT_STARTED}.`,
  "not-reviewed": () => `AI Review could not read every input, ${NOT_STARTED}.`,
  "name-clash": () => `Two inputs had the same name, ${NOT_STARTED}.`,
  unreadable: () => `An input could not be read, ${NOT_STARTED}.`,
  "source-cap": (s) => `${s} was past its size cap, ${NOT_STARTED}.`,
  "source-fetch": (s) => `${s} could not be fetched, ${NOT_STARTED}.`,
};

const DECODE: Record<string, string> = {
  image: `The image that reads a run's inputs could not be made ready, ${NOT_STARTED}. That says nothing against the inputs.`,
  run: `The step that reads a run's inputs failed, ${NOT_STARTED}. That says nothing against the inputs.`,
};

const RUNNER_BLOCKED: Record<string, string> = {
  "tools-unrecorded": "The runner's tools could not write this run's output folder, so the QuickAgent read no input and wrote no report.",
  "inputs-unread": "The runner's tools could not read this run's inputs, so the QuickAgent could not do its task.",
  "report-unwritten": "The runner's tools could not write this run's report, so the QuickAgent could not finish its task.",
};

const ORG_POLICY: Record<string, string> = {
  "client-disabled": "Your organization's policy at the model's vendor does not let your account use the client this run signs in with.",
  "managed-approval": "Your organization's managed settings at the model's vendor ask a person to approve each tool call, which a run does not do.",
};

// What a provider named when it refused a reply (model-refused's details).
const REFUSED_FOR: Record<string, string> = {
  cyber: "computer security",
  bio: "biology",
  "frontier-llm": "building frontier models",
  "reasoning-extraction": "asking for its hidden reasoning",
  "general-harms": "harm in general",
  harassment: "harassment",
  "hate-speech": "hate speech",
  "sexually-explicit": "sexually explicit content",
  "dangerous-content": "dangerous content",
  jailbreak: "an attempt to get round its rules",
  "civic-integrity": "civic integrity",
  "prohibited-content": "prohibited content",
  "personal-data": "personal data",
  recitation: "repeating published text",
  blocklist: "a word on a blocklist",
  language: "the reply's language",
  "image-safety": "what an image shows",
  "image-prohibited-content": "a prohibited image",
  "image-recitation": "repeating a published image",
  other: "an area of its policy this app has no name for",
};

const HOST: Record<string, string> = {
  "host-address": "had an address a run may not reach, or none that could be found",
  "host-key-unknown": "showed a host key nobody has accepted yet",
  "host-key-changed": "showed a different host key than the one on file",
  "host-auth": "did not accept the sign-in",
  "host-credential": "had no sign-in given, or one that could not be used",
  "host-unreachable": "did not answer",
  hosted: "was not reached, since a run In Agentry never reaches a host you name",
};

const DESKTOP: Record<string, string> = {
  "desktop-unavailable": "no Agentry Desktop answered on this computer",
  "desktop-not-installed": "it is not installed, or did not answer",
  "desktop-stopped": "you stopped its use of your computer",
  "desktop-paused": "its use of your computer was paused",
  "desktop-declined": "you declined what it asked to do",
  "desktop-unreachable": "the computer it was using left the run",
  hosted: "a run In Agentry never reaches your computer",
  "outside-window": "it aimed outside the windows it was given, or none of them was in front",
  "desktop-not-granted": "your computer's own system has not granted what that needs",
};

/** An application a reason names: its id, or in words where the id stands
 *  for the person's own choice or their whole computer. */
function application(id: string): string {
  if (id === "chosen") return "the application you chose";
  if (id === "computer") return "your screen, mouse and keyboard";
  return quoted(id);
}

/** Why the run stopped, in a sentence, its names in backticks; null when
 *  there is no reason, or none this app has a sentence for. where is the
 *  run's place, as HERE. */
export function reasonLine(r: RunReason | null | undefined, where: string = HERE): string | null {
  if (!r) return null;
  const names = r.names ?? [];
  const detail = r.detail ?? "";
  const said = (table: Record<string, string>, say: (s: string) => string) => (Object.hasOwn(table, detail) ? say(table[detail]) : null);
  switch (r.code) {
    case "exec-not-provided":
      return `This QuickAgent needs ${names.length ? list(names.map(quoted)) : "a command"}, which runs ${where} do not provide.`;
    case "mcp-vulnerable":
      return `The registry's advisories refuse ${names.length ? list(names.map(quoted)) : "an MCP server"}, which this QuickAgent declares, ${NOT_STARTED}.`;
    case "mcp-not-resolved":
      return `${servers(names)} was not found at its pinned version, or its package registry could not be read, ${NOT_STARTED}.`;
    case "mcp-runtime-excluded":
      return `${servers(names)} does not run on the runtime version runs ${where} use, ${NOT_STARTED}.`;
    case "mcp-install-failed":
      return said(INSTALL, (s) => `${servers(names)} could not be installed: ${s}.`);
    case "mcp-start-failed":
      return `${servers(names)} could not be started.`;
    case "secret-missing":
      return `This QuickAgent needs ${names.length ? list(names.map(quoted)) : "a key"}, and the run was given no value for ${names.length > 1 ? "them" : "it"}.`;
    case "input-refused":
      return Object.hasOwn(INPUT, detail) ? INPUT[detail](names.length ? `The input source for ${list(names.map(quoted))}` : "An input source") : null;
    case "inputs-not-decoded":
      return said(DECODE, (s) => s);
    case "agent-blocked":
      return "The QuickAgent could not do the task with what this run had.";
    case "runner-blocked":
      return said(RUNNER_BLOCKED, (s) => s);
    case "signin-missing":
      return "This run's model is paid for by a model sign-in, and it was given none it could use.";
    case "plan-limit":
      return "Your plan with the model's vendor is at its usage limit.";
    case "org-policy":
      return said(ORG_POLICY, (s) => s);
    case "out-of-credits":
      return "The account that pays for the model has no credits left with its provider.";
    case "answer-in-reasoning":
      return "The model ended on its reasoning and gave no final answer, so there is no result.";
    case "tool-call-as-text":
      return "The model wrote its last tool call as text, which its provider did not take as a call, so the run ended without an answer.";
    case "answer-cut":
      return "The model's last answer stopped at its output limit, so it is not complete.";
    case "model-refused":
      return `The model declined to answer, or its provider withheld the reply${said(REFUSED_FOR, (s) => `, naming ${s}`) ?? ""}.`;
    case "host-refused":
      return said(HOST, (s) => `${names.length ? `The host given for ${list(names.map(quoted))}` : "A host this run was given"} ${s}.`);
    case "desktop-refused":
      return said(DESKTOP, (s) => `The QuickAgent could not use ${names.length ? list(names.map(application)) : "an application on your computer"}: ${s}.`);
    default:
      return null;
  }
}
