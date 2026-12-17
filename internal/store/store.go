// Package store persists settings, paired peers and the transfer log as one atomically-written JSON file.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	DirIn  = "in"
	DirOut = "out"

	KindText = "text"
	KindFile = "file"

	StatusPending  = "pending"
	StatusSending  = "sending"
	StatusDone     = "done"
	StatusFailed   = "failed"
	StatusCanceled = "canceled"
)

type Peer struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Addrs    []string  `json:"addrs"`
	PairedAt time.Time `json:"pairedAt"`
}

// Item is one inbox/outbox entry. Outgoing items double as a persistent outbox record
// (stable ID, source path, status) so a future retry-when-peer-returns queue can reuse them.
type Item struct {
	ID       string    `json:"id"`
	PeerID   string    `json:"peerId"`
	PeerName string    `json:"peerName"`
	Dir      string    `json:"dir"`
	Kind     string    `json:"kind"`
	Text     string    `json:"text,omitempty"`
	Name     string    `json:"name,omitempty"`
	Size     int64     `json:"size,omitempty"`
	SHA256   string    `json:"sha256,omitempty"`
	Path     string    `json:"path,omitempty"` // incoming: saved file; outgoing: source file
	Status   string    `json:"status"`
	Error    string    `json:"error,omitempty"`
	Time     time.Time `json:"time"`
	Unread   bool      `json:"unread,omitempty"` // incoming item not yet seen in the UI
}

type Settings struct {
	Name       string `json:"name"`
	Port       int    `json:"port"`
	ReceiveDir string `json:"receiveDir"`
	FontScale  int    `json:"fontScale,omitempty"` // ui zoom in percent, 0 means 100
	WinWidth   int    `json:"winWidth,omitempty"`  // last window width in pixels, 0 means default
	WinHeight  int    `json:"winHeight,omitempty"` // last window height in pixels, 0 means default
}

type data struct {
	Settings Settings `json:"settings"`
	Peers    []Peer   `json:"peers"`
	Items    []Item   `json:"items"`
}

type Store struct {
	mu   sync.Mutex
	path string
	d    data
}

// Open loads (or initialises) the store. Outgoing items left "sending" by a previous
// run are marked failed so they can be retried manually.
func Open(path string, defaults Settings) (*Store, error) {
	s := &Store{path: path}

	b, err := os.ReadFile(path)

	switch {
	case errors.Is(err, os.ErrNotExist):
		s.d.Settings = defaults
	case err != nil:
		return nil, fmt.Errorf("read-store: %w", err)
	default:
		if err := json.Unmarshal(b, &s.d); err != nil {
			return nil, fmt.Errorf("parse-store: %w", err)
		}
	}

	s.applyDefaults(defaults)
	s.failInterrupted()

	return s, s.saveLocked()
}

func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.d.Settings
}

func (s *Store) SetSettings(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	old := s.d.Settings

	s.d.Settings = st
	if err := s.saveLocked(); err != nil {
		s.d.Settings = old

		return err
	}

	return nil
}

func (s *Store) Peers() []Peer {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]Peer, len(s.d.Peers))
	for i, p := range s.d.Peers {
		p.Addrs = append([]string(nil), p.Addrs...)
		out[i] = p
	}

	return out
}

func (s *Store) Peer(id string) (Peer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, p := range s.d.Peers {
		if p.ID == id {
			p.Addrs = append([]string(nil), p.Addrs...)

			return p, true
		}
	}

	return Peer{}, false
}

func (s *Store) IsPaired(id string) bool {
	_, ok := s.Peer(id)

	return ok
}

// AddPeer inserts or replaces (by ID) a paired peer.
func (s *Store) AddPeer(p Peer) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	old := append([]Peer(nil), s.d.Peers...)
	replaced := false

	for i := range s.d.Peers {
		if s.d.Peers[i].ID == p.ID {
			s.d.Peers[i] = p
			replaced = true
		}
	}

	if !replaced {
		s.d.Peers = append(s.d.Peers, p)
	}

	if err := s.saveLocked(); err != nil {
		s.d.Peers = old

		return err
	}

	return nil
}

func (s *Store) RemovePeer(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	old := s.d.Peers

	var kept []Peer

	for _, p := range old {
		if p.ID != id {
			kept = append(kept, p)
		}
	}

	s.d.Peers = kept
	if err := s.saveLocked(); err != nil {
		s.d.Peers = old

		return err
	}

	return nil
}

// MovePeer shifts a peer by delta positions, clamped to the list bounds; the first peer is the default.
func (s *Store) MovePeer(id string, delta int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	from := slices.IndexFunc(s.d.Peers, func(p Peer) bool { return p.ID == id })
	if from < 0 {
		return nil
	}

	to := min(max(from+delta, 0), len(s.d.Peers)-1)
	if to == from {
		return nil
	}

	old := slices.Clone(s.d.Peers)
	p := s.d.Peers[from]

	s.d.Peers = slices.Delete(s.d.Peers, from, from+1)
	s.d.Peers = slices.Insert(s.d.Peers, to, p)

	if err := s.saveLocked(); err != nil {
		s.d.Peers = old

		return err
	}

	return nil
}

// UpdatePeerAddrs replaces a peer's address candidates (and optionally its name).
func (s *Store) UpdatePeerAddrs(id string, addrs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.d.Peers {
		if s.d.Peers[i].ID == id {
			s.d.Peers[i].Addrs = addrs

			return s.saveLocked()
		}
	}

	return nil
}

func (s *Store) Items() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]Item(nil), s.d.Items...)
}

// Item finds by ID and direction (peer-scoped for incoming items, whose IDs are chosen by the sender).
func (s *Store) Item(id, dir, peerID string) (Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, it := range s.d.Items {
		if it.ID == id && it.Dir == dir && (peerID == "" || it.PeerID == peerID) {
			return it, true
		}
	}

	return Item{}, false
}

// PutItem inserts or replaces an item (matching ID+Dir+PeerID) and persists durably before returning.
func (s *Store) PutItem(it Item) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	old := append([]Item(nil), s.d.Items...)
	replaced := false

	for i := range s.d.Items {
		x := s.d.Items[i]

		if x.ID == it.ID && x.Dir == it.Dir && x.PeerID == it.PeerID {
			s.d.Items[i] = it
			replaced = true
		}
	}

	if !replaced {
		s.d.Items = append(s.d.Items, it)
	}

	if err := s.saveLocked(); err != nil {
		s.d.Items = old

		return err
	}

	return nil
}

// MarkAllRead clears the unread flag on every item and reports whether any item changed.
func (s *Store) MarkAllRead() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	old := append([]Item(nil), s.d.Items...)
	changed := false

	for i := range s.d.Items {
		if s.d.Items[i].Unread {
			s.d.Items[i].Unread = false
			changed = true
		}
	}

	if !changed {
		return false, nil
	}

	if err := s.saveLocked(); err != nil {
		s.d.Items = old

		return false, err
	}

	return true, nil
}

func (s *Store) DeleteItem(id, dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	old := s.d.Items

	var kept []Item

	for _, it := range old {
		if it.ID != id || it.Dir != dir {
			kept = append(kept, it)
		}
	}

	s.d.Items = kept
	if err := s.saveLocked(); err != nil {
		s.d.Items = old

		return err
	}

	return nil
}

// ClearItems removes every item that is not in flight (sending or pending).
func (s *Store) ClearItems() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	old := s.d.Items

	var kept []Item

	for _, it := range old {
		if it.Status == StatusSending || it.Status == StatusPending {
			kept = append(kept, it)
		}
	}

	s.d.Items = kept
	if err := s.saveLocked(); err != nil {
		s.d.Items = old

		return err
	}

	return nil
}

func (s *Store) applyDefaults(defaults Settings) {
	if s.d.Settings.Name == "" {
		s.d.Settings.Name = defaults.Name
	}

	if s.d.Settings.Port == 0 {
		s.d.Settings.Port = defaults.Port
	}

	if s.d.Settings.ReceiveDir == "" {
		s.d.Settings.ReceiveDir = defaults.ReceiveDir
	}
}

func (s *Store) failInterrupted() {
	for i := range s.d.Items {
		it := &s.d.Items[i]

		if it.Dir == DirOut && (it.Status == StatusSending || it.Status == StatusPending) {
			it.Status, it.Error = StatusFailed, "interrupted by app restart"
		}
	}
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(&s.d, "", "  ")
	if err != nil {
		return fmt.Errorf("encode-store: %w", err)
	}

	if err = os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create-store-dir: %w", err)
	}

	tmp := s.path + ".tmp"

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open-store-tmp: %w", err)
	}

	if _, err = f.Write(b); err != nil {
		f.Close()

		return fmt.Errorf("write-store: %w", err)
	}

	if err = f.Sync(); err != nil {
		f.Close()

		return fmt.Errorf("sync-store: %w", err)
	}

	if err = f.Close(); err != nil {
		return fmt.Errorf("close-store: %w", err)
	}

	if err = os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("rename-store: %w", err)
	}

	return nil
}
