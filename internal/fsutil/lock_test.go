package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// A process that lost its lock (for example because the machine slept past the
// stale threshold) must not delete the lock a newer process now owns.
func TestReleaseDoesNotRemoveAnotherProcessesLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync.lock")
	lock, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("another-owner 42 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock.Release()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Release removed the replacement owner's lock: %v", err)
	}
	if !strings.HasPrefix(string(raw), "another-owner ") {
		t.Fatalf("lock was replaced: %q", raw)
	}
}

// A long sync must keep refreshing its lock, or a second process would treat it
// as crashed after three minutes and steal it.
func TestLockHeartbeatKeepsALongSyncFresh(t *testing.T) {
	previous := heartbeatEvery
	heartbeatEvery = 10 * time.Millisecond
	t.Cleanup(func() { heartbeatEvery = previous })

	path := filepath.Join(t.TempDir(), "sync.lock")
	lock, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().After(before.ModTime()) {
		t.Fatalf("lock was not heartbeated: %s then %s", before.ModTime(), after.ModTime())
	}
	if _, err := Acquire(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("a heartbeated lock was stealable: %v", err)
	}
}
