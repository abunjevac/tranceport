export interface Settings {
  name: string;
  port: number;
  receiveDir: string;
  fontScale?: number; // ui zoom in percent, absent means 100
}

export interface PeerView {
  id: string;
  name: string;
  fingerprint: string;
  addrs: string[] | null;
  nearby: boolean; // currently visible via mDNS
}

export interface NearbyView {
  id: string;
  name: string;
  addrs: string[];
}

export interface Item {
  id: string;
  peerId: string;
  peerName: string;
  dir: 'in' | 'out';
  kind: 'text' | 'file';
  text?: string;
  name?: string;
  size?: number;
  path?: string;
  status: 'pending' | 'sending' | 'done' | 'failed' | 'canceled';
  error?: string;
  time: string;
  unread?: boolean;
}

export interface IncomingView {
  sessionId: string;
  name: string;
  fingerprint: string;
  addr: string;
  status: string;
}

export interface PairingView {
  windowOpen: boolean;
  expiresAt: string;
  attemptsLeft: number;
  incoming: IncomingView[];
}

export interface ClipboardCaps {
  platform: string;
  readFiles: boolean; // copy in the file manager, then paste into the app
  writeFiles: boolean; // copy received files, then paste in the file manager
  note: string;
}

export interface AppState {
  self: { id: string; name: string; fingerprint: string; port: number; version: string };
  settings: Settings;
  peers: PeerView[];
  nearby: NearbyView[];
  items: Item[];
  pairing: PairingView;
  clipboard: ClipboardCaps;
  listenError: string;
  dataDir: string;
}

export interface OutPair {
  sessionId: string;
  addr: string;
  peerId: string;
  peerName: string;
  fingerprint: string;
  status: string;
}

interface Bindings {
  GetState(): Promise<AppState>;
  SaveSettings(name: string, receiveDir: string, port: number): Promise<void>;
  ChooseDirectory(): Promise<string>;
  PickFiles(): Promise<string[] | null>;
  OpenPairing(): Promise<void>;
  ClosePairing(): Promise<void>;
  RespondPairing(id: string, accept: boolean): Promise<void>;
  PairManual(input: string): Promise<OutPair>;
  PairNearby(id: string): Promise<OutPair>;
  PairStatus(id: string): Promise<string>;
  PairConfirm(id: string): Promise<void>;
  PairCancel(id: string): Promise<void>;
  Forget(peerId: string): Promise<void>;
  Ping(peerId: string): Promise<string>;
  AddPeerAddress(peerId: string, input: string): Promise<void>;
  MovePeer(peerId: string, direction: number): Promise<void>;
  SendText(peerId: string, text: string): Promise<void>;
  SendFiles(peerId: string, paths: string[]): Promise<void>;
  Retry(id: string): Promise<void>;
  Cancel(id: string): Promise<void>;
  DeleteItem(id: string, dir: string): Promise<void>;
  ClearItems(): Promise<void>;
  CopyText(id: string): Promise<void>;
  CopyFiles(ids: string[]): Promise<void>;
  ClipboardFiles(): Promise<string[]>;
  OpenFile(id: string): Promise<void>;
  ShowInFolder(id: string): Promise<void>;
  SetFocused(focused: boolean): Promise<void>;
  MarkRead(): Promise<void>;
  SetFontScale(percent: number): Promise<void>;
}

interface WailsWindow {
  go: { main: { App: Bindings } };
  runtime: { EventsOn(name: string, cb: (...args: any[]) => void): () => void };
}

const w = () => window as unknown as WailsWindow;

export const api: Bindings = new Proxy({} as Bindings, {
  get:
    (_, name: string) =>
    (...args: unknown[]) =>
      (w().go.main.App as any)[name](...args),
});

export function on(event: string, cb: (...args: any[]) => void): () => void {
  return w().runtime.EventsOn(event, cb);
}

export function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}
