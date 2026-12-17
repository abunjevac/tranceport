// Package clip reads and writes file references on the OS clipboard through a per-platform adapter.
package clip

// Caps describes what the current platform supports.
type Caps struct {
	Platform   string `json:"platform"`
	ReadFiles  bool   `json:"readFiles"`  // copy in file manager, then paste into the app
	WriteFiles bool   `json:"writeFiles"` // copy received files, then paste in file manager
	Note       string `json:"note"`
}

// Adapter is implemented per platform.
type Adapter interface {
	Caps() Caps
	ReadFiles() ([]string, error)
	WriteFiles(paths []string) error
}

// New returns the adapter for the running platform.
func New() Adapter { return newPlatform() }
