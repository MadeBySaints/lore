package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrLocked means another Lore process is already writing this project.
var ErrLocked = errors.New("another Lore process is already writing this project")

// staleAfter is when a lock whose heartbeat stopped may be broken. A live
// holder refreshes the file well inside this window, so a long first sync is
// never mistaken for a crashed process.
const staleAfter = 3 * time.Minute

// heartbeatEvery is a variable so a test can exercise a long-held lock without
// waiting for the production interval.
var heartbeatEvery = 30 * time.Second

// Lock is an exclusive advisory lock kept as a file next to the state it
// protects. The watcher, Claude Code hooks, the MCP server and the dashboard all
// sync, so a read-modify-write of state.json must not interleave.
//
// The file carries a random token. Release only removes the file when it still
// holds this lock's token, so a holder that lost its lock to a stale-steal can
// never delete the replacement owner's file.
type Lock struct {
	path  string
	token string
	held  bool
	stop  chan struct{}
	done  chan struct{}
}

// Acquire takes the lock at path without waiting.
func Acquire(path string) (*Lock, error) {
	return AcquireWithin(path, 0)
}

// AcquireWithin takes the lock at path, retrying for up to wait. A lock older
// than staleAfter is moved aside, so a killed process does not block Lore
// forever.
func AcquireWithin(path string, wait time.Duration) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		token, err := newLockToken()
		if err != nil {
			return nil, err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, writeErr := fmt.Fprintf(file, "%s %d %d\n", token, os.Getpid(), time.Now().Unix())
			closeErr := file.Close()
			if writeErr != nil {
				os.Remove(path)
				return nil, writeErr
			}
			if closeErr != nil {
				os.Remove(path)
				return nil, closeErr
			}
			lock := &Lock{path: path, token: token, held: true, stop: make(chan struct{}), done: make(chan struct{})}
			go lock.heartbeat()
			return lock, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > staleAfter {
			// Move the stale file aside instead of removing it in place. Only
			// one process can win the rename, and the old holder no longer owns
			// the path, so its Release is a no-op.
			quarantine := path + ".stale-" + token
			if renameErr := os.Rename(path, quarantine); renameErr == nil {
				_ = os.Remove(quarantine)
				continue
			}
		}
		if !time.Now().Before(deadline) {
			return nil, ErrLocked
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// heartbeat keeps the lock's modification time fresh while this process is
// alive. It stops as soon as the file no longer holds this lock's token, so a
// thief is not fought over.
func (l *Lock) heartbeat() {
	ticker := time.NewTicker(heartbeatEvery)
	defer ticker.Stop()
	defer close(l.done)
	for {
		select {
		case <-l.stop:
			return
		case <-ticker.C:
			if !l.owns() {
				return
			}
			now := time.Now()
			if err := os.Chtimes(l.path, now, now); err != nil {
				return
			}
		}
	}
}

// owns reports whether the lock file still carries this lock's token.
func (l *Lock) owns() bool {
	raw, err := os.ReadFile(l.path)
	if err != nil {
		return false
	}
	fields := strings.Fields(string(raw))
	return len(fields) > 0 && fields[0] == l.token
}

// Release stops the heartbeat and removes the file only if this process still
// owns it.
func (l *Lock) Release() {
	if l == nil || !l.held {
		return
	}
	l.held = false
	if l.stop != nil {
		close(l.stop)
		<-l.done
	}
	if l.owns() {
		_ = os.Remove(l.path)
	}
}

func newLockToken() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
