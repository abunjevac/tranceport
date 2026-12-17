import { useEffect, useRef, useState } from 'react';

import { api, type ClipboardCaps, errText, on, type PeerView } from '../api';
import { baseName } from '../format';

interface Props {
  peer: PeerView | null;
  caps: ClipboardCaps;
  focusTick: number;
  notify: (msg: string) => void;
  onSent: () => void;
}

export function Composer({ peer, caps, focusTick, notify, onSent }: Props) {
  const [text, setText] = useState('');
  const [files, setFiles] = useState<string[]>([]);
  const [sending, setSending] = useState(false);
  const textRef = useRef<HTMLTextAreaElement>(null);

  const addFiles = (paths: string[] | null | undefined) => {
    if (!paths?.length) {
      return;
    }

    setFiles((cur) => [...new Set([...cur, ...paths])]);
  };

  useEffect(() => on('files-dropped', (paths: string[]) => addFiles(paths)), []);

  const pasteFiles = async () => {
    try {
      addFiles(await api.ClipboardFiles());
    } catch (e) {
      notify(errText(e));
    }
  };

  useEffect(() => {
    if (!caps.readFiles) {
      return;
    }

    const h = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement;
      const typing = target.tagName === 'INPUT' || target.tagName === 'TEXTAREA';

      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'v' && !typing) {
        pasteFiles();
      }
    };

    window.addEventListener('keydown', h);

    return () => window.removeEventListener('keydown', h);
  }, [caps.readFiles]);

  useEffect(() => {
    if (focusTick > 0) {
      textRef.current?.focus();
    }
  }, [focusTick]);

  if (!peer) {
    return <p className="muted">Pair a device first, then pick it in the sidebar.</p>;
  }

  const send = async () => {
    setSending(true);

    try {
      if (text.trim()) {
        await api.SendText(peer.id, text);
      }

      if (files.length) {
        await api.SendFiles(peer.id, files);
      }

      setText('');
      setFiles([]);
      onSent();
    } catch (e) {
      notify(errText(e));
    }

    setSending(false);
  };

  const canSend = !sending && (text.trim() !== '' || files.length > 0);

  return (
    <section className="composer">
      <h2>Send to {peer.name}</h2>
      <textarea
        ref={textRef}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && canSend) {
            e.preventDefault();
            send();
          }
        }}
        placeholder="Type or paste text to send… (Ctrl+Enter to send)"
        rows={6}
      />
      <div className="dropzone" style={{ ['--wails-drop-target' as string]: 'drop' }}>
        <p>Drop files here</p>
        <div className="row">
          <button type="button" onClick={async () => addFiles(await api.PickFiles())}>
            Choose files…
          </button>
          <button
            type="button"
            disabled={!caps.readFiles}
            onClick={pasteFiles}
            title={caps.readFiles ? 'Paste files copied in your file manager (Ctrl+V)' : 'Not available on this platform'}
          >
            Paste copied files
          </button>
        </div>
      </div>
      {files.length > 0 && (
        <ul className="staged">
          {files.map((f) => (
            <li key={f} title={f}>
              <span>{baseName(f)}</span>
              <button type="button" onClick={() => setFiles((cur) => cur.filter((x) => x !== f))}>
                Remove
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="row">
        <button type="button" className="primary" disabled={!canSend} onClick={send}>
          Send
        </button>
      </div>
      <p className="muted small">
        Both devices must be running during a transfer. Paste files from file manager: {caps.readFiles ? 'supported' : 'not available'}.
      </p>
    </section>
  );
}
