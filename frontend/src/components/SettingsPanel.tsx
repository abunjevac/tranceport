import { useState } from 'react';

import { type AppState, api, errText } from '../api';
import { MAX_SCALE, MIN_SCALE } from '../useFontScale';

interface Props {
  state: AppState;
  fontScale: { scale: number; change: (percent: number) => void };
  onChanged: () => void;
  notify: (msg: string) => void;
}

export function SettingsPanel({ state, fontScale, onChanged, notify }: Props) {
  const [name, setName] = useState(state.settings.name);
  const [dir, setDir] = useState(state.settings.receiveDir);
  const [port, setPort] = useState(String(state.settings.port));
  const caps = state.clipboard;

  const save = async () => {
    try {
      await api.SaveSettings(name, dir, Number(port));
      notify('Saved. Device name and port apply after restarting the app.');
      onChanged();
    } catch (e) {
      notify(errText(e));
    }
  };

  return (
    <section className="settings">
      <h2>Settings</h2>
      <div className="card">
        <h3>General</h3>
        <label>
          Device name
          <input value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label>
          Listen port (restart required)
          <input value={port} onChange={(e) => setPort(e.target.value)} inputMode="numeric" />
        </label>
        <label>
          Received files folder
          <div className="row">
            <input value={dir} onChange={(e) => setDir(e.target.value)} />
            <button
              type="button"
              onClick={async () => {
                const d = await api.ChooseDirectory();

                if (d) {
                  setDir(d);
                }
              }}
            >
              Browse…
            </button>
          </div>
        </label>
        <div className="row">
          <button type="button" className="primary" onClick={save}>
            Save
          </button>
        </div>
      </div>
      <div className="card">
        <h3>Text size</h3>
        <div className="row">
          <button type="button" disabled={fontScale.scale <= MIN_SCALE} onClick={() => fontScale.change(fontScale.scale - 10)}>
            Smaller
          </button>
          <span>{fontScale.scale}%</span>
          <button type="button" disabled={fontScale.scale >= MAX_SCALE} onClick={() => fontScale.change(fontScale.scale + 10)}>
            Larger
          </button>
          <button type="button" onClick={() => fontScale.change(100)}>
            Reset
          </button>
        </div>
        <p className="muted small">Also Ctrl + / Ctrl − / Ctrl 0 and Ctrl + mouse wheel.</p>
      </div>
      <div className="card">
        <h3>This device</h3>
        <p className="muted small">Fingerprint (SHA-256 of public key)</p>
        <code className="fp">{state.self.fingerprint}</code>
        <p className="muted small">Data folder: {state.dataDir}</p>
      </div>
      <div className="card">
        <h3>Clipboard support ({caps.platform})</h3>
        <ul className="caps">
          <CapRow ok label="Copy text" />
          <CapRow ok={caps.readFiles} label="Paste files from file manager" />
          <CapRow ok={caps.writeFiles} label="Copy received files to file manager" />
        </ul>
        <p className="muted small">{caps.note}</p>
      </div>
      <p className="muted small copyright">Copyright 2026 Alan Bunjevac</p>
    </section>
  );
}

function CapRow({ ok, label }: { ok: boolean; label: string }) {
  return (
    <li className={ok ? 'cap yes' : 'cap no'}>
      <span className="mark" aria-hidden="true">
        {ok ? '✓' : '✗'}
      </span>
      <span>{label}</span>
      <span className="status">{ok ? 'supported' : 'not available'}</span>
    </li>
  );
}
