// A persistent agent's Messengers: the messaging accounts the person talks
// to the agent from. Each is a card with its on/off switch (turned on in
// Go's native dialog, as any widening), its account, whether the person's
// own account is paired, its connection and what the runner policy refuses;
// its menu holds Pair, Send a test message and Remove. Signal is linked, not
// given a credential: its Add panel is the QR code of pages/SignalLink.tsx.
// Teams, Google Chat, SMS and Google Chat over Pub/Sub are set up from a
// file chosen in the native picker (pages/FileMessenger.tsx); the code of the
// first three is made by the person's relay and shown as it came. The Add card asks for
// a kind's credential in password fields: it goes to Go, which asks the
// service about it and keeps it in the system keychain, and the fields are
// emptied; it never comes back to the page and never goes through the chat.
import { useEffect, useState } from "react";
import * as PersistentAPI from "../../bindings/github.com/blaktron/agentry-desktop/internal/app/persistentapi";
import type * as app from "../../bindings/github.com/blaktron/agentry-desktop/internal/app/models";
import { cardIcon } from "../configCards";
import { AddGlyph, ConfigIcon } from "../configGlyphs";
import { addTitle, codeSource, codeWords, emptyDraft, messengerForm, messengerFormOK, pairingLine, removeWords, type MessengerDraft } from "../messengers";
import { Button, Field, Input, Notice, OptionsMenu } from "../ui";
import type { Act } from "./ConfigCards";
import { FileMessenger } from "./FileMessenger";
import { SignalLink } from "./SignalLink";

export function MessengersCard({ agent, busy, act, onError, manage }: {
  agent: app.PersistentAgentView;
  busy: boolean;
  act: Act;
  onError: (e: string | null) => void;
  /** manage draws the Add card and each card's menu: the Configuration. The
   *  agent's page only switches and shows. */
  manage: boolean;
}) {
  const m = agent.messengers;
  const [adding, setAdding] = useState(false);
  const [note, setNote] = useState("");
  if (!m || (!manage && m.messengers.length === 0)) return null;
  const entry = (id: string) => agent.roster.find((e) => e.id === id);
  return (
    <section className="config-grid-section" aria-label="Messengers" data-messengers>
      <h3>Messengers</h3>
      <div className="config-grid">
        {m.messengers.map((x) => (
          <MessengerItem key={x.kind} agent={agent} m={x} line={entry(x.entry)?.line ?? ""} busy={busy} act={act} onError={onError} onNote={setNote} manage={manage} />
        ))}
        {manage && (
          <button type="button" className={`config-card config-card-add${adding ? " open" : ""}`} disabled={busy} aria-expanded={adding} onClick={() => setAdding(!adding)}>
            <AddGlyph />
            <span className="config-card-text">
              <span className="config-card-name">Add a messenger</span>
              <span className="config-card-line">Talk to {agent.displayName || agent.title} from Telegram, Discord, Slack, Matrix, Signal, Teams, Google Chat or SMS</span>
            </span>
          </button>
        )}
      </div>
      {note && <p className="small" role="status" data-messenger-note>{note}</p>}
      {manage && adding && (
        <div className="config-add-panel">
          <AddMessenger agent={agent} kinds={m.kinds} busy={busy} act={act} onDone={() => setAdding(false)} />
        </div>
      )}
    </section>
  );
}

function MessengerItem({ agent, m, line, busy, act, onError, onNote, manage }: {
  agent: app.PersistentAgentView; m: app.PersistentMessengerView; line: string; busy: boolean; act: Act; onError: (e: string | null) => void; onNote: (note: string) => void; manage: boolean;
}) {
  const [pairing, setPairing] = useState<app.PersistentPairingView | null>(null);
  const [removing, setRemoving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState("");
  const now = useNow(!!pairing || m.pairing);
  const name = `${m.title}: ${m.account}`;
  const flip = (on: boolean) => act(() => PersistentAPI.Configure(agent.name, { switch: { id: m.entry, on } } as app.PersistentChange));
  const pair = async () => {
    onError(null);
    setResult("");
    try {
      setPairing(await PersistentAPI.PairMessenger(agent.name, m.kind));
    } catch (e) {
      // Said on the card too: the page's error line is far above it.
      setResult(String(e).replace(/^Error:\s*/, ""));
      onError(String(e));
    }
  };
  const test = async () => {
    onError(null);
    setResult("");
    setTesting(true);
    try {
      setResult(await PersistentAPI.TestMessenger(agent.name, m.kind));
    } catch (e) {
      onError(String(e));
    } finally {
      setTesting(false);
    }
  };
  const remove = async () => {
    onNote("");
    // The relay's refusal to be told is not a failure of the removal: its
    // words are kept on the card.
    await act(async () => {
      const v = await PersistentAPI.RemoveMessenger(agent.name, m.kind);
      onNote(v.messengers?.note ?? "");
      return v;
    }, `${m.title} removed`);
    setRemoving(false);
  };
  const left = pairing ? codeWords(pairing.until, now) : null;
  const items = [
    { key: "pair", label: m.paired ? "Pair another account" : "Pair your account", onSelect: () => void pair(), disabled: busy || !m.on },
    { key: "test", label: m.relay ? "Check the relay" : "Send a test message", onSelect: () => void test(), disabled: busy || testing },
    { key: "remove", label: "Remove", onSelect: () => setRemoving(true), disabled: busy },
  ];
  return (
    <div className={`config-card tone-${m.tone}${m.on ? " on" : " off"}`} data-messenger={m.kind}>
      <button type="button" className="config-card-main" role="switch" aria-checked={m.on} aria-label={`${name}: ${m.state}`} disabled={busy || !!m.refused} onClick={() => void flip(!m.on)}>
        <ConfigIcon icon={cardIcon({ id: m.entry, kind: "messenger", name })} />
        <span className="config-card-text">
          <span className="config-card-name">{name}</span>
          <span className="config-card-line">{line}</span>
          <span className="config-card-state">{m.state}</span>
        </span>
      </button>
      {manage && (
        <div className="config-card-menu">
          <OptionsMenu label="⋯" ariaLabel={`${name}: options`} items={items} />
        </div>
      )}
      {m.refused && <p className="small" role="status">{m.refused}</p>}
      {manage && m.on && !m.paired && !pairing && (
        <div className="config-card-failed">
          <span className="small">{pairingLine(m, now)}{m.relay && agent.state !== "running" ? `. Start ${agent.displayName || `the ${agent.title}`} first: your relay gives a code only while the agent runs.` : ""}</span>
          <Button variant="ghost" className="small" disabled={busy} onClick={() => void pair()}>Show a code</Button>
        </div>
      )}
      {pairing && (
        <div className="config-card-confirm small" data-pairing-code>
          <p>{pairing.hint}:</p>
          <p className="mono" style={{ fontSize: "1.4em", letterSpacing: "0.1em" }} aria-label={`The code is ${pairing.code.split("").join(" ")}`}>{pairing.code}</p>
          {codeSource(m) && <p className="muted">{codeSource(m)}</p>}
          <p className="muted" role="status">{left ? `It works for ${left}. Only the account that sends it reaches the agent; the agent must be running to take it.` : "It has ended. Show a new one."}</p>
          <div className="row" style={{ justifyContent: "flex-end" }}>
            {!left && <Button disabled={busy} onClick={() => void pair()}>Show a new code</Button>}
            <Button variant="ghost" onClick={() => setPairing(null)}>Done</Button>
          </div>
        </div>
      )}
      {result && <p className="small" role="status">{result}</p>}
      {removing && (
        <div className="config-card-confirm small">
          <p>{removeWords(m, m.title === "Telegram" || m.title === "Discord" ? "bot" : "account")}</p>
          <div className="row" style={{ justifyContent: "flex-end" }}>
            <Button onClick={() => setRemoving(false)} disabled={busy}>Cancel</Button>
            <Button variant="danger" disabled={busy} onClick={() => void remove()}>Remove</Button>
          </div>
        </div>
      )}
    </div>
  );
}

/** The time, ticking each 15 seconds while a code is shown. */
function useNow(live: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!live) return undefined;
    const t = setInterval(() => setNow(Date.now()), 15_000);
    return () => clearInterval(t);
  }, [live]);
  return now;
}

function AddMessenger({ agent, kinds, busy, act, onDone }: {
  agent: app.PersistentAgentView; kinds: app.PersistentMessengerKindView[]; busy: boolean; act: Act; onDone: () => void;
}) {
  const [draft, setDraft] = useState<MessengerDraft | null>(null);
  const [manifest, setManifest] = useState("");
  const kind = kinds.find((k) => k.kind === draft?.kind);
  if (!draft || !kind) {
    return (
      <div className="persistent-server-form">
        <p className="small">Choose a messenger. WhatsApp comes later.</p>
        <div className="row gap" role="group" aria-label="Messenger kinds">
          {kinds.map((k) => (
            <Button key={k.kind} onClick={() => setDraft(emptyDraft(k.kind))}>{addTitle(k)}</Button>
          ))}
        </div>
      </div>
    );
  }
  if (kind.fields === "relay" || kind.fields === "pubsub") {
    return <FileMessenger agent={agent} kind={kind} busy={busy} act={act} onDone={onDone} onBack={() => setDraft(null)} />;
  }
  if (kind.fields === "link") {
    return <SignalLink agent={agent} kind={kind} busy={busy} act={act} onDone={onDone} onBack={() => setDraft(null)} />;
  }
  const set = (p: Partial<MessengerDraft>) => setDraft({ ...draft, ...p });
  const ok = messengerFormOK(kind.fields, draft);
  const keep = () => {
    const form = messengerForm(kind.fields, draft);
    // The secrets leave the page's state as they go to Go.
    setDraft({ ...draft, token: "", appToken: "", botToken: "", password: "" });
    void act(() => PersistentAPI.AddMessenger(agent.name, form), `${kind.title}`).then((done) => done && onDone());
  };
  return (
    <div className="persistent-server-form" data-add-messenger={kind.kind}>
      <ol className="small">
        {kind.steps.map((s) => <li key={s}>{s}</li>)}
      </ol>
      <p className="small muted">{kind.note} Only the account you pair reaches the agent, in direct messages. Anything it asks your agreement to waits for you in Agentry.</p>
      {kind.kind === "slack" && (
        <div>
          <Button variant="ghost" className="small" onClick={() => void PersistentAPI.MessengerManifest(agent.displayName || agent.title).then(setManifest)}>Show the app manifest</Button>
          {manifest && <pre className="mono small" tabIndex={0} aria-label="Slack app manifest" style={{ maxHeight: 200, overflow: "auto" }}>{manifest}</pre>}
        </div>
      )}
      {kind.fields === "token" && (
        <Field label={`${kind.title} ${kind.account}'s token`} hint="Kept in your system keychain, never shown again. Never paste it into the chat.">
          <Input type="password" value={draft.token} autoComplete="off" spellCheck={false} onChange={(e) => set({ token: e.target.value })} />
        </Field>
      )}
      {kind.fields === "slack" && (
        <>
          <Field label="App-level token (xapp-)" hint="Basic Information, with connections:write.">
            <Input type="password" value={draft.appToken} autoComplete="off" spellCheck={false} onChange={(e) => set({ appToken: e.target.value })} />
          </Field>
          <Field label="Bot token (xoxb-)" hint="OAuth & Permissions. Both are kept in your system keychain, never shown again.">
            <Input type="password" value={draft.botToken} autoComplete="off" spellCheck={false} onChange={(e) => set({ botToken: e.target.value })} />
          </Field>
        </>
      )}
      {kind.fields === "matrix" && (
        <>
          <Field label="Homeserver" hint="Its https:// address, on a public address, such as https://matrix.example.org.">
            <Input value={draft.homeserver} autoComplete="off" spellCheck={false} onChange={(e) => set({ homeserver: e.target.value })} />
          </Field>
          <label className="check-row">
            <input type="checkbox" checked={draft.signIn} onChange={(e) => set({ signIn: e.target.checked })} />
            <span className="small">Sign in with the account&apos;s password (Agentry keeps the session&apos;s access token, never the password)</span>
          </label>
          {draft.signIn ? (
            <>
              <Field label="User id" hint="Such as @agent:example.org.">
                <Input value={draft.user} autoComplete="off" spellCheck={false} onChange={(e) => set({ user: e.target.value })} />
              </Field>
              <Field label="Password">
                <Input type="password" value={draft.password} autoComplete="off" onChange={(e) => set({ password: e.target.value })} />
              </Field>
            </>
          ) : (
            <Field label="Access token" hint="Kept in your system keychain, never shown again.">
              <Input type="password" value={draft.token} autoComplete="off" spellCheck={false} onChange={(e) => set({ token: e.target.value })} />
            </Field>
          )}
        </>
      )}
      <Notice tone="info">Adding it asks you to agree, in a dialog, to what {kind.title} carries.</Notice>
      <div className="row gap">
        <Button variant="primary" disabled={busy || !ok} onClick={keep}>{kind.added ? "Replace the credential" : `Add ${kind.title}`}</Button>
        <Button variant="ghost" onClick={() => setDraft(null)}>Back</Button>
        <Button variant="ghost" onClick={onDone}>Close</Button>
      </div>
    </div>
  );
}
