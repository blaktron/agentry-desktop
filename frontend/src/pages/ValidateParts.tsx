// What a validation says besides its findings, the same on the Validate page
// and on the Build tab's card: the scaffold lines the package still ships, and
// which of the registry's stages ran on this computer. The stage names, the
// markers and their advice are the CLI's own (`agentry validate`), so the app
// and a terminal say the same thing of the same folder.
import * as validate from "../../bindings/github.com/blaktron/agentry-desktop/internal/validate/models";
import { RevealText } from "../reveal";

/** The scaffold lines to replace before publishing; nothing when there are none. */
export function UnfinishedLines({ lines }: { lines?: validate.Result["unfinished"] }) {
  const list = lines ?? [];
  if (list.length === 0) return null;
  return (
    <div className="validate-unfinished">
      <h3 style={{ marginTop: 0 }}>{list.length} scaffold line{list.length === 1 ? "" : "s"} to replace before publishing</h3>
      {list.map((u, i) => (
        <div key={i} className="finding">
          <div className="row">
            <span className="mono selectable"><RevealText text={u.file} />{u.line ? `:${u.line}` : ""}</span>
            <strong>{u.marker}</strong>
          </div>
          <div className="selectable">{u.message}</div>
        </div>
      ))}
    </div>
  );
}

/** The stages this check ran and the ones only the registry runs: a verdict
    here is a verdict on the first list alone. */
export function ValidateStages({ stages }: { stages?: validate.Result["stages"] }) {
  const ran = stages?.ran ?? [];
  if (ran.length === 0) return null;
  return (
    <div className="validate-stages small">
      <p>Ran here:</p>
      <ul>{ran.map((s) => <li key={s}>{s}</li>)}</ul>
      <p>Not run here:</p>
      <ul>{(stages?.notRun ?? []).map((s) => <li key={s}>{s}</li>)}</ul>
      <p className="muted">The registry runs every stage when the version is submitted, and its verdict decides.</p>
    </div>
  );
}
