package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLockIsExclusiveAndReleaseUnblocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".lore", "sync.lock")
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("second Acquire = %v, want ErrLocked", err)
	}
	first.Release()
	second, err := Acquire(path)
	if err != nil {
		t.Fatalf("Acquire after Release = %v", err)
	}
	second.Release()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the lock file survived Release: %v", err)
	}
}

func TestLockBreaksAStaleFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync.lock")
	if err := os.WriteFile(path, []byte("999 old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-staleAfter - time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	lock, err := Acquire(path)
	if err != nil {
		t.Fatalf("a stale lock blocked Lore forever: %v", err)
	}
	lock.Release()
}

func TestAcquireWithinWaitsForTheHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync.lock")
	held, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(120 * time.Millisecond)
		held.Release()
	}()
	lock, err := AcquireWithin(path, 2*time.Second)
	if err != nil {
		t.Fatalf("AcquireWithin = %v, want the lock after the holder released it", err)
	}
	lock.Release()
}
