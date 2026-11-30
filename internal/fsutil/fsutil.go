// Package fsutil writes files atomically.
package fsutil

import (
	"os"
	"path/filepath"
)

// Write replaces path with data by writing a temporary file in the same
// directory and renaming it over the target.
func Write(path string, data []byte) error {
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
	if err := tmp.Chmod(0o644); err != nil {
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
