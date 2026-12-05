// Package fsutil writes files atomically.
package fsutil

import (
	"os"
	"path/filepath"
)

// Write replaces path with data by writing a temporary file in the same
// directory and renaming it over the target.
func Write(path string, data []byte) error {
	return write(path, data, 0o644)
}

// WritePrivate is Write for data that should not be world-readable, such as a
// portable archive containing notes and conversation summaries. Windows does
// not expose Unix mode bits, so the mode is a best-effort guard there.
func WritePrivate(path string, data []byte) error {
	return write(path, data, 0o600)
}

func write(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".lore-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// WriteString is Write for text.
func WriteString(path, text string) error {
	return Write(path, []byte(text))
}
