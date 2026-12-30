// A reason's sentence (runReason.ts): the names between backticks drawn as
// code, the rest as text.
import { RevealText } from "./reveal";

export function ReasonText({ text }: { text: string }) {
  return <>{text.split("`").map((part, i) => (i % 2 ? <code key={i} className="mono"><RevealText text={part} /></code> : part))}</>;
}
