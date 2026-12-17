package clip

import (
	"reflect"
	"testing"
)

func TestURIListRoundTrip(t *testing.T) {
	paths := []string{"/home/u/a b.txt", "/home/u/日本 #1.txt"}

	got := parseURIList(buildURIList(paths))

	if !reflect.DeepEqual(got, paths) {
		t.Fatalf("got %q want %q", got, paths)
	}
}

func TestParseKDEAndComments(t *testing.T) {
	in := "# comment\r\nfile:///tmp/x%20y\r\nhttp://example.com/a\r\n"

	got := parseURIList(in)

	if !reflect.DeepEqual(got, []string{"/tmp/x y"}) {
		t.Fatalf("got %q", got)
	}
}
