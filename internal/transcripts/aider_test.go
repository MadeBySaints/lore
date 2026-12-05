package transcripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAiderHistoryIsReadFromTheProject(t *testing.T) {
	root := t.TempDir()
	other, _, _ := isolateTranscripts(t)
	writeText(t, filepath.Join(root, ".aider.chat.history.md"), `# aider chat started at 2026-12-01 10:00:00

#### Add a retry to the queue

I changed internal/queue.go and added a test.

> Tokens: 1.2k sent, 400 received.

#### Update the README too

Updated the README retry section.
`)
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}

	sessions, _, diag := Collect(root, nil)
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1: %+v", len(sessions), sessions)
	}
	session := sessions[0]
	if session.Source != "aider" || session.ID != "aider-history" {
		t.Fatalf("session identity = %s/%s", session.Source, session.ID)
	}
	if session.Title != "Add a retry to the queue" {
		t.Fatalf("title = %q", session.Title)
	}
	if len(session.Asked) != 2 || session.Asked[1] != "Update the README too" {
		t.Fatalf("asked = %v", session.Asked)
	}
	if session.Did != "Updated the README retry section." {
		t.Fatalf("did = %q", session.Did)
	}
	if session.Records != 4 {
		t.Fatalf("records = %d, want two prompts and two replies", session.Records)
	}
	if cov := coverageFor(diag, "aider"); cov == nil || cov.Matched != 1 {
		t.Fatalf("aider coverage = %+v", diag.Coverage)
	}
}

func TestAiderReportsANonFileHistory(t *testing.T) {
	root := t.TempDir()
	_, _, _ = isolateTranscripts(t)
	if err := os.MkdirAll(filepath.Join(root, ".aider.chat.history.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	sessions, seen, diag := Collect(root, nil)
	if len(sessions) != 0 {
		t.Fatalf("a non-file Aider history produced sessions: %+v", sessions)
	}
	assertAiderNotAFile(t, diag.Issues)
	// A failure must not be stamped, so the next sync still reports it.
	_, _, diag = Collect(root, seen)
	assertAiderNotAFile(t, diag.Issues)
}

func assertAiderNotAFile(t *testing.T, issues []string) {
	t.Helper()
	for _, issue := range issues {
		if strings.Contains(issue, "aider") && strings.Contains(issue, "not a file") {
			return
		}
	}
	t.Fatalf("a non-file Aider history was silent: %+v", issues)
}

func TestAiderIsSilentWhenItWasNeverUsed(t *testing.T) {
	root := t.TempDir()
	_, _, _ = isolateTranscripts(t)
	_, _, diag := Collect(root, nil)
	for _, issue := range diag.Issues {
		if strings.Contains(issue, "aider") {
			t.Fatalf("an absent Aider history was reported as an error: %s", issue)
		}
	}
}
