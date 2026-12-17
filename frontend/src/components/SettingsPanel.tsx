import { useState } from 'react';

import { type AppState, api, errText } from '../api';

interface Props {
  state: AppState;
  onChanged: () => void;
  notify: (msg: string) => void;
}

export function SettingsPanel({ state, onChanged, notify }: Props) {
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
      <h3>This device</h3>
      <p className="muted small">Fingerprint (SHA-256 of public key)</p>
      <code className="fp">{state.self.fingerprint}</code>
      <p className="muted small">Data folder: {state.dataDir}</p>
      <h3>Clipboard support ({caps.platform})</h3>
      <ul className="caps">
        <li>Copy text: supported</li>
        <li>Paste files from file manager: {caps.readFiles ? 'supported' : 'not available'}</li>
        <li>Copy received files to file manager: {caps.writeFiles ? 'supported' : 'not available'}</li>
      </ul>
      <p className="muted small">{caps.note}</p>
    </section>
  );
}
