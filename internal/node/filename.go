package node

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// isWindowsReserved reports whether s is a reserved Windows device name (upper case).
func isWindowsReserved(s string) bool {
	switch s {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}

	return false
}

// SafeFilename reduces a peer-supplied name to a single, portable path component.
func SafeFilename(name string) string {
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "_")
	}

	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}

	var b strings.Builder

	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f:
			continue
		case strings.ContainsRune(`<>:"|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}

	name = strings.TrimRight(b.String(), ". ")
	name = strings.TrimLeft(name, " ")
	ext := filepath.Ext(name)

	stem := strings.TrimSuffix(name, ext)

	if isWindowsReserved(strings.ToUpper(stem)) {
		name = "_" + name
	}

	if name == "" || name == "." || name == ".." {
		return "file"
	}

	if len(name) > 200 { // keep well under 255-byte limits, cut on a rune boundary
		cut := 200

		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}

		name = name[:cut]
	}

	return name
}

// reserveName atomically claims a non-existing file name in dir ("a.txt", "a (1).txt", ...)
// and returns its full path. The empty placeholder is replaced by the caller's rename.
func reserveName(dir, name string) (string, error) {
	ext := filepath.Ext(name)

	stem := strings.TrimSuffix(name, ext)
	for i := range 10000 {
		cand := name

		if i > 0 {
			cand = stem + " (" + strconv.Itoa(i) + ")" + ext
		}

		p := filepath.Join(dir, cand)

		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Close()

			return p, nil
		}

		if !os.IsExist(err) {
			return "", fmt.Errorf("reserve-name: %w", err)
		}
	}

	return "", os.ErrExist
}
