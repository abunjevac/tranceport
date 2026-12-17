import { useState } from 'react';

import { type AppState, api, errText } from '../api';

interface Props {
  state: AppState;
  selectedId: string | null;
  unread: Record<string, number>;
  onSelect: (id: string) => void;
  onChanged: () => void;
  notify: (msg: string) => void;
}

export function Devices({ state, unread, selectedId, onSelect, onChanged, notify }: Props) {
  const [addrFor, setAddrFor] = useState<string | null>(null);
  const [addr, setAddr] = useState('');

  const run = async (fn: () => Promise<unknown>, ok?: string) => {
    try {
      await fn();

      if (ok) {
        notify(ok);
      }

      onChanged();
    } catch (e) {
      notify(errText(e));
    }
  };

  return (
    <section className="devices">
      <h2>Paired devices</h2>
      {state.peers.length === 0 && <p className="muted">No paired devices yet.</p>}
      <ul>
        {state.peers.map((p, i) => (
          <li key={p.id} className={p.id === selectedId ? 'selected' : ''}>
            <button type="button" className="device" onClick={() => onSelect(p.id)}>
              <span className={p.nearby ? 'dot on' : 'dot'} title={p.nearby ? 'visible on the network' : 'not seen via discovery'} />
              {p.name}
              {unread[p.id] > 0 && <span className="count">{unread[p.id]}</span>}
            </button>
            <div className="row-actions">
              <button
                type="button"
                disabled={i === 0}
                onClick={() => run(() => api.MovePeer(p.id, -1))}
                title="Move up; the first device is the default"
              >
                ↑
              </button>
              <button
                type="button"
                disabled={i === state.peers.length - 1}
                onClick={() => run(() => api.MovePeer(p.id, 1))}
                title="Move down"
              >
                ↓
              </button>
              <button type="button" onClick={() => run(async () => notify(`Reachable at ${await api.Ping(p.id)}`))}>
                Check
              </button>
              <button type="button" onClick={() => setAddrFor(addrFor === p.id ? null : p.id)}>
                Address
              </button>
              <button
                type="button"
                className="danger"
                onClick={() => run(() => api.Forget(p.id), `Forgot ${p.name}`)}
                title="Revoke trust and close connections"
              >
                Forget
              </button>
            </div>
            {addrFor === p.id && (
              <div className="addr-edit">
                <div className="muted small">{(p.addrs ?? []).join(', ') || 'no saved address'}</div>
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    run(() => api.AddPeerAddress(p.id, addr), 'Address added').then(() => setAddr(''));
                  }}
                >
                  <input value={addr} onChange={(e) => setAddr(e.target.value)} placeholder="host, IP or [IPv6]:port" />
                  <button type="submit">Add</button>
                </form>
              </div>
            )}
          </li>
        ))}
      </ul>
      <Pair state={state} run={run} />
    </section>
  );
}

function Pair({ state, run }: { state: AppState; run: (fn: () => Promise<unknown>, ok?: string) => Promise<void> }) {
  const [manual, setManual] = useState('');
  const [busy, setBusy] = useState(false);
  const { windowOpen } = state.pairing;

  const start = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    await run(fn);
    setBusy(false);
  };

  return (
    <>
      <h2>Pair a new device</h2>
      <p className="muted small">
        On the device that should accept, click “Allow pairing”. On the other one, pick it below or type its address.
      </p>
      <button type="button" onClick={() => run(() => (windowOpen ? api.ClosePairing() : api.OpenPairing()))}>
        {windowOpen ? 'Stop allowing pairing' : 'Allow pairing here'}
      </button>
      {state.nearby.length > 0 && <h3>Nearby</h3>}
      <ul>
        {state.nearby.map((n) => (
          <li key={n.id}>
            <span>{n.name}</span>
            <button type="button" disabled={busy} onClick={() => start(() => api.PairNearby(n.id).then(pairStarted))}>
              Pair
            </button>
          </li>
        ))}
      </ul>
      <h3>By address</h3>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          start(() => api.PairManual(manual).then(pairStarted));
        }}
      >
        <input value={manual} onChange={(e) => setManual(e.target.value)} placeholder="hostname or IP[:port]" />
        <button type="submit" disabled={busy || !manual.trim()}>
          Connect
        </button>
      </form>
    </>
  );
}

// the pairing dialog listens for this to pick up the started session
export const PAIR_STARTED = 'tranceport-pair-started';

function pairStarted(op: unknown) {
  window.dispatchEvent(new CustomEvent(PAIR_STARTED, { detail: op }));
}
