// Package osopen opens files and reveals them in the platform file manager.
package osopen

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Open opens a file with its default application.
func Open(path string) error {
	switch runtime.GOOS {
	case "windows":
		return start("rundll32", "url.dll,FileProtocolHandler", path)
	case "darwin":
		return start("open", path)
	}

	return start("xdg-open", path)
}

// Reveal shows a file selected in the file manager, falling back to opening its folder.
func Reveal(path string) error {
	switch runtime.GOOS {
	case "windows":
		return start("explorer.exe", "/select,"+filepath.Clean(path))
	case "darwin":
		return start("open", "-R", path)
	}

	u := url.URL{Scheme: "file", Path: path}

	err := run("dbus-send", "--session", "--dest=org.freedesktop.FileManager1", "--type=method_call",
		"/org/freedesktop/FileManager1", "org.freedesktop.FileManager1.ShowItems",
		"array:string:"+u.String(), "string:")
	if err == nil {
		return nil
	}

	if err := start("xdg-open", filepath.Dir(path)); err != nil {
		return fmt.Errorf("reveal: %w", err)
	}

	return nil
}

// start launches a program without waiting for it to finish.
func start(name string, args ...string) error {
	cmd := exec.CommandContext(context.Background(), name, args...)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start-%s: %w", name, err)
	}

	return nil
}

// run launches a program and waits for it to finish.
func run(name string, args ...string) error {
	cmd := exec.CommandContext(context.Background(), name, args...)

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run-%s: %w", name, err)
	}

	return nil
}
