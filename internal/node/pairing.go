package node

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"tranceport/internal/store"
)

// Pairing uses explicit full SHA-256 public-key fingerprint verification: no
// reviewed PAKE library exists for Go, so the six-digit flow is pending (see README).
const (
	maxPairAttempts = 5
	sessionTTL      = 3 * time.Minute

	SessionPending  = "pending"  // waiting for receiver's user
	SessionAccepted = "accepted" // receiver's user accepted, waiting for initiator
	SessionRejected = "rejected"
	SessionDone     = "done"
)

type pairWindow struct {
	open     bool
	expires  time.Time
	attempts int
}

type session struct {
	id      string
	fp      string // initiator key, taken from its TLS handshake
	name    string
	addr    string
	port    int
	created time.Time
	status  string
}

// PairingView is the receiver-side pairing state shown in the UI.
type PairingView struct {
	WindowOpen   bool           `json:"windowOpen"`
	ExpiresAt    time.Time      `json:"expiresAt"`
	AttemptsLeft int            `json:"attemptsLeft"`
	Incoming     []IncomingView `json:"incoming"`
}

// IncomingView is one pairing request waiting for the local user.
type IncomingView struct {
	SessionID   string `json:"sessionId"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	Addr        string `json:"addr"`
	Status      string `json:"status"`
}

func (n *Node) expireLocked() {
	now := time.Now()

	if n.window.open && now.After(n.window.expires) {
		n.window = pairWindow{}
	}

	for id, s := range n.sessions {
		if now.Sub(s.created) > sessionTTL || s.status == SessionDone || s.status == SessionRejected && now.Sub(s.created) > 30*time.Second {
			delete(n.sessions, id)
		}
	}
}

// OpenPairingWindow starts a short-lived, single-use window accepting pairing requests.
func (n *Node) OpenPairingWindow() {
	n.mu.Lock()
	n.window = pairWindow{open: true, expires: time.Now().Add(n.PairWindowTTL)}

	n.mu.Unlock()

	time.AfterFunc(n.PairWindowTTL+50*time.Millisecond, n.changed)
	n.changed()
}

func (n *Node) ClosePairingWindow() {
	n.mu.Lock()
	n.window = pairWindow{}

	n.mu.Unlock()

	n.changed()
}

func (n *Node) PairingView() PairingView {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.expireLocked()

	v := PairingView{Incoming: []IncomingView{}}

	if n.window.open {
		v.WindowOpen = true
		v.ExpiresAt = n.window.expires
		v.AttemptsLeft = maxPairAttempts - n.window.attempts
	}

	for _, s := range n.sessions {
		v.Incoming = append(v.Incoming, IncomingView{SessionID: s.id, Name: s.name, Fingerprint: s.fp, Addr: s.addr, Status: s.status})
	}

	sort.Slice(v.Incoming, func(i, j int) bool { return v.Incoming[i].SessionID < v.Incoming[j].SessionID })

	return v
}

// RespondPairing records the local user's decision about an incoming request.
func (n *Node) RespondPairing(id string, accept bool) error {
	n.mu.Lock()
	n.expireLocked()

	s := n.sessions[id]

	if s == nil || s.status != SessionPending {
		n.mu.Unlock()

		return errors.New("pairing request expired or already handled")
	}

	if accept {
		s.status = SessionAccepted
	} else {
		s.status = SessionRejected
	}
	n.mu.Unlock()

	n.changed()

	return nil
}

func randomID(nbytes int) string {
	b := make([]byte, nbytes)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}

	return hex.EncodeToString(b)
}

type pairReq struct {
	Name string `json:"name"`
	Port int    `json:"port"`
}

type pairResp struct {
	Session string `json:"session"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version int    `json:"version"`
}

func (n *Node) handlePairRequest(w http.ResponseWriter, r *http.Request) {
	fp := peerFP(r)

	var req pairReq

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")

		return
	}

	if fp == n.id.ID || n.st.IsPaired(fp) {
		writeErr(w, http.StatusConflict, "already paired")

		return
	}

	resp, status, msg := n.admitPairRequest(fp, req, r.RemoteAddr)
	if msg != "" {
		writeErr(w, status, msg)

		return
	}

	writeJSON(w, http.StatusOK, resp)
	n.changed()
}

// admitPairRequest applies the window rules and records a pending session; msg is set on refusal.
func (n *Node) admitPairRequest(fp string, req pairReq, remote string) (pairResp, int, string) {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.expireLocked()

	resp := pairResp{ID: n.id.ID, Name: n.st.Settings().Name, Version: ProtocolVersion}

	if !n.window.open {
		return resp, http.StatusForbidden, "pairing is not open on this device"
	}

	for _, s := range n.sessions {
		if s.fp == fp && s.status != SessionRejected {
			resp.Session = s.id

			return resp, http.StatusOK, ""
		}
	}

	if n.window.attempts >= maxPairAttempts {
		n.window = pairWindow{}

		return resp, http.StatusTooManyRequests, "too many pairing attempts; reopen pairing on this device"
	}

	n.window.attempts++

	host, _, _ := net.SplitHostPort(remote)
	addr := ""

	if req.Port > 0 && req.Port < 65536 {
		addr = net.JoinHostPort(host, strconv.Itoa(req.Port))
	}

	s := &session{id: randomID(16), fp: fp, name: cleanName(req.Name), addr: addr, port: req.Port, created: time.Now(), status: SessionPending}
	n.sessions[s.id] = s
	resp.Session = s.id

	return resp, http.StatusOK, ""
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}

		return r
	}, s)

	if len(s) > 64 {
		s = strings.ToValidUTF8(s[:64], "")
	}

	if strings.TrimSpace(s) == "" {
		return "Unnamed device"
	}

	return s
}

// ownedSession returns the session if the caller's key created it.
func (n *Node) ownedSession(r *http.Request) *session {
	n.expireLocked()

	s := n.sessions[r.PathValue("id")]

	if s == nil || s.fp != peerFP(r) {
		return nil
	}

	return s
}

func (n *Node) handlePairStatus(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	s := n.ownedSession(r)

	if s == nil {
		n.mu.Unlock()
		writeErr(w, http.StatusNotFound, "no such pairing session")

		return
	}

	status := s.status

	n.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}

func (n *Node) handlePairConfirm(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	s := n.ownedSession(r)

	if s == nil || s.status != SessionAccepted {
		n.mu.Unlock()
		writeErr(w, http.StatusConflict, "pairing was not accepted on this device")

		return
	}

	peer := store.Peer{ID: s.fp, Name: s.name, PairedAt: time.Now()}

	if s.addr != "" {
		peer.Addrs = []string{s.addr}
	}

	if err := n.st.AddPeer(peer); err != nil {
		n.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "could not save pairing")

		return
	}

	s.status = SessionDone
	n.window = pairWindow{} // single use

	n.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]string{"status": SessionDone})
	n.changed()
}

// OutPair is an initiator-side pairing in progress.
type OutPair struct {
	SessionID   string `json:"sessionId"`
	Addr        string `json:"addr"`
	PeerID      string `json:"peerId"`
	PeerName    string `json:"peerName"`
	Fingerprint string `json:"fingerprint"` // peer key observed in the TLS handshake
	Status      string `json:"status"`
}

// PairStart contacts the first reachable candidate over provisional TLS and asks it to pair.
// The returned peer fingerprint is what the user must compare with the other screen.
func (n *Node) PairStart(ctx context.Context, addrs []string, port int) (OutPair, error) {
	var errs []string

	for _, addr := range addrs {
		op, err := n.pairStartOne(ctx, addr, port)
		if err == nil {
			return op, nil
		}

		errs = append(errs, fmt.Sprintf("%s: %v", addr, err))
	}

	return OutPair{}, fmt.Errorf("pair-start: could not reach the device (%s). %s", strings.Join(errs, "; "), reachHint)
}

const reachHint = "Check that tranceport is running on the other device, that it has Allow pairing open, and that its firewall allows the TCP port."

func (n *Node) pairStartOne(ctx context.Context, addr string, port int) (OutPair, error) {
	var observed string

	c := n.provisionalClient(addr, &observed)

	var resp pairResp

	body := pairReq{Name: n.st.Settings().Name, Port: port}
	if err := n.doJSON(ctx, c, http.MethodPost, "/pair/v1/request", body, &resp); err != nil {
		return OutPair{}, err
	}

	if observed == "" || observed != resp.ID {
		return OutPair{}, errors.New("device identity does not match its TLS key")
	}

	if n.st.IsPaired(observed) {
		return OutPair{}, errors.New("already paired with this device")
	}

	op := &OutPair{SessionID: resp.Session, Addr: addr, PeerID: observed, PeerName: cleanName(resp.Name), Fingerprint: observed, Status: SessionPending}

	n.mu.Lock()
	n.outgoing[op.SessionID] = op

	n.mu.Unlock()

	return *op, nil
}

func (n *Node) outPair(id string) (*OutPair, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	op := n.outgoing[id]

	if op == nil {
		return nil, errors.New("unknown pairing session")
	}

	return op, nil
}

// PairStatus polls the receiver; the connection is pinned to the key seen in PairStart.
func (n *Node) PairStatus(ctx context.Context, id string) (string, error) {
	op, err := n.outPair(id)
	if err != nil {
		return "", err
	}

	var resp struct {
		Status string `json:"status"`
	}

	if err := n.doJSON(ctx, n.pinnedClient(op.Addr, op.PeerID), http.MethodGet, "/pair/v1/session/"+id, nil, &resp); err != nil {
		return "", err
	}

	return resp.Status, nil
}

// PairConfirm is called after the user verified the fingerprints; it trusts the peer on success.
func (n *Node) PairConfirm(ctx context.Context, id string) error {
	op, err := n.outPair(id)
	if err != nil {
		return err
	}

	if err = n.doJSON(ctx, n.pinnedClient(op.Addr, op.PeerID), http.MethodPost, "/pair/v1/session/"+id+"/confirm", nil, nil); err != nil {
		return err
	}

	err = n.st.AddPeer(store.Peer{ID: op.PeerID, Name: op.PeerName, Addrs: []string{op.Addr}, PairedAt: time.Now()})
	if err != nil {
		return fmt.Errorf("pair-confirm: %w", err)
	}

	n.mu.Lock()
	delete(n.outgoing, id)
	n.mu.Unlock()

	n.changed()

	return nil
}

func (n *Node) PairCancel(id string) {
	n.mu.Lock()
	delete(n.outgoing, id)
	n.mu.Unlock()
}
