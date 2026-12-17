package node

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tranceport/internal/identity"
	"tranceport/internal/store"
)

type dev struct {
	n    *Node
	st   *store.Store
	id   *identity.Identity
	addr string
	dir  string
}

func newDev(t *testing.T, name string) *dev {
	t.Helper()

	root := t.TempDir()

	id, err := identity.LoadOrCreate(filepath.Join(root, "id"))
	if err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(root, "state.json"), store.Settings{Name: name, Port: 1, ReceiveDir: filepath.Join(root, "recv")})
	if err != nil {
		t.Fatal(err)
	}

	n := New(id, st, Hooks{})

	addr, err := n.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(n.Close)

	return &dev{n: n, st: st, id: id, addr: addr, dir: root}
}

func pair(t *testing.T, a, b *dev) {
	t.Helper()

	a.n.OpenPairingWindow()

	op, err := b.n.PairStart(context.Background(), []string{a.addr}, 1)
	if err != nil {
		t.Fatal(err)
	}

	if op.Fingerprint != a.id.ID {
		t.Fatalf("initiator saw fingerprint %s, want %s", op.Fingerprint, a.id.ID)
	}

	in := a.n.PairingView().Incoming

	if len(in) != 1 || in[0].Fingerprint != b.id.ID {
		t.Fatalf("receiver view wrong: %+v", in)
	}

	if err := a.n.RespondPairing(in[0].SessionID, true); err != nil {
		t.Fatal(err)
	}

	if err := b.n.PairConfirm(context.Background(), op.SessionID); err != nil {
		t.Fatal(err)
	}

	if !a.st.IsPaired(b.id.ID) || !b.st.IsPaired(a.id.ID) {
		t.Fatal("both sides must trust each other after pairing")
	}
}

func pairedDevs(t *testing.T) (*dev, *dev) {
	t.Helper()

	a, b := newDev(t, "A"), newDev(t, "B")

	pair(t, a, b)
	// the receiver only knows an address hint; give both a reliable one
	_ = a.n.AddPeerAddr(b.id.ID, b.addr)
	_ = b.n.AddPeerAddr(a.id.ID, a.addr)

	return a, b
}

func waitItem(t *testing.T, st *store.Store, id, dir string) store.Item {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)

	for time.Now().Before(deadline) {
		it, ok := st.Item(id, dir, "")
		if ok && it.Status != store.StatusPending && it.Status != store.StatusSending {
			return it
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatal("timed out waiting for transfer")

	return store.Item{}
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return p
}

func sendFile(t *testing.T, from, to *dev, path string) store.Item {
	t.Helper()

	it, err := from.n.QueueFile(to.id.ID, path)
	if err != nil {
		t.Fatal(err)
	}

	return waitItem(t, from.st, it.ID, store.DirOut)
}

func TestTextBothDirections(t *testing.T) {
	a, b := pairedDevs(t)

	for _, tc := range []struct{ from, to *dev }{{a, b}, {b, a}} {
		it, err := tc.from.n.QueueText(tc.to.id.ID, "<b>hello</b> ünï")
		if err != nil {
			t.Fatal(err)
		}

		if got := waitItem(t, tc.from.st, it.ID, store.DirOut); got.Status != store.StatusDone {
			t.Fatalf("send failed: %+v", got)
		}

		in, ok := tc.to.st.Item(it.ID, store.DirIn, "")
		if !ok || in.Text != "<b>hello</b> ünï" {
			t.Fatalf("received %+v", in)
		}
	}
}

func TestFileEdgeCases(t *testing.T) {
	a, b := pairedDevs(t)

	cases := map[string][]byte{
		"zero.bin":            {},
		"naïve résumé 日本.txt": []byte("unicode"),
		"with space.txt":      []byte("space"),
	}

	for name, data := range cases {
		it := sendFile(t, a, b, writeTemp(t, name, data))

		if it.Status != store.StatusDone {
			t.Fatalf("%s: %+v", name, it)
		}

		in := waitIn(t, b.st, it.ID)

		got, err := os.ReadFile(in.Path)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("%s: content mismatch (%v)", name, err)
		}

		if in.Name != name {
			t.Fatalf("saved name %q, want %q", in.Name, name)
		}
	}

	// duplicate names must not overwrite
	p1 := writeTemp(t, "dup.txt", []byte("one"))
	p2 := writeTemp(t, "dup.txt", []byte("two"))
	i1, i2 := sendFile(t, a, b, p1), sendFile(t, a, b, p2)
	r1, r2 := waitIn(t, b.st, i1.ID), waitIn(t, b.st, i2.ID)

	if r1.Path == r2.Path {
		t.Fatal("duplicate name overwrote the first file")
	}

	c1, _ := os.ReadFile(r1.Path)
	c2, _ := os.ReadFile(r2.Path)

	if string(c1) != "one" || string(c2) != "two" {
		t.Fatalf("contents %q %q", c1, c2)
	}
}

func waitIn(t *testing.T, st *store.Store, id string) store.Item {
	t.Helper()

	it, ok := st.Item(id, store.DirIn, "")
	if !ok {
		t.Fatal("incoming item missing")
	}

	return it
}

func rawPut(t *testing.T, d *dev, peer *dev, id, sum string, size int, body io.Reader, cancelAfter int) (*http.Response, error) {
	t.Helper()

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPut, "https://tranceport/v1/files/"+id, body)
	req.ContentLength = int64(size)

	req.Header.Set("X-Tranceport-Name", "x.bin")
	req.Header.Set("X-Tranceport-Sha256", sum)

	_ = cancelAfter

	return d.n.pinnedClient(peer.addr, peer.id.ID).Do(req)
}

func sumHex(b []byte) string {
	s := sha256.Sum256(b)

	return hex.EncodeToString(s[:])
}

func noPartials(t *testing.T, d *dev) {
	t.Helper()

	entries, _ := os.ReadDir(filepath.Join(d.st.Settings().ReceiveDir, ".tranceport-partial"))

	if len(entries) != 0 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestInvalidChecksumAndSize(t *testing.T) {
	a, b := pairedDevs(t)
	data := []byte("payload")

	resp, err := rawPut(t, a, b, "bad1", sumHex([]byte("other")), len(data), bytes.NewReader(data), 0)
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode == 200 {
		t.Fatal("bad checksum accepted")
	}

	// advertised size larger than the body: client errors, server must not finalize
	resp, err = rawPut(t, a, b, "bad2", sumHex(data), len(data)+10, bytes.NewReader(data), 0)
	if err == nil {
		resp.Body.Close()
	}

	if _, ok := b.st.Item("bad1", store.DirIn, ""); ok {
		t.Fatal("failed transfer appeared in inbox")
	}

	if _, ok := b.st.Item("bad2", store.DirIn, ""); ok {
		t.Fatal("failed transfer appeared in inbox")
	}

	noPartials(t, b)
}

type breakingReader struct {
	data []byte
	sent bool
}

func (r *breakingReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true

		return copy(p, r.data), nil
	}

	return 0, io.ErrUnexpectedEOF
}

func TestInterruptedTransfer(t *testing.T) {
	a, b := pairedDevs(t)
	data := bytes.Repeat([]byte("x"), 1000)

	resp, err := rawPut(t, a, b, "intr", sumHex(data), 5000, &breakingReader{data: data}, 0)
	if err == nil {
		resp.Body.Close()
	}

	time.Sleep(200 * time.Millisecond)

	if _, ok := b.st.Item("intr", store.DirIn, ""); ok {
		t.Fatal("interrupted transfer appeared in inbox")
	}

	noPartials(t, b)
}

func TestRetryAfterLostAckIsIdempotent(t *testing.T) {
	a, b := pairedDevs(t)
	data := []byte("once")
	sum := sumHex(data)

	for i := 0; i < 2; i++ { // second call = retry after a lost acknowledgment
		resp, err := rawPut(t, a, b, "same-id", sum, len(data), bytes.NewReader(data), 0)
		if err != nil {
			t.Fatal(err)
		}

		resp.Body.Close()

		if resp.StatusCode != 200 {
			t.Fatalf("attempt %d: %s", i, resp.Status)
		}
	}

	var n int

	for _, it := range b.st.Items() {
		if it.ID == "same-id" {
			n++
		}
	}

	if n != 1 {
		t.Fatalf("got %d inbox items, want 1", n)
	}

	entries, _ := os.ReadDir(b.st.Settings().ReceiveDir)
	files := 0

	for _, e := range entries {
		if !e.IsDir() {
			files++
		}
	}

	if files != 1 {
		t.Fatalf("got %d files, want 1", files)
	}

	// same id, different content must be refused
	other := []byte("different")

	resp, _ := rawPut(t, a, b, "same-id", sumHex(other), len(other), bytes.NewReader(other), 0)

	if resp != nil {
		resp.Body.Close()

		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("id reuse status %d", resp.StatusCode)
		}
	}
}

func TestSenderRetryAfterFailure(t *testing.T) {
	a, b := pairedDevs(t)

	b.n.Close() // peer down

	it, err := a.n.QueueText(b.id.ID, "later")
	if err != nil {
		t.Fatal(err)
	}

	got := waitItem(t, a.st, it.ID, store.DirOut)

	if got.Status != store.StatusFailed || !strings.Contains(got.Error, "cannot reach") {
		t.Fatalf("want failed with reachability error, got %+v", got)
	}

	if _, ok := b.st.Item(it.ID, store.DirIn, ""); ok {
		t.Fatal("failed transfer shows as received")
	}
}

func TestUnpairedClientRejected(t *testing.T) {
	a, b := newDev(t, "A"), newDev(t, "B")

	// B is not paired with A: build a client that pins A and calls an app endpoint
	c := b.n.pinnedClient(a.addr, a.id.ID)

	resp, err := c.Get("https://tranceport/v1/hello")
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unpaired client got %d", resp.StatusCode)
	}

	for _, path := range []string{"/v1/text", "/v1/files/x"} {
		req, _ := http.NewRequest(http.MethodPost, "https://tranceport"+path, strings.NewReader("{}"))

		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}

		r.Body.Close()

		if r.StatusCode == 200 {
			t.Fatalf("%s reachable by unpaired client", path)
		}
	}
}

func TestClientWithoutCertRejected(t *testing.T) {
	a := newDev(t, "A")
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}

	if resp, err := c.Get("https://" + a.addr + "/v1/hello"); err == nil {
		resp.Body.Close()
		t.Fatal("connection without client key must fail")
	}
}

func TestWrongServerKeyRejected(t *testing.T) {
	a, b := pairedDevs(t)
	imposter := newDev(t, "imposter")

	// point A's record of B at the imposter's address
	if err := a.st.UpdatePeerAddrs(b.id.ID, []string{imposter.addr}); err != nil {
		t.Fatal(err)
	}

	_, err := a.n.Ping(context.Background(), b.id.ID)
	if err == nil || !strings.Contains(err.Error(), "different key") {
		t.Fatalf("want pin mismatch, got %v", err)
	}
}

func TestPairingWindowRules(t *testing.T) {
	a, b := newDev(t, "A"), newDev(t, "B")
	ctx := context.Background()

	if _, err := b.n.PairStart(ctx, []string{a.addr}, 1); err == nil || !strings.Contains(err.Error(), "not open") {
		t.Fatalf("closed window must refuse, got %v", err)
	}

	// expiry
	a.n.PairWindowTTL = 50 * time.Millisecond

	a.n.OpenPairingWindow()
	time.Sleep(120 * time.Millisecond)

	if _, err := b.n.PairStart(ctx, []string{a.addr}, 1); err == nil {
		t.Fatal("expired window accepted a request")
	}

	// attempts: 5 per window
	a.n.PairWindowTTL = time.Minute

	a.n.OpenPairingWindow()

	for i := 0; i < maxPairAttempts; i++ {
		c := newDev(t, "C") // a fresh key per attempt
		if _, err := c.n.PairStart(ctx, []string{a.addr}, 1); err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}

	if _, err := newDev(t, "late").n.PairStart(ctx, []string{a.addr}, 1); err == nil {
		t.Fatal("sixth attempt accepted")
	}
}

func TestPairingSingleUse(t *testing.T) {
	a, b := newDev(t, "A"), newDev(t, "B")

	pair(t, a, b)

	// window closed after success: a third device cannot reuse it
	if _, err := newDev(t, "C").n.PairStart(context.Background(), []string{a.addr}, 1); err == nil {
		t.Fatal("window reusable after successful pairing")
	}
}

func TestPairingNeedsReceiverAccept(t *testing.T) {
	a, b := newDev(t, "A"), newDev(t, "B")

	a.n.OpenPairingWindow()

	op, err := b.n.PairStart(context.Background(), []string{a.addr}, 1)
	if err != nil {
		t.Fatal(err)
	}

	if err := b.n.PairConfirm(context.Background(), op.SessionID); err == nil {
		t.Fatal("confirm without receiver acceptance succeeded")
	}

	if a.st.IsPaired(b.id.ID) || b.st.IsPaired(a.id.ID) {
		t.Fatal("trust established without acceptance")
	}
}

// A relay terminates TLS twice. Each side sees the relay's key, never the other
// device's, so the fingerprints the two users compare cannot match, and a confirm
// over a connection pinned to the real key fails.
func TestRelayedPairingExposesDifferentFingerprints(t *testing.T) {
	a, b := newDev(t, "A"), newDev(t, "B")
	relay := newDev(t, "relay")

	a.n.OpenPairingWindow()
	relay.n.OpenPairingWindow()

	// B believes it talks to A but reaches the relay
	op, err := b.n.PairStart(context.Background(), []string{relay.addr}, 1)
	if err != nil {
		t.Fatal(err)
	}

	// the relay forwards to A with its own key
	rop, err := relay.n.PairStart(context.Background(), []string{a.addr}, 1)
	if err != nil {
		t.Fatal(err)
	}

	bShowsPeer := op.Fingerprint // what B's user sees as "A"
	aShowsPeer := a.n.PairingView().Incoming[0].Fingerprint

	if bShowsPeer == a.id.ID {
		t.Fatal("B must not see A's real key through a relay")
	}

	if aShowsPeer == b.id.ID {
		t.Fatal("A must not see B's real key through a relay")
	}

	if rop.Fingerprint != a.id.ID {
		t.Fatal("relay talks to A")
	}

	// confirming with a connection pinned to A's real key against the relay fails
	if err := relay.n.doJSON(context.Background(), b.n.pinnedClient(relay.addr, a.id.ID), http.MethodGet, "/v1/hello", nil, nil); err == nil {
		t.Fatal("pinned client accepted a relay key")
	}
}

func TestPairingRateLimit(t *testing.T) {
	a := newDev(t, "A")

	a.n.OpenPairingWindow()

	c := newDev(t, "C")
	limited := false

	for i := 0; i < 60; i++ {
		_, err := c.n.PairStart(context.Background(), []string{a.addr}, 1)
		if err != nil && strings.Contains(err.Error(), "too many") {
			limited = true

			break
		}
	}

	if !limited {
		t.Fatal("pairing traffic was not rate limited")
	}
}

func TestForgetRevokesImmediately(t *testing.T) {
	a, b := pairedDevs(t)

	// keep a live connection from B to A open
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true, Certificates: []tls.Certificate{b.id.Cert},
	}}}

	resp, err := c.Get("https://" + a.addr + "/v1/hello")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("paired request failed: %v", err)
	}

	resp.Body.Close()

	if err := a.n.Forget(b.id.ID); err != nil {
		t.Fatal(err)
	}

	if resp, err := c.Get("https://" + a.addr + "/v1/hello"); err == nil {
		resp.Body.Close()

		if resp.StatusCode == 200 {
			t.Fatal("forgotten peer still has access")
		}
	}

	// the best-effort unpair notice removes trust on the other side too
	if b.st.IsPaired(a.id.ID) {
		t.Fatal("peer still trusts forgotten device")
	}

	if _, err := a.n.QueueText(b.id.ID, "x"); err == nil {
		t.Fatal("can still send to forgotten device")
	}
}

func TestPairingSurvivesIPChangeAndRestart(t *testing.T) {
	a, b := pairedDevs(t)

	// B "moves": restart it on another port, same identity and state file
	b.n.Close()

	st2, err := store.Open(filepath.Join(b.dir, "state.json"), store.Settings{})
	if err != nil {
		t.Fatal(err)
	}

	id2, err := identity.LoadOrCreate(filepath.Join(b.dir, "id"))
	if err != nil {
		t.Fatal(err)
	}

	n2 := New(id2, st2, Hooks{})

	addr2, err := n2.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer n2.Close()

	if id2.ID != b.id.ID {
		t.Fatal("identity changed across restart")
	}

	// A's stored address is stale; a discovery hint supplies the new one
	a.n.Candidates = func(id string) []string { return []string{addr2} }

	it, err := a.n.QueueText(b.id.ID, "after move")
	if err != nil {
		t.Fatal(err)
	}

	if got := waitItem(t, a.st, it.ID, store.DirOut); got.Status != store.StatusDone {
		t.Fatalf("send after IP change failed: %+v", got)
	}

	if p, _ := a.st.Peer(b.id.ID); p.Addrs[0] != addr2 {
		t.Fatalf("working address not remembered: %v", p.Addrs)
	}
}

func TestNormalizeAddr(t *testing.T) {
	ok := map[string]string{
		"host":                   "host:48200",
		"host:1234":              "host:1234",
		"10.0.0.1":               "10.0.0.1:48200",
		"laptop.tail1234.ts.net": "laptop.tail1234.ts.net:48200",
		"::1":                    "[::1]:48200",
		"[::1]":                  "[::1]:48200",
		"[::1]:99":               "[::1]:99",
		"fe80::1%eth0":           "[fe80::1%eth0]:48200",
		"[fe80::1%eth0]:7":       "[fe80::1%eth0]:7",
	}

	for in, want := range ok {
		got, err := NormalizeAddr(in, 48200)
		if err != nil || got != want {
			t.Errorf("%q -> %q, %v; want %q", in, got, err, want)
		}
	}

	for _, in := range []string{"", "http://x", "a b", "host:0", "host:99999", "[::1", "zz::zz"} {
		if _, err := NormalizeAddr(in, 48200); err == nil {
			t.Errorf("%q should be rejected", in)
		}
	}
}

func TestSafeFilename(t *testing.T) {
	cases := map[string]string{
		"../../etc/passwd": "passwd",
		`C:\x\evil.exe`:    "evil.exe",
		"a<b>:c.txt":       "a_b__c.txt",
		"CON.txt":          "_CON.txt",
		"":                 "file",
		"..":               "file",
		"trail. ":          "trail",
		"ok name ü.txt":    "ok name ü.txt",
	}

	for in, want := range cases {
		if got := SafeFilename(in); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}
