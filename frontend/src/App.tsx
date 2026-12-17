import { useCallback, useEffect, useState } from 'react';

import { Activity } from './components/Activity';
import { Composer } from './components/Composer';
import { Devices } from './components/Devices';
import { PairingDialog } from './components/PairingDialog';
import { SettingsPanel } from './components/SettingsPanel';
import { useAppState } from './useAppState';

type Tab = 'send' | 'activity' | 'settings';

export function App() {
  const { state, progress, refresh } = useAppState();
  const [tab, setTab] = useState<Tab>('send');
  const [selected, setSelected] = useState<string | null>(null);
  const [notice, setNotice] = useState('');

  const notify = useCallback((msg: string) => {
    setNotice(msg);
  }, []);

  useEffect(() => {
    if (!notice) {
      return;
    }

    const t = setTimeout(() => setNotice(''), 6000);

    return () => clearTimeout(t);
  }, [notice]);

  if (!state) {
    return <div className="loading">Starting…</div>;
  }

  const peer = state.peers.find((p) => p.id === selected) ?? state.peers[0] ?? null;

  return (
    <div className="app">
      <aside className="sidebar">
        <h1>tranceport</h1>
        <div className="self">
          <strong>{state.self.name}</strong>
          <span className="muted">port {state.self.port}</span>
        </div>
        <Devices state={state} selectedId={peer?.id ?? null} onSelect={setSelected} onChanged={refresh} notify={notify} />
      </aside>
      <main className="main">
        {state.listenError && <div className="banner error">{state.listenError}</div>}
        {notice && <div className="banner">{notice}</div>}
        <PairingDialog state={state} onChanged={refresh} notify={notify} />
        <nav className="tabs">
          {(['send', 'activity', 'settings'] as Tab[]).map((t) => (
            <button type="button" key={t} className={tab === t ? 'active' : ''} onClick={() => setTab(t)}>
              {t === 'send' ? 'Send' : t === 'activity' ? 'Activity' : 'Settings'}
            </button>
          ))}
        </nav>
        {tab === 'send' && <Composer peer={peer} caps={state.clipboard} notify={notify} onSent={() => setTab('activity')} />}
        {tab === 'activity' && <Activity state={state} progress={progress} notify={notify} />}
        {tab === 'settings' && <SettingsPanel state={state} onChanged={refresh} notify={notify} />}
      </main>
    </div>
  );
}
