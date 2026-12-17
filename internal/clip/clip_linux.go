//go:build linux

package clip

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// linux shells out to wl-clipboard (Wayland, incl. KDE Plasma) or xclip (X11).
// On Wayland the clipboard owner must keep serving the data: wl-copy forks a
// background process that does so until the clipboard is replaced.
type linux struct {
	wayland bool
	x11     bool
}

func newPlatform() Adapter {
	l := &linux{}

	if os.Getenv("WAYLAND_DISPLAY") != "" && have("wl-copy") && have("wl-paste") {
		l.wayland = true
	} else if os.Getenv("DISPLAY") != "" && have("xclip") {
		l.x11 = true
	}

	return l
}

func have(bin string) bool {
	_, err := exec.LookPath(bin)

	return err == nil
}

func (l *linux) Caps() Caps {
	switch {
	case l.wayland:
		return Caps{Platform: "linux-wayland", ReadFiles: true, WriteFiles: true, Note: "Uses wl-clipboard (text/uri-list)."}
	case l.x11:
		return Caps{Platform: "linux-x11", ReadFiles: true, WriteFiles: true, Note: "Uses xclip (text/uri-list)."}
	}

	return Caps{Platform: "linux", Note: "File clipboard needs wl-clipboard (Wayland) or xclip (X11). Use drag and drop or the file picker."}
}

func (l *linux) ReadFiles() ([]string, error) {
	var cmd *exec.Cmd

	switch {
	case l.wayland:
		cmd = exec.CommandContext(context.Background(), "wl-paste", "--no-newline", "--type", "text/uri-list")
	case l.x11:
		cmd = exec.CommandContext(context.Background(), "xclip", "-selection", "clipboard", "-o", "-t", "text/uri-list")
	default:
		return nil, errors.New("file clipboard unsupported on this system")
	}

	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New("no files on the clipboard")
	}

	paths := parseURIList(string(out))

	if len(paths) == 0 {
		return nil, errors.New("no files on the clipboard")
	}

	return paths, nil
}

func (l *linux) WriteFiles(paths []string) error {
	var cmd *exec.Cmd

	switch {
	case l.wayland:
		cmd = exec.CommandContext(context.Background(), "wl-copy", "--type", "text/uri-list")
	case l.x11:
		cmd = exec.CommandContext(context.Background(), "xclip", "-selection", "clipboard", "-t", "text/uri-list", "-i")
	default:
		return errors.New("file clipboard unsupported on this system")
	}

	cmd.Stdin = bytes.NewBufferString(buildURIList(paths))

	// no output pipes: the forked clipboard owner would keep them open and block Run
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("write-files: %w", err)
	}

	return nil
}
