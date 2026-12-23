// Setting up a messenger from a file: Teams, Google Chat and SMS through the
// person's own relay take the pairing document the relay made; Google Chat
// over Pub/Sub takes a service account's key file and the subscription's name.
// The file is chosen in the native picker and read by Go, which keeps it in the
// system keychain: its text never reaches this page, which holds only the
// subscription's name (no secret).
import { useId, useState } from "react";
import * as PersistentAPI from "../../bindings/github.com/blaktron/agentry-desktop/internal/app/persistentapi";
import type * as app from "../../bindings/github.com/blaktron/agentry-desktop/internal/app/models";
import { BrowserOpenURL } from "../host";
import { subscriptionOK } from "../messengers";
import { Button, Field, Input, Notice } from "../ui";
import type { Act } from "./ConfigCards";

export function FileMessenger({ agent, kind, busy, act, onDone, onBack }: {
  agent: app.PersistentAgentView;
  kind: app.PersistentMessengerKindView;
  busy: boolean;
  act: Act;
  onDone: () => void;
  onBack: () => void;
}) {
  const [subscription, setSubscription] = useState("");
  // The refusal is said here too, beside the button: the page's own error line
  // is at the top of a long Configuration, out of sight from this form.
  const [refused, setRefused] = useState("");
  const subId = useId();
  const pubsub = kind.fields === "pubsub";
  const typed = subscription.trim();
  const ready = !pubsub || subscriptionOK(subscription);
  const choose = () => {
    setRefused("");
    void act(async () => {
      try {
        return await (pubsub ? PersistentAPI.AddPubSubMessenger(agent.name, typed) : PersistentAPI.AddRelayMessenger(agent.name, kind.kind));
      } catch (e) {
        setRefused(String(e).replace(/^Error:\s*/, ""));
        throw e;
      }
    }, kind.title).then((done) => done && onDone());
  };
  return (
    <div className="persistent-server-form" data-add-messenger={kind.kind}>
      <ol className="small">
        {kind.steps.map((s) => <li key={s}>{s}</li>)}
      </ol>
      {kind.docs && (
        <p className="small">
          <button type="button" className="link" onClick={() => BrowserOpenURL(kind.docs ?? "")}>How to set this up, in the docs</button>
        </p>
      )}
      <p className="small muted">{kind.note} Only the account you pair reaches the agent. Anything it asks your agreement to waits for you in Agentry.</p>
      {pubsub && (
        <Field label="Subscription" hint="Its full name, such as projects/my-project/subscriptions/chat-events." htmlFor={subId}>
          <Input id={subId} value={subscription} autoComplete="off" spellCheck={false} aria-invalid={typed !== "" && !ready} onChange={(e) => setSubscription(e.target.value)} />
        </Field>
      )}
      <Notice tone="info">
        {pubsub
          ? "Choosing the key file adds the messenger, after you agree, in a dialog, to what Google Chat carries. The file is read on this computer and kept in your system keychain, never shown again."
          : `Choosing the file adds the messenger, after you agree, in a dialog, to what ${kind.title} carries. The file is read on this computer and kept in your system keychain, never shown again.`}
      </Notice>
      {refused && <Notice tone="warn">{refused}</Notice>}
      <div className="row gap">
        <Button variant="primary" disabled={busy || !ready} onClick={choose}>
          {pubsub ? "Choose the key file…" : "Choose the pairing document…"}
        </Button>
        <Button variant="ghost" onClick={onBack}>Back</Button>
        <Button variant="ghost" onClick={onDone}>Close</Button>
      </div>
    </div>
  );
}
