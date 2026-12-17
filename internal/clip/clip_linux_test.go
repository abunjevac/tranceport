//go:build linux

package clip

import (
	"os"
	"reflect"
	"testing"
)

func TestLinuxClipboardRoundTrip(t *testing.T) {
	a := newPlatform()

	if !a.Caps().WriteFiles || os.Getenv("TRANCEPORT_CLIP_TEST") == "" {
		t.Skip("set TRANCEPORT_CLIP_TEST=1 on a desktop session with wl-clipboard/xclip")
	}

	want := []string{"/tmp/tranceport clip test.txt"}
	if err := a.WriteFiles(want); err != nil {
		t.Fatal(err)
	}

	got, err := a.ReadFiles()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
}
