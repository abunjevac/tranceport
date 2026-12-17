import { useState } from 'react';

import { type AppState, api, errText, type Item } from '../api';
import { formatSize, formatTime } from '../format';
import type { Progress } from '../useAppState';

interface Props {
  state: AppState;
  progress: Progress;
  notify: (msg: string) => void;
  onReply: (peerId: string) => void;
}

export function Activity({ state, progress, notify, onReply }: Props) {
  const [picked, setPicked] = useState<string[]>([]);
  const [confirmClear, setConfirmClear] = useState(false);
  const items = [...(state.items ?? [])].sort((a, b) => b.time.localeCompare(a.time));
  const caps = state.clipboard;

  const run = async (fn: () => Promise<unknown>, ok?: string) => {
    try {
      await fn();

      if (ok) {
        notify(ok);
      }
    } catch (e) {
      notify(errText(e));
    }
  };

  const toggle = (id: string) => setPicked((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]));

  return (
    <section className="activity">
      <div className="row between">
        <h2>Activity</h2>
        <button type="button" disabled={items.length === 0 || confirmClear} onClick={() => setConfirmClear(true)}>
          Clear all
        </button>
        <button
          type="button"
          disabled={!caps.writeFiles || picked.length === 0}
          title={caps.writeFiles ? 'Then paste with Ctrl+V in your file manager' : 'Not available on this platform'}
          onClick={() => run(() => api.CopyFiles(picked), 'Files copied — paste them in your file manager')}
        >
          Copy files ({picked.length})
        </button>
      </div>
      {confirmClear && (
        <div className="confirm-bar" role="alert">
          <span>Remove all activity? Saved files stay on disk.</span>
          <span className="row">
            <button
              type="button"
              className="danger"
              onClick={() => {
                setConfirmClear(false);
                run(() => api.ClearItems(), 'Activity cleared');
              }}
            >
              Yes, clear
            </button>
            <button type="button" onClick={() => setConfirmClear(false)}>
              Cancel
            </button>
          </span>
        </div>
      )}
      {items.length === 0 && <p className="muted">Nothing yet.</p>}
      <ul className="items">
        {items.map((it) => (
          <Row
            key={`${it.dir}-${it.peerId}-${it.id}`}
            it={it}
            prog={progress[it.id]}
            picked={picked.includes(it.id)}
            onToggle={() => toggle(it.id)}
            canCopyFiles={caps.writeFiles}
            canReply={state.peers.some((p) => p.id === it.peerId)}
            onReply={() => onReply(it.peerId)}
            run={run}
          />
        ))}
      </ul>
    </section>
  );
}

interface RowProps {
  it: Item;
  prog?: { done: number; total: number };
  picked: boolean;
  onToggle: () => void;
  canCopyFiles: boolean;
  canReply: boolean;
  onReply: () => void;
  run: (fn: () => Promise<unknown>, ok?: string) => Promise<void>;
}

function Row({ it, prog, picked, onToggle, canCopyFiles, canReply, onReply, run }: RowProps) {
  const incoming = it.dir === 'in';
  const active = it.status === 'sending' || it.status === 'pending';
  const pct = prog && prog.total > 0 ? Math.round((prog.done / prog.total) * 100) : 0;

  return (
    <li className={`item ${it.status}${it.unread ? ' unread' : ''}`}>
      <div className="item-head">
        {incoming && it.kind === 'file' && it.status === 'done' && canCopyFiles && (
          <input type="checkbox" checked={picked} onChange={onToggle} aria-label="select file" />
        )}
        <span className="dir">{incoming ? '↓' : '↑'}</span>
        <strong>{it.kind === 'file' ? it.name : 'Text'}</strong>
        <span className="muted">
          {incoming ? 'from' : 'to'} {it.peerName} · {formatSize(it.size)} · {formatTime(it.time)}
        </span>
        <span className={`badge ${it.status}`}>{it.status}</span>
      </div>
      {it.kind === 'text' && <pre className="text">{it.text}</pre>}
      {active && it.kind === 'file' && (
        <div className="bar" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
          <div style={{ width: `${pct}%` }} />
        </div>
      )}
      {it.error && <div className="error-text">{it.error}</div>}
      <div className="row-actions">
        {incoming && canReply && (
          <button type="button" onClick={onReply}>
            Reply
          </button>
        )}
        {incoming && it.kind === 'text' && (
          <button type="button" onClick={() => run(() => api.CopyText(it.id), 'Text copied')}>
            Copy text
          </button>
        )}
        {incoming && it.kind === 'file' && it.status === 'done' && (
          <>
            <button type="button" onClick={() => run(() => api.OpenFile(it.id))}>
              Open file
            </button>
            <button type="button" onClick={() => run(() => api.ShowInFolder(it.id))}>
              Show in folder
            </button>
          </>
        )}
        {!incoming && (it.status === 'failed' || it.status === 'canceled') && (
          <button type="button" onClick={() => run(() => api.Retry(it.id))}>
            Retry
          </button>
        )}
        {!incoming && active && (
          <button type="button" onClick={() => run(() => api.Cancel(it.id))}>
            Cancel
          </button>
        )}
        {!active && (
          <button type="button" onClick={() => run(() => api.DeleteItem(it.id, it.dir))}>
            Remove from list
          </button>
        )}
      </div>
    </li>
  );
}
