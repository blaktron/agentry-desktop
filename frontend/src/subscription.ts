import type * as app from "../bindings/github.com/blaktron/agentry-desktop/internal/app/models";

// The subscription's words, shared by Settings → Account and its test: pure
// functions of the billing account view, so node's own test runner can check
// them without a browser. The import above is type-only and erased, which is
// what lets node load this file.

// TIER_LABEL is the product's name for each tier: the two a person may hold,
// the two an organization may, and the promo trial's.
const TIER_LABEL: Record<string, string> = {
  standard: "Standard",
  pro: "Pro",
  promo_pro: "Promo Pro",
  business: "Business",
  enterprise: "Enterprise",
};

export const tierLabel = (t: string) => TIER_LABEL[t] ?? t;

export function dayOf(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleDateString("en-GB", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
}

export const creditCount = (n: number) => (n === 1 ? "1 credit" : `${n.toLocaleString("en-US")} credits`);

export const runningPromo = (s: Pick<app.SubscriptionView, "promo">) => (s.promo?.state === "running" ? s.promo : null);

type Credits = Pick<app.SubscriptionView, "balance" | "allowance" | "promo" | "bought" | "earned">;

// keptCredits: how much of a positive balance is bought credits and how much
// is earned ones, the bought counted first; nothing of either at a balance of
// zero or less.
function keptCredits(s: Credits): { bought: number; earned: number } {
  const balance = Math.max(s.balance, 0);
  const bought = Math.min(Math.max(s.bought ?? 0, 0), balance);
  return { bought, earned: Math.min(Math.max(s.earned ?? 0, 0), balance - bought) };
}

// creditsPhrase: what the account has to spend, in the site's words: "40 of
// 50 credits"; during a promo trial the credits are the code's. An account
// that also holds bought or earned credits, which no reset takes away, reads
// each part, "1,634 credits: 384 of this month's 1,000 and 1,250 bought", so
// the month's part is never read against a balance it is only a part of.
// Where what is left over is still more than the month grants, the line drops
// the "of": "2,750 credits, 1,250 of them bought".
export function creditsPhrase(s: Credits): string {
  const promo = runningPromo(s);
  const promoCredits = promo?.credits || null;
  const { bought, earned } = keptCredits(s);
  const kept: [number, string][] = [];
  if (bought > 0) kept.push([bought, "bought"]);
  if (earned > 0) kept.push([earned, "earned"]);
  if (kept.length === 0) {
    return promoCredits !== null ? `${s.balance} of ${promoCredits} promo credits` : `${s.balance} of ${s.allowance} credits`;
  }
  const total = creditCount(s.balance);
  const month = s.balance - bought - earned;
  const grant = promoCredits ?? s.allowance;
  const parts = kept.map(([n, word]) => `${creditNumber(n)} ${word}`);
  if (month > grant) {
    return `${total}, ${creditNumber(kept[0][0])} of them ${kept[0][1]}${parts.slice(1).map((p) => ` and ${p}`).join("")}`;
  }
  parts.unshift(`${creditNumber(month)} of ${promoCredits !== null ? `the ${creditNumber(grant)} promo credits` : `this month's ${creditNumber(grant)}`}`);
  return `${total}: ${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}`;
}

// creditsThisCycle: the credits line for a sentence that goes on about the
// cycle. The form that names the parts has said which is the month's, and
// "this cycle" after it would read as when the others were bought or earned.
export function creditsThisCycle(s: Credits): string {
  const { bought, earned } = keptCredits(s);
  return bought > 0 || earned > 0 ? creditsPhrase(s) : `${creditsPhrase(s)} this cycle`;
}

// changesPhrase: the tier the account moves to at the period's end
// ("Standard from 30 October 2026"), or null when nothing is pending.
export function changesPhrase(s: app.SubscriptionView): string | null {
  return s.pendingTier ? `${tierLabel(s.pendingTier)} from ${dayOf(s.periodEnd)}` : null;
}

// Credit packs: the Top up credits card draws the registry's packs as the
// site's does, and Buy opens the site's card. topUpOffer is the card's
// condition: packs the registry offers this person, never on a member's view.
export function topUpOffer(s: app.SubscriptionView): app.TopUpView | null {
  const t = s.topUp;
  if (!t?.available || s.memberOf || !t.packs?.length) return null;
  return t;
}

// creditNumber: "1,250", the way the card writes a number of credits.
export const creditNumber = (n: number) => n.toLocaleString("en-US");

// bonusOf: the credits a pack brings above its struck base number; 0 for a
// pack sold at its base, which draws no struck number.
export const bonusOf = (p: app.TopUpPack) => Math.max(0, p.credits - p.baseCredits);

// packBonus: "+250 bonus", or null.
export function packBonus(p: app.TopUpPack): string | null {
  const b = bonusOf(p);
  return b > 0 ? `+${creditNumber(b)} bonus` : null;
}

// packLabel is what a screen reader hears for the two numbers: "1,250
// credits: 1,000 credits plus a 250 credit bonus", never two bare numbers.
export function packLabel(p: app.TopUpPack): string {
  const b = bonusOf(p);
  if (b <= 0) return `${creditNumber(p.credits)} credits`;
  return `${creditNumber(p.credits)} credits: ${creditNumber(p.baseCredits)} credits plus a ${creditNumber(b)} credit bonus`;
}

// packPrice: "US$9.99" from 999 USD, in the currency's own minor unit; an
// unknown currency code is printed beside the bare number.
export function packPrice(p: Pick<app.TopUpPack, "amount" | "currency">): string {
  const code = p.currency.toUpperCase();
  try {
    const fmt = new Intl.NumberFormat("en-GB", { style: "currency", currency: code });
    const minor = fmt.resolvedOptions().maximumFractionDigits ?? 2;
    return fmt.format(p.amount / 10 ** minor);
  } catch {
    return `${(p.amount / 100).toFixed(2)} ${code}`;
  }
}

// owedSentence: a suspension for non-payment, in the site's
// words: what is owed, what stops, what still works, how it ends.
export function owedSentence(owed: number): string {
  return `A credit pack's payment failed after some of its credits were spent, so this account owes ${creditCount(owed)}. Until the balance is back at zero, submissions, hosted runs, knowledge builds, drafts and hosted sessions are refused; sign-in, installs and your published QuickAgents work as before. The next credits to arrive pay what is owed first.`;
}
