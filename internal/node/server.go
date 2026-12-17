package node

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"tranceport/internal/identity"
	"tranceport/internal/store"
)

type ctxKey int

const peerFPKey ctxKey = 1

const (
	maxTextBytes = 1 << 20  // largest accepted text message
	statusKey    = "status" // key of the status field in simple JSON replies
)

func (n *Node) routes() http.Handler {
	mux := http.NewServeMux()
	// Provisional (unpaired) endpoints: pairing only.
	mux.HandleFunc("POST /pair/v1/request", n.provisional(n.handlePairRequest))
	mux.HandleFunc("GET /pair/v1/session/{id}", n.provisional(n.handlePairStatus))
	mux.HandleFunc("POST /pair/v1/session/{id}/confirm", n.provisional(n.handlePairConfirm))
	// Application endpoints: paired peers only.
	mux.HandleFunc("GET /v1/hello", n.paired(n.handleHello))
	mux.HandleFunc("POST /v1/text", n.paired(n.handleText))
	mux.HandleFunc("PUT /v1/files/{id}", n.paired(n.handleFile))
	mux.HandleFunc("POST /v1/unpair", n.paired(n.handleUnpair))

	return mux
}

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) //nolint:errchkjson // v is always a plain JSON-serializable value
}

func writeErr(w http.ResponseWriter, code int, msg string) { writeJSON(w, code, apiError{msg}) }

func peerFP(r *http.Request) string {
	fp, _ := r.Context().Value(peerFPKey).(string)

	return fp
}

func (n *Node) fingerprintOf(r *http.Request) (string, bool) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return "", false
	}

	return identity.Fingerprint(r.TLS.PeerCertificates[0]), true
}

// paired wraps a handler so only currently paired keys get through.
func (n *Node) paired(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fp, ok := n.fingerprintOf(r)
		if !ok || !n.st.IsPaired(fp) {
			writeErr(w, http.StatusForbidden, "device is not paired")

			return
		}

		if c, ok := r.Context().Value(connKey{}).(net.Conn); ok {
			n.conns.add(fp, c)
		}

		h(w, r.WithContext(context.WithValue(r.Context(), peerFPKey, fp)))
	}
}

// provisional wraps pairing endpoints: any client key, rate limited.
func (n *Node) provisional(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fp, ok := n.fingerprintOf(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "client key required")

			return
		}

		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if i := strings.IndexByte(host, '%'); i >= 0 {
			host = host[:i]
		}

		if !n.pairLim.allow(host) || !n.pairLim.allow("*") {
			writeErr(w, http.StatusTooManyRequests, "too many pairing requests")

			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 4096)

		h(w, r.WithContext(context.WithValue(r.Context(), peerFPKey, fp)))
	}
}

func (n *Node) handleHello(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, helloResp{ID: n.id.ID, Name: n.st.Settings().Name, Version: ProtocolVersion})
}

type helloResp struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version int    `json:"version"`
}

func (n *Node) handleUnpair(w http.ResponseWriter, r *http.Request) {
	fp := peerFP(r)
	_ = n.st.RemovePeer(fp)

	writeJSON(w, 200, map[string]string{statusKey: "ok"})
	n.conns.closeAll(fp)
	n.changed()
}

type textReq struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}

	for _, r := range id {
		if r != '-' && r != '_' && !isASCIIAlnum(r) {
			return false
		}
	}

	return true
}

func isASCIIAlnum(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func (n *Node) handleText(w http.ResponseWriter, r *http.Request) {
	fp := peerFP(r)
	r.Body = http.MaxBytesReader(w, r.Body, maxTextBytes+4096)

	var req textReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !validID(req.ID) || len(req.Text) > maxTextBytes {
		writeErr(w, http.StatusBadRequest, "bad text message")

		return
	}

	if _, dup := n.st.Item(req.ID, store.DirIn, fp); dup {
		writeJSON(w, 200, map[string]string{statusKey: "duplicate"})

		return
	}

	peer, _ := n.st.Peer(fp)

	it := store.Item{
		ID: req.ID, PeerID: fp, PeerName: peer.Name, Dir: store.DirIn, Kind: store.KindText,
		Text: req.Text, Size: int64(len(req.Text)), Status: store.StatusDone, Time: time.Now(), Unread: true,
	}
	if err := n.st.PutItem(it); err != nil { // durable before ack
		writeErr(w, 500, "could not save message")

		return
	}

	writeJSON(w, 200, map[string]string{statusKey: "stored"})
	n.changed()
	n.received(it)
}

// fileReq is a validated incoming file upload request.
type fileReq struct {
	id   string
	sum  string // lowercase hex sha-256 announced by the sender
	name string
	size int64
}

// parseFileReq validates the upload headers, replying with an error when they are bad.
func parseFileReq(w http.ResponseWriter, r *http.Request) (fileReq, bool) {
	id := r.PathValue("id")

	if !validID(id) {
		writeErr(w, http.StatusBadRequest, "bad transfer id")

		return fileReq{}, false
	}

	sum := strings.ToLower(r.Header.Get("X-Tranceport-Sha256"))
	if b, err := hex.DecodeString(sum); err != nil || len(b) != sha256.Size {
		writeErr(w, http.StatusBadRequest, "bad sha256")

		return fileReq{}, false
	}

	name, err := url.PathUnescape(r.Header.Get("X-Tranceport-Name"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad file name")

		return fileReq{}, false
	}

	if r.ContentLength < 0 {
		writeErr(w, http.StatusLengthRequired, "content length required")

		return fileReq{}, false
	}

	return fileReq{id: id, sum: sum, name: name, size: r.ContentLength}, true
}

func (n *Node) handleFile(w http.ResponseWriter, r *http.Request) {
	fp := peerFP(r)

	fr, ok := parseFileReq(w, r)
	if !ok {
		return
	}

	if ex, dup := n.st.Item(fr.id, store.DirIn, fp); dup {
		if ex.SHA256 != fr.sum || ex.Size != fr.size {
			writeErr(w, http.StatusConflict, "transfer id reused with different content")

			return
		}

		writeJSON(w, http.StatusOK, map[string]string{statusKey: "duplicate"})

		return
	}

	key := fp + "/" + fr.id

	n.mu.Lock()
	if _, busy := n.active[key]; busy {
		n.mu.Unlock()
		writeErr(w, http.StatusConflict, "transfer already in progress")

		return
	}

	n.active[key] = struct{}{}

	n.mu.Unlock()
	defer func() { n.mu.Lock(); delete(n.active, key); n.mu.Unlock() }()

	tmp, ok := n.receiveToTemp(w, r, fp, fr)
	if !ok {
		return
	}

	n.commitFile(w, fp, fr, tmp)
}

// receiveToTemp streams the body into a temporary file and verifies size and checksum.
// On success the file is flushed and closed; on failure it is removed and an error is sent.
func (n *Node) receiveToTemp(w http.ResponseWriter, r *http.Request, fp string, fr fileReq) (string, bool) {
	partDir := filepath.Join(n.st.Settings().ReceiveDir, ".tranceport-partial")
	if err := os.MkdirAll(partDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "cannot create receive directory")

		return "", false
	}

	tmp := filepath.Join(partDir, fp[:12]+"-"+fr.id+".part")

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "cannot create temporary file")

		return "", false
	}

	fail := func(code int, msg string) (string, bool) {
		f.Close()
		os.Remove(tmp)
		writeErr(w, code, msg)

		return "", false
	}
	h := sha256.New()
	pr := &progressWriter{total: fr.size, report: func(d, t int64) { n.progress(fr.id, d, t) }}

	written, err := io.Copy(io.MultiWriter(f, h, pr), io.LimitReader(r.Body, fr.size+1))
	if err != nil {
		return fail(http.StatusInternalServerError, "transfer interrupted")
	}

	if written != fr.size {
		return fail(http.StatusUnprocessableEntity, fmt.Sprintf("size mismatch: expected %d bytes, got %d", fr.size, written))
	}

	if hex.EncodeToString(h.Sum(nil)) != fr.sum {
		return fail(http.StatusUnprocessableEntity, "checksum mismatch")
	}

	if err = f.Sync(); err != nil {
		return fail(http.StatusInternalServerError, "cannot flush file")
	}

	if err = f.Close(); err != nil {
		os.Remove(tmp)
		writeErr(w, http.StatusInternalServerError, "cannot close file")

		return "", false
	}

	return tmp, true
}

// commitFile moves a verified temporary file into the receive directory and records it.
func (n *Node) commitFile(w http.ResponseWriter, fp string, fr fileReq, tmp string) {
	final, err := reserveName(n.st.Settings().ReceiveDir, SafeFilename(fr.name))
	if err != nil {
		os.Remove(tmp)
		writeErr(w, http.StatusInternalServerError, "cannot choose file name")

		return
	}

	if err = os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		os.Remove(final)
		writeErr(w, http.StatusInternalServerError, "cannot save file")

		return
	}

	peer, _ := n.st.Peer(fp)

	it := store.Item{
		ID: fr.id, PeerID: fp, PeerName: peer.Name, Dir: store.DirIn, Kind: store.KindFile,
		Name: filepath.Base(final), Size: fr.size, SHA256: fr.sum, Path: final, Status: store.StatusDone, Time: time.Now(), Unread: true,
	}
	if err = n.st.PutItem(it); err != nil {
		os.Remove(final)
		writeErr(w, http.StatusInternalServerError, "cannot record file")

		return
	}

	writeJSON(w, http.StatusOK, map[string]string{statusKey: "stored"})
	n.changed()
	n.received(it)
}

type progressWriter struct {
	done, total int64
	last        time.Time
	report      func(done, total int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if now := time.Now(); now.Sub(p.last) > 100*time.Millisecond || p.done == p.total {
		p.last = now

		p.report(p.done, p.total)
	}

	return len(b), nil
}
