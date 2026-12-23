// Setting up Signal from the Messengers card: a link, not a credential. Link
// a device asks Go to start signal-cli, which makes a link; the window draws
// it as a QR code (drawn here, from the modules Go sends: no outside service
// sees it) and as text to copy, and waits for the phone. The link is a secret
// while it is valid, so it lives in this component's state alone, from the
// event that carries it to the link's end, and goes with the component:
// success, failure, timeout, Cancel and closing the panel all clear it, and
// leaving the panel, like closing the window, ends the link in Go.
import { useEffect, useId, useRef, useState } from "react";
import * as PersistentAPI from "../../bindings/github.com/blaktron/agentry-desktop/internal/app/persistentapi";
import type * as app from "../../bindings/github.com/blaktron/agentry-desktop/internal/app/models";
import { ClipboardSetText, EventsOn } from "../host";
import { IDLE, SIGNAL_LINK_EVENT, codeOK, codePath, onLinkEvent, outcomeWords, phaseWords, type LinkView, type SignalLinkEvent } from "../signalLink";
import { Button, Field, Input, Notice, Spinner } from "../ui";
import type { Act } from "./ConfigCards";

export function SignalLink({ agent, kind, busy, act, onDone, onBack }: {
  agent: app.PersistentAgentView;
  kind: app.PersistentMessengerKindView;
  busy: boolean;
  act: Act;
  onDone: () => void;
  onBack: () => void;
}) {
  const [device, setDevice] = useState("Agentry");
  const [view, setView] = useState<LinkView>(IDLE);
  const [ending, setEnding] = useState("");
  const [copied, setCopied] = useState(false);
  const linking = useRef(false);
  const heading = useRef<HTMLParagraphElement>(null);
  const deviceId = useId();

  // The link's state, as Go sends it. Leaving the panel stops listening and
  // ends the link, whatever it was doing.
  useEffect(() => {
    const off = EventsOn(SIGNAL_LINK_EVENT, (ev: SignalLinkEvent) => setView((v) => onLinkEvent(v, ev, agent.name)));
    return () => {
      off();
      if (linking.current) void PersistentAPI.CancelSignalLink().catch(() => undefined);
    };
  }, [agent.name]);

  // The code has appeared: a keyboard or a screen reader goes to it.
  const showing = view.phase === "scan";
  useEffect(() => {
    if (showing) heading.current?.focus();
  }, [showing]);

  const link = async () => {
    setEnding("");
    setCopied(false);
    linking.current = true;
    setView({ phase: "preparing", message: "Getting ready…" });
    let result: app.SignalLinkResult | null = null;
    const ok = await act(async () => {
      result = await PersistentAPI.LinkSignal(agent.name, device);
      return result.agent ?? agent;
    }, "Signal linked").catch(() => false);
    linking.current = false;
    // Whatever the end, the code and its link leave the window.
    setView(IDLE);
    setCopied(false);
    const r = result as app.SignalLinkResult | null;
    if (r) setEnding(outcomeWords(r));
    if (ok && r?.outcome === "linked") onDone();
  };
  const cancel = () => {
    void PersistentAPI.CancelSignalLink().catch(() => undefined);
  };
  const copy = async () => {
    if (view.phase !== "scan") return;
    setCopied(await ClipboardSetText(view.link));
  };

  const running = view.phase !== "idle";
  const said = running ? phaseWords(view) : ending;
  return (
    <div className="persistent-server-form signal-link" data-signal-link>
      <ol className="small">
        {kind.steps.map((s) => <li key={s}>{s}</li>)}
      </ol>
      <p className="small muted">{kind.note} Only the account you pair reaches the agent, in direct messages. Anything it asks your agreement to waits for you in Agentry.</p>
      {!running && (
        <Field label="Device name" hint="What Signal's list of linked devices calls this computer." htmlFor={deviceId}>
          <Input id={deviceId} value={device} maxLength={50} autoComplete="off" spellCheck={false} onChange={(e) => setDevice(e.target.value)} />
        </Field>
      )}
      {running && view.phase !== "scan" && <Spinner label={phaseWords(view)} />}
      {view.phase === "scan" && (
        <div className="signal-link-code" data-signal-code>
          <p ref={heading} tabIndex={-1} className="small"><strong>Scan this code with the agent&apos;s phone</strong></p>
          <p className="small muted">{phaseWords(view)}</p>
          {codeOK(view.code) ? <Code rows={view.code} /> : <p className="small" role="status">{view.message || "The code could not be drawn: open the link on the phone."}</p>}
          <Field label="The same link, as text" hint="Open it on the phone signed in to the agent's account, or copy it there. Anyone who opens it while it is valid connects this agent to their own Signal account: keep it to yourself.">
            <textarea className="mono small" readOnly rows={3} value={view.link} spellCheck={false} onFocus={(e) => e.currentTarget.select()} />
          </Field>
          <div className="row gap">
            <Button onClick={() => void copy()}>Copy link</Button>
            <Button variant="danger" onClick={cancel}>Cancel the link</Button>
          </div>
          {copied && <p className="small" role="status">The link is copied. It stops working in five minutes or once the phone has used it.</p>}
        </div>
      )}
      {running && view.phase !== "scan" && (
        <div className="row gap">
          <Button variant="danger" onClick={cancel}>Cancel the link</Button>
        </div>
      )}
      {!running && ending && <Notice tone={ending.startsWith("Linked") ? "ok" : "info"}>{ending}</Notice>}
      {/* What the screen reader hears as the link moves; the code and its link never go here. */}
      <p className="sr-only" role="status" data-signal-said>{said}</p>
      {!running && (
        <>
          <Notice tone="info">Linking asks you to agree, in a dialog, to what {kind.title} carries.</Notice>
          <div className="row gap">
            <Button variant="primary" disabled={busy} onClick={() => void link()}>{kind.added ? "Link a device again" : "Link a device"}</Button>
            <Button variant="ghost" onClick={onBack}>Back</Button>
            <Button variant="ghost" onClick={onDone}>Close</Button>
          </div>
        </>
      )}
    </div>
  );
}

/** The code, drawn in black on white whatever the theme, since a camera reads
 *  it so: the modules are an SVG path, the picture's text alternative says
 *  what it is and where the same link is as text. */
function Code({ rows }: { rows: string[] }) {
  const { d, size } = codePath(rows);
  return (
    <svg className="signal-code" viewBox={`0 0 ${size} ${size}`} role="img" aria-label="QR code that links Signal to this agent. The same link is in the text box below it." shapeRendering="crispEdges" width={240} height={240}>
      <rect width={size} height={size} fill="#fff" />
      <path d={d} fill="#000" />
    </svg>
  );
}
