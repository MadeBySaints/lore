//go:build windows

package transcripts

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestAiderLockedHistoryIsRetried(t *testing.T) {
	root := t.TempDir()
	_, _, _ = isolateTranscripts(t)
	path := filepath.Join(root, ".aider.chat.history.md")
	writeText(t, path, "#### A locked prompt\n\nA reply that cannot be read yet.\n")

	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	// No sharing flags: this is the same lock a running writer can hold, and
	// the next Lore sync must still see the failure instead of caching it.
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(handle)

	sessions, seen, diag := Collect(root, nil)
	if len(sessions) != 0 {
		t.Fatalf("a locked Aider history produced sessions: %+v", sessions)
	}
	if len(seen) != 0 {
		t.Fatalf("a locked Aider history was stamped: %+v", seen)
	}
	assertAiderLocked(t, diag.Issues)

	_, seen, diag = Collect(root, seen)
	assertAiderLocked(t, diag.Issues)
}

func assertAiderLocked(t *testing.T, issues []string) {
	t.Helper()
	for _, issue := range issues {
		if strings.Contains(issue, "aider store") && strings.Contains(issue, "cannot access") {
			return
		}
	}
	t.Fatalf("a locked Aider history was silent: %+v", issues)
}
