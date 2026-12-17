package node

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"tranceport/internal/store"
)

// newClient builds an HTTP client that always dials addr (the URL host is a placeholder,
// so IPv6 zones and DNS names need no URL escaping) and verifies the server key with verify.
func (n *Node) newClient(addr string, verify func(fp string) error) *http.Client {
	d := &net.Dialer{Timeout: 4 * time.Second}

	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp", addr)
		},
		TLSClientConfig: &tls.Config{
			Certificates:       []tls.Certificate{n.id.Cert},
			MinVersion:         tls.VersionTLS13,
			ServerName:         "tranceport",
			InsecureSkipVerify: true, //nolint:gosec // identity is checked by VerifyConnection against a pinned key
			// resumed sessions skip VerifyPeerCertificate, so the pin is checked in VerifyConnection
			SessionTicketsDisabled: true,
			VerifyConnection: func(cs tls.ConnectionState) error {
				raw := make([][]byte, 0, len(cs.PeerCertificates))
				for _, c := range cs.PeerCertificates {
					raw = append(raw, c.Raw)
				}

				fp, err := fpOfRaw(raw)
				if err != nil {
					return err
				}

				return verify(fp)
			},
		},
		TLSHandshakeTimeout: 5 * time.Second,
		DisableKeepAlives:   true,
	}

	return &http.Client{Transport: tr}
}

// pinnedClient only talks to a server presenting exactly the pinned key.
func (n *Node) pinnedClient(addr, pin string) *http.Client {
	return n.newClient(addr, func(fp string) error {
		if fp != pin {
			return ErrPinMismatch
		}

		return nil
	})
}

// provisionalClient accepts any key and records it; use for the pairing exchange only.
func (n *Node) provisionalClient(addr string, observed *string) *http.Client {
	var mu sync.Mutex

	return n.newClient(addr, func(fp string) error {
		mu.Lock()
		*observed = fp

		mu.Unlock()

		return nil
	})
}

func (n *Node) doJSON(ctx context.Context, c *http.Client, method, path string, in, out any) error {
	var body io.Reader = http.NoBody

	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode-request: %w", err)
		}

		body = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, "https://tranceport"+path, body)
	if err != nil {
		return fmt.Errorf("new-request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := c.Do(req)
	if err != nil {
		return friendlyNetErr(err)
	}
	defer resp.Body.Close()

	return decodeResp(resp, out)
}

func decodeResp(resp *http.Response, out any) error {
	if resp.StatusCode != http.StatusOK {
		var e apiError

		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)

		if e.Error == "" {
			e.Error = resp.Status
		}

		return errors.New(e.Error)
	}

	if out == nil {
		return nil
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("decode-response: %w", err)
	}

	return nil
}

func friendlyNetErr(err error) error {
	switch {
	case errors.Is(err, ErrPinMismatch):
		return ErrPinMismatch
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("timed out")
	}

	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return errors.New("timed out")
	}

	if strings.Contains(err.Error(), "connection refused") {
		return errors.New("connection refused")
	}

	return err
}

// resolve finds a reachable address for a paired peer by probing every candidate
// concurrently with a key-pinned TLS handshake. Addresses are only hints.
func (n *Node) resolve(ctx context.Context, p store.Peer) (string, error) {
	cands := append([]string(nil), p.Addrs...)

	if n.Candidates != nil {
		cands = append(cands, n.Candidates(p.ID)...)
	}

	cands = dedupe(cands)

	if len(cands) == 0 {
		return "", errors.New("no known address for this device; add one under its address list or wait for discovery")
	}

	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)

	defer cancel()

	type result struct {
		addr string
		err  error
	}

	ch := make(chan result, len(cands))

	for _, a := range cands {
		go func() {
			var hello helloResp

			err := n.doJSON(ctx, n.pinnedClient(a, p.ID), http.MethodGet, "/v1/hello", nil, &hello)
			if err == nil && hello.ID != p.ID {
				err = ErrPinMismatch
			}

			ch <- result{a, err}
		}()
	}

	var errs []string

	for range cands {
		r := <-ch

		if r.err == nil {
			n.setReached(p.ID, true)
			n.promoteAddr(p, r.addr)

			return r.addr, nil
		}

		errs = append(errs, fmt.Sprintf("%s: %v", r.addr, r.err))
	}

	n.setReached(p.ID, false)

	return "", fmt.Errorf("cannot reach %s (%s). %s", p.Name, strings.Join(errs, "; "), reachHint)
}

func (n *Node) setReached(peerID string, ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.reached[peerID] = ok
}

func dedupe(in []string) []string {
	seen := map[string]bool{}

	var out []string

	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}

	return out
}

func (n *Node) promoteAddr(p store.Peer, addr string) {
	if len(p.Addrs) > 0 && p.Addrs[0] == addr {
		return
	}

	addrs := []string{addr}

	for _, a := range p.Addrs {
		if a != addr && len(addrs) < 5 {
			addrs = append(addrs, a)
		}
	}

	_ = n.st.UpdatePeerAddrs(p.ID, addrs)
}

// Ping checks reachability of a paired peer and returns the address that worked.
func (n *Node) Ping(ctx context.Context, peerID string) (string, error) {
	p, ok := n.st.Peer(peerID)
	if !ok {
		return "", errors.New("device is not paired")
	}

	return n.resolve(ctx, p)
}

// Reachable reports whether the last probe of a paired peer succeeded.
func (n *Node) Reachable(peerID string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()

	return n.reached[peerID]
}

// AddPeerAddr adds a manual address hint to a paired peer.
func (n *Node) AddPeerAddr(peerID, addr string) error {
	p, ok := n.st.Peer(peerID)
	if !ok {
		return errors.New("device is not paired")
	}

	if err := n.st.UpdatePeerAddrs(peerID, dedupe(append([]string{addr}, p.Addrs...))); err != nil {
		return fmt.Errorf("update-peer-addrs: %w", err)
	}

	return nil
}

// QueueText persists an outgoing text item and starts sending it.
func (n *Node) QueueText(peerID, text string) (store.Item, error) {
	p, ok := n.st.Peer(peerID)
	if !ok {
		return store.Item{}, errors.New("device is not paired")
	}

	if len(text) > maxTextBytes {
		return store.Item{}, errors.New("text is too large (1 MiB max)")
	}

	it := store.Item{
		ID: randomID(12), PeerID: peerID, PeerName: p.Name, Dir: store.DirOut, Kind: store.KindText,
		Text: text, Size: int64(len(text)), Status: store.StatusPending, Time: time.Now(),
	}

	return it, n.queue(it)
}

// QueueFile persists an outgoing file item and starts sending it.
func (n *Node) QueueFile(peerID, path string) (store.Item, error) {
	p, ok := n.st.Peer(peerID)
	if !ok {
		return store.Item{}, errors.New("device is not paired")
	}

	fi, err := os.Stat(path)
	if err != nil {
		return store.Item{}, fmt.Errorf("queue-file: %w", err)
	}

	if !fi.Mode().IsRegular() {
		return store.Item{}, fmt.Errorf("%s is not a regular file (folders are not supported yet)", filepath.Base(path))
	}

	it := store.Item{
		ID: randomID(12), PeerID: peerID, PeerName: p.Name, Dir: store.DirOut, Kind: store.KindFile,
		Name: filepath.Base(path), Path: path, Size: fi.Size(), Status: store.StatusPending, Time: time.Now(),
	}

	return it, n.queue(it)
}

func (n *Node) queue(it store.Item) error {
	if err := n.st.PutItem(it); err != nil {
		return fmt.Errorf("put-item: %w", err)
	}

	n.start(it.ID)

	return nil
}

// Retry re-sends a failed or canceled outgoing item under its original ID.
func (n *Node) Retry(id string) error {
	it, ok := n.st.Item(id, store.DirOut, "")
	if !ok {
		return errors.New("unknown transfer")
	}

	if it.Status != store.StatusFailed && it.Status != store.StatusCanceled {
		return errors.New("transfer is not failed")
	}

	it.Status, it.Error = store.StatusPending, ""
	if err := n.st.PutItem(it); err != nil {
		return fmt.Errorf("put-item: %w", err)
	}

	n.start(id)

	return nil
}

// Cancel aborts an in-flight outgoing transfer.
func (n *Node) Cancel(id string) {
	n.mu.Lock()
	cancel := n.cancels[id]

	n.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (n *Node) start(id string) {
	ctx, cancel := context.WithCancel(context.Background())

	n.mu.Lock()
	n.cancels[id] = cancel

	n.mu.Unlock()

	go func() {
		defer cancel()

		err := n.send(ctx, id)

		n.mu.Lock()
		delete(n.cancels, id)
		n.mu.Unlock()

		n.finish(id, err)
	}()
}

func (n *Node) finish(id string, err error) {
	it, ok := n.st.Item(id, store.DirOut, "")
	if !ok {
		return
	}

	switch {
	case err == nil:
		it.Status, it.Error = store.StatusDone, ""
	case errors.Is(err, context.Canceled):
		it.Status, it.Error = store.StatusCanceled, "canceled"
	default:
		it.Status, it.Error = store.StatusFailed, err.Error()
	}

	_ = n.st.PutItem(it)

	n.changed()
}

func (n *Node) send(ctx context.Context, id string) error {
	it, ok := n.st.Item(id, store.DirOut, "")
	if !ok {
		return errors.New("unknown transfer")
	}

	p, ok := n.st.Peer(it.PeerID)
	if !ok {
		return errors.New("device is no longer paired")
	}

	it.Status = store.StatusSending
	if err := n.st.PutItem(it); err != nil {
		return fmt.Errorf("put-item: %w", err)
	}

	n.changed()

	if it.Kind == store.KindText {
		addr, err := n.resolve(ctx, p)
		if err != nil {
			return err
		}

		return n.doJSON(ctx, n.pinnedClient(addr, p.ID), http.MethodPost, "/v1/text", textReq{ID: it.ID, Text: it.Text}, nil)
	}

	return n.sendFile(ctx, it, p)
}

func (n *Node) sendFile(ctx context.Context, it store.Item, p store.Peer) error {
	f, err := os.Open(it.Path)
	if err != nil {
		return fmt.Errorf("send-file: %w", err)
	}
	defer f.Close()

	if err = n.hashFile(ctx, &it, f); err != nil {
		return err
	}

	addr, err := n.resolve(ctx, p)
	if err != nil {
		return err
	}

	var body io.Reader = http.NoBody

	if it.Size > 0 {
		body = &countReader{r: &ctxReader{ctx.Err, f}, total: it.Size, report: func(d, t int64) { n.progress(it.ID, d, t) }}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "https://tranceport/v1/files/"+it.ID, body)
	if err != nil {
		return fmt.Errorf("new-request: %w", err)
	}

	req.ContentLength = it.Size

	req.Header.Set("X-Tranceport-Name", url.PathEscape(it.Name))
	req.Header.Set("X-Tranceport-Sha256", it.SHA256)
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := n.pinnedClient(addr, p.ID).Do(req)
	if err != nil {
		return friendlyNetErr(err)
	}
	defer resp.Body.Close()

	return decodeResp(resp, nil)
}

// hashFile fills in the size and checksum of it, persists it and rewinds f for sending.
func (n *Node) hashFile(ctx context.Context, it *store.Item, f *os.File) error {
	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat-file: %w", err)
	}

	h := sha256.New()

	if _, err = io.Copy(h, &ctxReader{ctx.Err, f}); err != nil {
		return fmt.Errorf("send-file: hashing: %w", err)
	}

	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek-file: %w", err)
	}

	it.Size, it.SHA256 = fi.Size(), hex.EncodeToString(h.Sum(nil))

	if err = n.st.PutItem(*it); err != nil {
		return fmt.Errorf("put-item: %w", err)
	}

	return nil
}

// ctxReader fails reads once the context behind err is done.
type ctxReader struct {
	err func() error
	r   io.Reader
}

func (c *ctxReader) Read(b []byte) (int, error) {
	if err := c.err(); err != nil {
		return 0, err
	}

	return c.r.Read(b) //nolint:wrapcheck // io.EOF must pass through unwrapped
}

type countReader struct {
	r           io.Reader
	done, total int64
	last        time.Time
	report      func(done, total int64)
}

func (c *countReader) Read(b []byte) (int, error) {
	k, err := c.r.Read(b)
	c.done += int64(k)

	if now := time.Now(); now.Sub(c.last) > 100*time.Millisecond || c.done == c.total {
		c.last = now

		c.report(c.done, c.total)
	}

	return k, err //nolint:wrapcheck // io.EOF must pass through unwrapped
}
