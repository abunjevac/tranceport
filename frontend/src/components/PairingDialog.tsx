import { useEffect, useState } from 'react';

import { type AppState, api, errText, type OutPair } from '../api';
import { PAIR_STARTED } from './Devices';

interface Props {
  state: AppState;
  onChanged: () => void;
  notify: (msg: string) => void;
}

export function PairingDialog({ state, onChanged, notify }: Props) {
  return (
    <>
      <Receiver state={state} onChanged={onChanged} notify={notify} />
      <Initiator state={state} onChanged={onChanged} notify={notify} />
    </>
  );
}

function Receiver({ state, onChanged, notify }: Props) {
  const { pairing, self } = state;
  const [left, setLeft] = useState(0);

  useEffect(() => {
    const tick = () => setLeft(Math.max(0, Math.round((new Date(pairing.expiresAt).getTime() - Date.now()) / 1000)));

    tick();

    const t = setInterval(tick, 1000);

    return () => clearInterval(t);
  }, [pairing.expiresAt]);

  const pending = pairing.incoming.filter((i) => i.status === 'pending' || i.status === 'accepted');

  if (!pairing.windowOpen && pending.length === 0) {
    return null;
  }

  const respond = async (id: string, accept: boolean) => {
    try {
      await api.RespondPairing(id, accept);
      onChanged();
    } catch (e) {
      notify(errText(e));
    }
  };

  return (
    <section className="card pairing">
      <h2>Pairing requests</h2>
      {pairing.windowOpen && (
        <p>
          Pairing is open for {left}s ({pairing.attemptsLeft} attempts left). It closes after one successful pairing.
        </p>
      )}
      <p className="muted small">This device’s fingerprint:</p>
      <code className="fp">{self.fingerprint}</code>
      {pending.map((i) => (
        <div key={i.sessionId} className="request">
          <p>
            <strong>{i.name}</strong> wants to pair. Its fingerprint must match the “This device” fingerprint on its screen:
          </p>
          <code className="fp">{formatFp(i.fingerprint)}</code>
          {i.status === 'pending' ? (
            <div className="row">
              <button type="button" onClick={() => respond(i.sessionId, true)}>
                Fingerprints match — accept
              </button>
              <button type="button" className="danger" onClick={() => respond(i.sessionId, false)}>
                Reject
              </button>
            </div>
          ) : (
            <p className="muted">Accepted. Waiting for the other device to confirm…</p>
          )}
        </div>
      ))}
    </section>
  );
}

function formatFp(id: string): string {
  return id
    .toUpperCase()
    .replace(/(.{4})/g, '$1 ')
    .trim();
}

function Initiator({ state, onChanged, notify }: Props) {
  const [op, setOp] = useState<OutPair | null>(null);
  const [status, setStatus] = useState('pending');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const h = (e: Event) => {
      setOp((e as CustomEvent<OutPair>).detail);
      setStatus('pending');
    };

    window.addEventListener(PAIR_STARTED, h);

    return () => window.removeEventListener(PAIR_STARTED, h);
  }, []);

  useEffect(() => {
    if (!op || status === 'done' || status === 'rejected') {
      return;
    }

    const t = setInterval(async () => {
      try {
        setStatus(await api.PairStatus(op.sessionId));
      } catch {
        setStatus('expired');
      }
    }, 1000);

    return () => clearInterval(t);
  }, [op, status]);

  if (!op) {
    return null;
  }

  const close = () => {
    api.PairCancel(op.sessionId);
    setOp(null);
  };

  const confirm = async () => {
    setBusy(true);

    try {
      await api.PairConfirm(op.sessionId);
      notify(`Paired with ${op.peerName}`);
      setOp(null);
      onChanged();
    } catch (e) {
      notify(errText(e));
    }

    setBusy(false);
  };

  return (
    <section className="card pairing">
      <h2>Pair with {op.peerName}</h2>
      <p>Both screens must show these two fingerprints, swapped. If any block differs, cancel: someone may be intercepting.</p>
      <p className="muted small">This device</p>
      <code className="fp">{state.self.fingerprint}</code>
      <p className="muted small">
        {op.peerName} (reached at {op.addr})
      </p>
      <code className="fp">{formatFp(op.fingerprint)}</code>
      {status === 'pending' && <p className="muted">Waiting for {op.peerName} to accept…</p>}
      {status === 'rejected' && <p className="error-text">{op.peerName} rejected the request.</p>}
      {status === 'expired' && <p className="error-text">The pairing request expired.</p>}
      <div className="row">
        <button type="button" disabled={status !== 'accepted' || busy} onClick={confirm}>
          Fingerprints match — pair
        </button>
        <button type="button" onClick={close}>
          Cancel
        </button>
      </div>
    </section>
  );
}
