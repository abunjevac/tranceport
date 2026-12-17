// Package node implements the tranceport peer: HTTPS server, pinned-key client,
// pairing and transfers.
package node

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
	"tranceport/internal/identity"
	"tranceport/internal/store"
)

const (
	ProtocolVersion = 1
	DefaultPort     = 48200
)

// Hooks lets the UI layer observe node activity. All fields are optional.
type Hooks struct {
	Changed  func()
	Progress func(id string, done, total int64)
	Received func(it store.Item) // an incoming item was durably saved
}

type Node struct {
	id    *identity.Identity
	st    *store.Store
	hooks Hooks

	Candidates    func(id string) []string // extra (e.g. mDNS-discovered) address hints for a device ID
	PairWindowTTL time.Duration            // how long an opened pairing window lasts

	srv      *http.Server
	listener net.Listener
	conns    *connRegistry
	pairLim  *limiter

	mu       sync.Mutex
	window   pairWindow
	sessions map[string]*session // receiver side
	outgoing map[string]*OutPair // initiator side
	active   map[string]struct{} // in-flight incoming uploads (peer+id)
	cancels  map[string]context.CancelFunc
	reached  map[string]bool // peers whose last probe succeeded
}

func New(id *identity.Identity, st *store.Store, hooks Hooks) *Node {
	return &Node{
		id: id, st: st, hooks: hooks,
		PairWindowTTL: 2 * time.Minute,
		conns:         newConnRegistry(),
		pairLim:       newLimiter(30, 10),
		sessions:      map[string]*session{},
		outgoing:      map[string]*OutPair{},
		reached:       map[string]bool{},
		active:        map[string]struct{}{},
		cancels:       map[string]context.CancelFunc{},
	}
}

// ID returns this device's ID.
func (n *Node) ID() string { return n.id.ID }

func fpOfRaw(raw [][]byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("peer presented no certificate")
	}

	c, err := x509.ParseCertificate(raw[0])
	if err != nil {
		return "", fmt.Errorf("parse-certificate: %w", err)
	}

	return identity.Fingerprint(c), nil
}

// ErrPinMismatch means the remote key is not the one we expected.
var ErrPinMismatch = errors.New("device presented a different key than the paired one (it must be paired again)")

// Forget revokes trust in a peer immediately: removes it, closes its live
// connections, cancels our transfers to it, and best-effort tells it to drop us.
func (n *Node) Forget(peerID string) error {
	p, ok := n.st.Peer(peerID)
	if !ok {
		return nil
	}

	// notify first (needs our pin); ignore failures
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = n.notifyUnpair(ctx, p)

	cancel()

	if err := n.st.RemovePeer(peerID); err != nil {
		return fmt.Errorf("remove-peer: %w", err)
	}

	n.conns.closeAll(peerID)
	n.cancelPeerTransfers(peerID)
	n.changed()

	return nil
}

// Start begins serving HTTPS on addr (e.g. ":48200") and returns the bound address.
func (n *Node) Start(addr string) (string, error) {
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("cannot listen on %s: %w", addr, err)
	}

	cfg := &tls.Config{
		Certificates: []tls.Certificate{n.id.Cert},
		MinVersion:   tls.VersionTLS13,
		// Clients must present a key (proving possession in the handshake). Whether that
		// key is trusted is decided per request against the live paired-device list.
		ClientAuth: tls.RequireAnyClientCert,
	}
	n.listener = l

	n.srv = &http.Server{
		Handler:           n.routes(),
		TLSConfig:         cfg,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		ConnContext:       func(ctx context.Context, c net.Conn) context.Context { return context.WithValue(ctx, connKey{}, c) },
		ConnState: func(c net.Conn, s http.ConnState) {
			if s == http.StateClosed || s == http.StateHijacked {
				n.conns.remove(c)
			}
		},
	}

	go func() { _ = n.srv.Serve(tls.NewListener(l, cfg)) }()

	return l.Addr().String(), nil
}

func (n *Node) Close() {
	if n.srv != nil {
		n.srv.Close()
	}
}

func (n *Node) changed() {
	if n.hooks.Changed != nil {
		n.hooks.Changed()
	}
}

func (n *Node) received(it store.Item) {
	if n.hooks.Received != nil {
		n.hooks.Received(it)
	}
}

func (n *Node) progress(id string, done, total int64) {
	if n.hooks.Progress != nil {
		n.hooks.Progress(id, done, total)
	}
}

func (n *Node) cancelPeerTransfers(peerID string) {
	for _, it := range n.st.Items() {
		if it.Dir == store.DirOut && it.PeerID == peerID {
			n.Cancel(it.ID)
		}
	}
}

func (n *Node) notifyUnpair(ctx context.Context, p store.Peer) error {
	addr, err := n.resolve(ctx, p)
	if err != nil {
		return err
	}

	return n.doJSON(ctx, n.pinnedClient(addr, p.ID), http.MethodPost, "/v1/unpair", nil, nil)
}

// connRegistry tracks live server connections per authenticated peer so Forget can cut them.
type connRegistry struct {
	mu sync.Mutex
	m  map[string]map[net.Conn]struct{}
}

type connKey struct{}

func newConnRegistry() *connRegistry { return &connRegistry{m: map[string]map[net.Conn]struct{}{}} }

func (r *connRegistry) add(fp string, c net.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.m[fp] == nil {
		r.m[fp] = map[net.Conn]struct{}{}
	}

	r.m[fp][c] = struct{}{}
}

func (r *connRegistry) remove(c net.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for fp, set := range r.m {
		delete(set, c)

		if len(set) == 0 {
			delete(r.m, fp)
		}
	}
}

func (r *connRegistry) closeAll(fp string) {
	r.mu.Lock()
	set := r.m[fp]

	delete(r.m, fp)
	r.mu.Unlock()

	for c := range set {
		c.Close()
	}
}
