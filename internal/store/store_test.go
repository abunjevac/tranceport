package store

import (
	"path/filepath"
	"testing"
)

func TestPersistenceAndRestartRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	defaults := Settings{Name: "n", Port: 48200, ReceiveDir: "/r"}

	s, err := Open(path, defaults)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.AddPeer(Peer{ID: "p1", Name: "peer"}); err != nil {
		t.Fatal(err)
	}

	if err := s.PutItem(Item{ID: "o1", PeerID: "p1", Dir: DirOut, Status: StatusSending}); err != nil {
		t.Fatal(err)
	}

	if err := s.PutItem(Item{ID: "i1", PeerID: "p1", Dir: DirIn, Status: StatusDone, Path: "/r/a"}); err != nil {
		t.Fatal(err)
	}

	s2, err := Open(path, defaults)
	if err != nil {
		t.Fatal(err)
	}

	if !s2.IsPaired("p1") {
		t.Fatal("peer lost across restart")
	}

	out, _ := s2.Item("o1", DirOut, "")

	if out.Status != StatusFailed {
		t.Fatalf("interrupted send should be failed, got %q", out.Status)
	}

	in, _ := s2.Item("i1", DirIn, "p1")

	if in.Path != "/r/a" || in.Status != StatusDone {
		t.Fatalf("incoming item not persisted: %+v", in)
	}
}

func TestMarkAllRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")

	s, err := Open(path, Settings{Name: "n", Port: 48200, ReceiveDir: "/r"})
	if err != nil {
		t.Fatal(err)
	}

	if err = s.PutItem(Item{ID: "i1", PeerID: "p1", Dir: DirIn, Status: StatusDone, Unread: true}); err != nil {
		t.Fatal(err)
	}

	changed, err := s.MarkAllRead()
	if err != nil || !changed {
		t.Fatalf("first call: changed=%v err=%v", changed, err)
	}

	changed, err = s.MarkAllRead()
	if err != nil || changed {
		t.Fatalf("second call: changed=%v err=%v", changed, err)
	}

	s2, err := Open(path, Settings{})
	if err != nil {
		t.Fatal(err)
	}

	if it, _ := s2.Item("i1", DirIn, ""); it.Unread {
		t.Fatal("unread flag survived restart")
	}
}
