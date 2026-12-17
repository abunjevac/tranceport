package clip

import (
	"net/url"
	"path/filepath"
	"strings"
)

// parseURIList extracts local file paths from a text/uri-list (or gnome-copied-files) payload.
func parseURIList(s string) []string {
	var out []string

	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)

		if line == "" || strings.HasPrefix(line, "#") || line == "copy" || line == "cut" {
			continue
		}

		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" {
			continue
		}

		out = append(out, filepath.FromSlash(u.Path))
	}

	return out
}

// buildURIList renders absolute paths as a CRLF-separated text/uri-list.
func buildURIList(paths []string) string {
	var b strings.Builder

	for _, p := range paths {
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(p)}

		b.WriteString(u.String())
		b.WriteString("\r\n")
	}

	return b.String()
}
