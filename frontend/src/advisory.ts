import { REMOTE_CHECK } from "./remoteServers";

// An advisory on a declared MCP server, in words: its own severity and
// CVSS score, and the registry gate's rating where it differs, which is
// what a run weighs. A High advisory the gate rates medium reads as both,
// never as "high" alone on a server that runs.

export type AdvisoryLike = { severity: string; rating?: string; cvssScore?: number | null };

export function advisoryWords(a: AdvisoryLike): string {
  let w = a.severity || "unrated";
  if (typeof a.cvssScore === "number") w += ` (CVSS ${a.cvssScore.toFixed(1)})`;
  if (a.rating && a.rating !== a.severity) w += `, which the gate rates ${a.rating}`;
  return w;
}

/** What the registry holds of one declared server version (mcpvuln.Status,
 *  and the review's record of it, which names no advisory). */
export type ServerCheckLike = {
  status: string;
  advisories?: (AdvisoryLike & { id: string })[] | null;
  checkedAt?: string;
  error?: string;
  refuses?: boolean;
};

const advisoryCount = (n: number) => `${n} known ${n === 1 ? "advisory" : "advisories"}`;

/** The registry's check of one server version, in the site's words. The status
 *  "safe" is never shown as a word: it means no known advisories at a date.
 *  "not_affected" is the word a later registry sends for the same thing, and a
 *  status not known here is never read as either.
 *  listed is for a page that draws the advisories itself. The text can carry
 *  a registry's own error, so it is drawn with RevealText. */
export function serverCheck(c: ServerCheckLike, listed = false): { tone: "muted" | "high"; text: string } {
  const at = c.checkedAt ? new Date(c.checkedAt) : null;
  const when = at && !Number.isNaN(at.getTime()) ? ` as of ${at.toISOString().slice(0, 16).replace("T", " ")} UTC` : "";
  const why = c.error ? ` (${c.error})` : "";
  const advs = c.advisories ?? [];
  const names = advs.map((a) => `${a.id} ${advisoryWords(a)}`).join(", ");
  switch (c.status) {
    case "vulnerable":
      if (advs.length === 0) return { tone: c.refuses ? "high" : "muted", text: `Known advisories${when}.` };
      if (listed) return { tone: c.refuses ? "high" : "muted", text: `${advisoryCount(advs.length)}${when}.` };
      // Weighed at the gate's rating: a run refuses only an advisory the
      // gate rates high or critical, so only that is "high".
      return {
        tone: c.refuses ? "high" : "muted",
        text: `${advisoryCount(advs.length)}: ${names}.${c.refuses ? " A run of a release that declares it is refused, except in Unsafe Mode with your consent." : ""}`,
      };
    case "not_affected":
    case "safe":
      return { tone: "muted", text: `No known advisories${when}.` };
    case "error":
      return advs.length === 0
        ? { tone: "muted", text: `The registry's last check of this version failed${why}; it tries again on its next sweep.` }
        : {
          tone: c.refuses ? "high" : "muted",
          text: `The registry's last check of this version failed${why}; it last knew ${advs.length} ${advs.length === 1 ? "advisory" : "advisories"}${listed ? "" : `: ${names}`}. It tries again on its next sweep.`,
        };
    case "unknown":
      return { tone: "muted", text: "No check on record yet. The registry checks this version once a submission declares it." };
    case "unreachable":
      return { tone: "muted", text: `The registry did not answer${why}.` };
    case "remote":
      return { tone: "muted", text: REMOTE_CHECK };
    default:
      return { tone: "muted", text: "The registry gave an answer this version of Agentry Desktop does not know." };
  }
}
