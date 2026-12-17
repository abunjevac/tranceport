//go:build !linux && !windows

package clip

import "errors"

type unsupported struct{}

func newPlatform() Adapter { return unsupported{} }

func (unsupported) Caps() Caps {
	return Caps{Platform: "other", Note: "File clipboard is not implemented on this platform yet (macOS adapter pending). Use drag and drop or the file picker."}
}

func (unsupported) ReadFiles() ([]string, error) {
	return nil, errors.New("file clipboard unsupported")
}

func (unsupported) WriteFiles([]string) error { return errors.New("file clipboard unsupported") }
