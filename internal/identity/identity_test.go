package identity

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestStableIdentityAndPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "id")

	a, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}

	b, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}

	if a.ID != b.ID || len(a.ID) != 64 {
		t.Fatalf("identity not stable: %s vs %s", a.ID, b.ID)
	}

	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(dir, "key.pem"))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("key permissions: %v %v", fi, err)
		}
	}
}
