package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"tranceport/internal/clip"
	"tranceport/internal/discovery"
	"tranceport/internal/identity"
	"tranceport/internal/node"
	"tranceport/internal/osopen"
	"tranceport/internal/store"

	"github.com/gen2brain/beeep"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the Wails-bound facade: the UI calls these methods, everything else stays in internal/.

type App struct {
	ctx  context.Context //nolint:containedctx // Wails hands the app one lifetime context at startup
	stop context.CancelFunc

	id   *identity.Identity
	st   *store.Store
	node *node.Node
	disc *discovery.Service
	clip clip.Adapter

	mu        sync.Mutex
	listenErr string
	focused   atomic.Bool // whether the window has focus, reported by the UI
}

// NewApp creates the app; all heavy initialization happens in startup.

func NewApp() *App { return &App{clip: clip.New()} }

// PeerView is a paired device as shown in the UI.

type PeerView struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Fingerprint string   `json:"fingerprint"`
	Addrs       []string `json:"addrs"`
	Nearby      bool     `json:"nearby"` // currently visible via mDNS
}

// NearbyView is an unpaired device seen via mDNS.

type NearbyView struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Addrs []string `json:"addrs"`
}

// SelfView describes this device.

type SelfView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	Port        int    `json:"port"`
	Version     string `json:"version"`
}

// State is everything the UI renders.

type State struct {
	Self      SelfView         `json:"self"`
	Settings  store.Settings   `json:"settings"`
	Peers     []PeerView       `json:"peers"`
	Nearby    []NearbyView     `json:"nearby"`
	Items     []store.Item     `json:"items"`
	Pairing   node.PairingView `json:"pairing"`
	Clipboard clip.Caps        `json:"clipboard"`
	ListenErr string           `json:"listenError"`
	DataDir   string           `json:"dataDir"`
}

const (
	appName      = "tranceport"
	previewRunes = 100
	minFontScale = 50
	maxFontScale = 300
	minWinWidth  = 760 // matches MinWidth in main.go
	minWinHeight = 560 // matches MinHeight in main.go
)

// envDataDir overrides the data directory so a second instance can run on the same machine.

// version is the app version, overridable at build time with -ldflags "-X main.version=...".
var version = "0.1.0"

const envDataDir = "TRANCEPORT_DATA_DIR"

// envPort overrides the default listen port for a fresh data directory.

const envPort = "TRANCEPORT_PORT"

func dataDir() (string, error) {
	if dir := os.Getenv(envDataDir); dir != "" {
		return dir, nil
	}

	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("get-config-dir: %w", err)
	}

	return filepath.Join(base, "tranceport"), nil
}

func defaultSettings() store.Settings {
	host, _ := os.Hostname()
	home, _ := os.UserHomeDir()

	set := store.Settings{Name: host, Port: node.DefaultPort, ReceiveDir: filepath.Join(home, "Downloads", "Tranceport")}

	if dir := os.Getenv(envDataDir); dir != "" {
		set.Name = host + " (" + filepath.Base(dir) + ")"
		set.ReceiveDir = filepath.Join(dir, "received")
	}

	if p, err := strconv.Atoi(os.Getenv(envPort)); err == nil && p > 0 && p < 65536 {
		set.Port = p
	}

	return set
}

// GetState returns the full UI state.

// SaveSettings stores name, receive folder and port. Name and port apply after restart.

// ChooseDirectory opens a native folder picker.

// PickFiles opens a native multi-file picker.

// OpenPairing opens the short-lived pairing window on this device.

// ClosePairing closes the pairing window.

// RespondPairing accepts or rejects an incoming pairing request.

// PairManual starts pairing with a typed hostname/IP (optional port).

// PairNearby starts pairing with a device found via mDNS.

// PairStatus polls the receiver for the state of an outgoing pairing.

// PairConfirm finishes pairing after the user compared fingerprints.

// PairCancel abandons an outgoing pairing.

// Forget revokes trust in a device and closes its connections.

// Ping checks reachability of a paired device; the error text explains failures.

// AddPeerAddress adds a manual hostname/IP hint to a paired device.

// SendText sends plain text to a paired device.

// SendFiles queues each file as its own transfer; the first queueing error is returned.

// Retry re-sends a failed outgoing item.

// Cancel aborts an in-flight outgoing transfer.

// DeleteItem removes an inbox/outbox record (never the saved file).

// CopyText puts a received text item on the OS clipboard (explicit user action only).

// CopyFiles publishes received files as file references on the OS clipboard.

// ClipboardFiles reads file references the user copied in Explorer/Dolphin.

// OpenFile opens a received file with its default application.

// ShowInFolder reveals a received file in the file manager.

func (a *App) GetState() State {
	a.mu.Lock()
	lerr := a.listenErr

	a.mu.Unlock()

	dir, _ := dataDir()
	s := State{Clipboard: a.clip.Caps(), ListenErr: lerr, DataDir: dir, Peers: []PeerView{}, Nearby: []NearbyView{}, Items: []store.Item{}}

	if a.node == nil {
		return s
	}

	set := a.st.Settings()
	s.Settings = set
	s.Self = SelfView{ID: a.id.ID, Name: set.Name, Fingerprint: identity.FormatFingerprint(a.id.ID), Port: set.Port, Version: version}
	s.Pairing = a.node.PairingView()

	if items := a.st.Items(); items != nil {
		s.Items = items
	}

	seen := map[string]discovery.Entry{}

	for _, d := range a.disc.Devices() {
		seen[d.ID] = d
	}

	for _, p := range a.st.Peers() {
		_, near := seen[p.ID]
		s.Peers = append(s.Peers, PeerView{ID: p.ID, Name: p.Name, Fingerprint: identity.FormatFingerprint(p.ID), Addrs: p.Addrs, Nearby: near || a.node.Reachable(p.ID)})

		delete(seen, p.ID)
	}

	for _, d := range seen {
		s.Nearby = append(s.Nearby, NearbyView{ID: d.ID, Name: d.Name, Addrs: d.Addrs})
	}

	return s
}

func (a *App) SaveSettings(name, receiveDir string, port int) error {
	if err := a.ready(); err != nil {
		return err
	}

	name = strings.TrimSpace(name)

	if name == "" || port < 1 || port > 65535 || receiveDir == "" {
		return errors.New("name, receive folder and a port between 1 and 65535 are required")
	}

	if err := os.MkdirAll(receiveDir, 0o755); err != nil {
		return fmt.Errorf("create-receive-dir: %w", err)
	}

	set := a.st.Settings()

	set.Name, set.Port, set.ReceiveDir = name, port, receiveDir

	if err := a.st.SetSettings(set); err != nil {
		return fmt.Errorf("save-settings: %w", err)
	}

	return nil
}

// SetFontScale stores the UI zoom in percent.
func (a *App) SetFontScale(percent int) error {
	if err := a.ready(); err != nil {
		return err
	}

	if percent < minFontScale || percent > maxFontScale {
		return fmt.Errorf("font scale must be between %d and %d percent", minFontScale, maxFontScale)
	}

	set := a.st.Settings()
	set.FontScale = percent

	if err := a.st.SetSettings(set); err != nil {
		return fmt.Errorf("save-font-scale: %w", err)
	}

	return nil
}

func (a *App) ChooseDirectory() (string, error) {
	d, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose folder"})
	if err != nil {
		return "", fmt.Errorf("choose-directory: %w", err)
	}

	return d, nil
}

func (a *App) PickFiles() ([]string, error) {
	paths, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose files to send"})
	if err != nil {
		return nil, fmt.Errorf("pick-files: %w", err)
	}

	return paths, nil
}

func (a *App) OpenPairing() error {
	if err := a.ready(); err != nil {
		return err
	}

	a.node.OpenPairingWindow()

	return nil
}

func (a *App) ClosePairing() {
	if a.node != nil {
		a.node.ClosePairingWindow()
	}
}

func (a *App) RespondPairing(id string, accept bool) error {
	if err := a.ready(); err != nil {
		return err
	}

	return a.node.RespondPairing(id, accept)
}

func (a *App) PairManual(input string) (node.OutPair, error) {
	if err := a.ready(); err != nil {
		return node.OutPair{}, err
	}

	addr, err := node.NormalizeAddr(input, node.DefaultPort)
	if err != nil {
		return node.OutPair{}, fmt.Errorf("pair-manual: %w", err)
	}

	return a.node.PairStart(a.ctx, []string{addr}, a.st.Settings().Port)
}

func (a *App) PairNearby(id string) (node.OutPair, error) {
	if err := a.ready(); err != nil {
		return node.OutPair{}, err
	}

	addrs := a.disc.AddrsFor(id)

	if len(addrs) == 0 {
		return node.OutPair{}, errors.New("device is no longer visible; try again or enter its address")
	}

	return a.node.PairStart(a.ctx, addrs, a.st.Settings().Port)
}

func (a *App) PairStatus(id string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}

	return a.node.PairStatus(a.ctx, id)
}

func (a *App) PairConfirm(id string) error {
	if err := a.ready(); err != nil {
		return err
	}

	return a.node.PairConfirm(a.ctx, id)
}

func (a *App) PairCancel(id string) {
	if a.node != nil {
		a.node.PairCancel(id)
	}
}

func (a *App) Forget(peerID string) error {
	if err := a.ready(); err != nil {
		return err
	}

	return a.node.Forget(peerID)
}

func (a *App) Ping(peerID string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}

	return a.node.Ping(a.ctx, peerID)
}

func (a *App) AddPeerAddress(peerID, input string) error {
	if err := a.ready(); err != nil {
		return err
	}

	addr, err := node.NormalizeAddr(input, node.DefaultPort)
	if err != nil {
		return fmt.Errorf("add-address: %w", err)
	}

	if err := a.node.AddPeerAddr(peerID, addr); err != nil {
		return fmt.Errorf("add-address: %w", err)
	}

	return nil
}

// MovePeer reorders a paired device; direction is -1 for up and 1 for down, and the first device is the default.
func (a *App) MovePeer(peerID string, direction int) error {
	if err := a.ready(); err != nil {
		return err
	}

	if direction != -1 && direction != 1 {
		return fmt.Errorf("move-peer: invalid direction %d", direction)
	}

	if err := a.st.MovePeer(peerID, direction); err != nil {
		return fmt.Errorf("move-peer: %w", err)
	}

	return nil
}

func (a *App) SendText(peerID, text string) error {
	if err := a.ready(); err != nil {
		return err
	}

	if strings.TrimSpace(text) == "" {
		return errors.New("nothing to send")
	}

	_, err := a.node.QueueText(peerID, text)
	if err != nil {
		return fmt.Errorf("send-text: %w", err)
	}

	return nil
}

func (a *App) SendFiles(peerID string, paths []string) error {
	if err := a.ready(); err != nil {
		return err
	}

	var first error

	for _, p := range paths {
		if _, err := a.node.QueueFile(peerID, p); err != nil && first == nil {
			first = err
		}
	}

	return first
}

func (a *App) Retry(id string) error {
	if err := a.ready(); err != nil {
		return err
	}

	return a.node.Retry(id)
}

func (a *App) Cancel(id string) {
	if a.node != nil {
		a.node.Cancel(id)
	}
}

func (a *App) DeleteItem(id, dir string) error {
	if err := a.ready(); err != nil {
		return err
	}

	if err := a.st.DeleteItem(id, dir); err != nil {
		return fmt.Errorf("delete-item: %w", err)
	}

	runtime.EventsEmit(a.ctx, "changed")

	return nil
}

// ClearItems removes all finished inbox/outbox records (never saved files).
func (a *App) ClearItems() error {
	if err := a.ready(); err != nil {
		return err
	}

	if err := a.st.ClearItems(); err != nil {
		return fmt.Errorf("clear-items: %w", err)
	}

	runtime.EventsEmit(a.ctx, "changed")

	return nil
}

func (a *App) CopyText(id string) error {
	if err := a.ready(); err != nil {
		return err
	}

	it, ok := a.st.Item(id, store.DirIn, "")
	if !ok || it.Kind != store.KindText {
		return errors.New("text not found")
	}

	if err := runtime.ClipboardSetText(a.ctx, it.Text); err != nil {
		return fmt.Errorf("copy-text: %w", err)
	}

	return nil
}

func (a *App) CopyFiles(ids []string) error {
	if err := a.ready(); err != nil {
		return err
	}

	var paths []string

	for _, id := range ids {
		it, err := a.incomingFile(id)
		if err != nil {
			return err
		}

		paths = append(paths, it.Path)
	}

	if len(paths) == 0 {
		return errors.New("no files selected")
	}

	if err := a.clip.WriteFiles(paths); err != nil {
		return fmt.Errorf("copy-files: %w", err)
	}

	return nil
}

func (a *App) ClipboardFiles() ([]string, error) {
	paths, err := a.clip.ReadFiles()
	if err != nil {
		return nil, fmt.Errorf("read-clipboard-files: %w", err)
	}

	return paths, nil
}

func (a *App) OpenFile(id string) error {
	if err := a.ready(); err != nil {
		return err
	}

	it, err := a.incomingFile(id)
	if err != nil {
		return err
	}

	return osopen.Open(it.Path)
}

func (a *App) ShowInFolder(id string) error {
	if err := a.ready(); err != nil {
		return err
	}

	it, err := a.incomingFile(id)
	if err != nil {
		return err
	}

	return osopen.Reveal(it.Path)
}

// SetFocused records whether the window has focus; system notifications are skipped while it does.
func (a *App) SetFocused(focused bool) { a.focused.Store(focused) }

// MarkRead clears the unread flag on all incoming items.
func (a *App) MarkRead() error {
	if err := a.ready(); err != nil {
		return err
	}

	changed, err := a.st.MarkAllRead()
	if err != nil {
		return fmt.Errorf("mark-read: %w", err)
	}

	if changed {
		runtime.EventsEmit(a.ctx, "changed")
	}

	return nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx, a.stop = context.WithCancel(ctx)

	if err := a.init(); err != nil { //nolint:contextcheck // the listener outlives startup and node.Close stops it
		log.Printf("startup: %v", err)
		a.setListenErr(err.Error())
	}

	a.restoreWindowSize()

	runtime.OnFileDrop(ctx, func(_, _ int, paths []string) {
		runtime.EventsEmit(ctx, "files-dropped", paths)
	})
}

// beforeClose stores the window size so the next start restores it; it never blocks closing.
func (a *App) beforeClose(ctx context.Context) bool {
	if a.st == nil {
		return false
	}

	w, h := runtime.WindowGetSize(ctx)
	if w < minWinWidth || h < minWinHeight {
		return false // minimised or not laid out, keep the previous size
	}

	set := a.st.Settings()
	set.WinWidth, set.WinHeight = w, h

	if err := a.st.SetSettings(set); err != nil {
		log.Printf("save-window-size: %v", err)
	}

	return false
}

func (a *App) restoreWindowSize() {
	if a.st == nil {
		return
	}

	set := a.st.Settings()
	if set.WinWidth < minWinWidth || set.WinHeight < minWinHeight {
		return
	}

	runtime.WindowSetSize(a.ctx, set.WinWidth, set.WinHeight)
}

func (a *App) init() error {
	beeep.AppName = appName

	dir, err := dataDir()
	if err != nil {
		return err
	}

	a.id, err = identity.LoadOrCreate(filepath.Join(dir, "identity"))
	if err != nil {
		return fmt.Errorf("load-identity: %w", err)
	}

	a.st, err = store.Open(filepath.Join(dir, "state.json"), defaultSettings())
	if err != nil {
		return fmt.Errorf("open-store: %w", err)
	}

	hooks := node.Hooks{
		Changed:  func() { runtime.EventsEmit(a.ctx, "changed") },
		Progress: func(id string, done, total int64) { runtime.EventsEmit(a.ctx, "progress", id, done, total) },
		Received: a.notifyReceived,
	}

	a.node = node.New(a.id, a.st, hooks)

	set := a.st.Settings()
	a.disc = discovery.New(a.id.ID, set.Name, set.Port, node.ProtocolVersion, hooks.Changed)
	a.node.Candidates = a.disc.AddrsFor

	go a.disc.Run(a.ctx)

	if _, err := a.node.Start(fmt.Sprintf(":%d", set.Port)); err != nil {
		a.setListenErr(err.Error())
	}

	return nil
}

func (a *App) notifyReceived(it store.Item) {
	if a.focused.Load() {
		return
	}

	body := it.PeerName + " sent " + it.Name
	if it.Kind == store.KindText {
		body = it.PeerName + ": " + preview(it.Text)
	}

	go func() {
		if err := beeep.Notify(appName, body, ""); err != nil {
			log.Printf("notify: %v", err)
		}
	}()
}

// preview shortens text to one line of at most previewRunes runes for a notification.
func preview(s string) string {
	s = strings.Join(strings.Fields(s), " ")

	if r := []rune(s); len(r) > previewRunes {
		return string(r[:previewRunes]) + "…"
	}

	return s
}

func (a *App) setListenErr(s string) {
	a.mu.Lock()
	a.listenErr = s

	a.mu.Unlock()
}

func (a *App) shutdown(_ context.Context) {
	if a.stop != nil {
		a.stop()
	}

	if a.node != nil {
		a.node.Close()
	}
}

func (a *App) ready() error {
	if a.node == nil {
		return errors.New("app failed to start; see the error banner")
	}

	return nil
}

func (a *App) incomingFile(id string) (store.Item, error) {
	it, ok := a.st.Item(id, store.DirIn, "")
	if !ok || it.Kind != store.KindFile || it.Status != store.StatusDone {
		return store.Item{}, errors.New("file not found")
	}

	if _, err := os.Stat(it.Path); err != nil {
		return store.Item{}, errors.New("the saved file is gone from disk")
	}

	return it, nil
}
