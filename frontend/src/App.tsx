import { useCallback, useEffect, useState } from 'react';

import { api } from './api';
import { Activity } from './components/Activity';
import { Composer } from './components/Composer';
import { Devices } from './components/Devices';
import { PairingDialog } from './components/PairingDialog';
import { SettingsPanel } from './components/SettingsPanel';
import { useAppState } from './useAppState';
import { useFontScale } from './useFontScale';

type Tab = 'send' | 'activity' | 'settings';

export function App() {
  const { state, progress, refresh } = useAppState();
  const fontScale = useFontScale(state?.settings);
  const [tab, setTab] = useState<Tab>('send');
  const [selected, setSelected] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const [focused, setFocused] = useState(document.hasFocus());
  const [focusTick, setFocusTick] = useState(0); // bumped to move the cursor into the composer

  const unread = (state?.items ?? []).filter((it) => it.unread && it.dir === 'in');
  const unreadCount = unread.length;

  const notify = useCallback((msg: string) => {
    setNotice(msg);
  }, []);

  useEffect(() => {
    const onFocus = () => setFocused(true);
    const onBlur = () => setFocused(false);

    window.addEventListener('focus', onFocus);
    window.addEventListener('blur', onBlur);

    return () => {
      window.removeEventListener('focus', onFocus);
      window.removeEventListener('blur', onBlur);
    };
  }, []);

  useEffect(() => {
    api.SetFocused(focused);
  }, [focused]);

  useEffect(() => {
    if (tab === 'activity' && focused && unreadCount > 0) {
      api.MarkRead();
    }
  }, [tab, focused, unreadCount]);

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

  const unreadByPeer: Record<string, number> = {};

  for (const it of unread) {
    unreadByPeer[it.peerId] = (unreadByPeer[it.peerId] ?? 0) + 1;
  }

  const reply = (peerId: string) => {
    setSelected(peerId);
    setTab('send');
    setFocusTick((n) => n + 1);
  };

  const peer = state.peers.find((p) => p.id === selected) ?? state.peers[0] ?? null;

  return (
    <div className="app">
      <aside className="sidebar">
        <h1>tranceport</h1>
        <div className="self">
          <strong>{state.self.name}</strong>
          <span className="muted">port {state.self.port}</span>
        </div>
        <Devices
          state={state}
          unread={unreadByPeer}
          selectedId={peer?.id ?? null}
          onSelect={setSelected}
          onChanged={refresh}
          notify={notify}
        />
      </aside>
      <main className="main">
        {state.listenError && <div className="banner error">{state.listenError}</div>}
        {notice && <div className="banner">{notice}</div>}
        <PairingDialog state={state} onChanged={refresh} notify={notify} />
        <nav className="tabs">
          {(['send', 'activity', 'settings'] as Tab[]).map((t) => (
            <button type="button" key={t} className={tab === t ? 'active' : ''} onClick={() => setTab(t)}>
              {t === 'send' ? 'Send' : t === 'activity' ? 'Activity' : 'Settings'}
              {t === 'activity' && unreadCount > 0 && <span className="count">{unreadCount}</span>}
            </button>
          ))}
        </nav>
        {tab === 'send' && (
          <Composer peer={peer} focusTick={focusTick} caps={state.clipboard} notify={notify} onSent={() => setTab('activity')} />
        )}
        {tab === 'activity' && <Activity state={state} progress={progress} notify={notify} onReply={reply} />}
        {tab === 'settings' && <SettingsPanel state={state} fontScale={fontScale} onChanged={refresh} notify={notify} />}
      </main>
    </div>
  );
}
