package fsutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrLocked means another Lore process is already writing this project.
var ErrLocked = errors.New("another Lore process is already writing this project")

// staleAfter is when a lock left behind by a crashed process may be broken.
const staleAfter = 3 * time.Minute

// Lock is an exclusive advisory lock kept as a file next to the state it
// protects. It is the cross-process counterpart to the dashboard's mutex: the
// watcher, Claude Code hooks, the MCP server and the dashboard all sync, and a
// read-modify-write of state.json must not interleave.
type Lock struct {
	path string
	held bool
}

// Acquire takes the lock at path without waiting.
func Acquire(path string) (*Lock, error) {
	return AcquireWithin(path, 0)
}

// AcquireWithin takes the lock at path, retrying for up to wait. A lock older
// than staleAfter is broken, so a killed process does not block Lore forever.
func AcquireWithin(path string, wait time.Duration) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(file, "%d %d\n", os.Getpid(), time.Now().Unix())
			file.Close()
			return &Lock{path: path, held: true}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > staleAfter {
			os.Remove(path)
			continue
		}
		if !time.Now().Before(deadline) {
			return nil, ErrLocked
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Release removes the lock file.
func (l *Lock) Release() {
	if l == nil || !l.held {
		return
	}
	l.held = false
	os.Remove(l.path)
}
