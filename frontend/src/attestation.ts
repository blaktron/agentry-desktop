// What a verified signature says of its key, in the CLI's words
// (trust.AttestationResult.RetiredNote).
import type * as trust from "../bindings/github.com/blaktron/agentry-cli/pkg/trust/models";

type Retired = Pick<trust.AttestationResult, "keyRetired" | "keyRetiredAt">;

/** The one line shown for a signature a retired key made, or null when the
 *  key is still in use. */
export function retiredNote(att: Retired | null | undefined): string | null {
  if (!att?.keyRetired) return null;
  if (!att.keyRetiredAt) return "signed by a retired key (the registry gives no retirement date)";
  return `signed by a retired key (retired ${retiredDate(att.keyRetiredAt)})`;
}

/** The day, in UTC, of an RFC 3339 time; anything else is the registry's
 *  own text, held to printable ASCII and cut short. */
function retiredDate(v: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})T([01]\d|2[0-3]):[0-5]\d:[0-5]\d(\.\d+)?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$/.exec(v);
  // A day the month does not have rolls over in a Date.
  if (m && new Date(`${m[1]}-${m[2]}-${m[3]}T00:00:00Z`).toJSON()?.startsWith(`${m[1]}-${m[2]}-${m[3]}`)) {
    return new Date(v).toISOString().slice(0, 10);
  }
  return v.replace(/[^\x20-\x7e]/g, "").slice(0, 40);
}
