package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMatchCommitPicksTheCommitThatTouchedASessionFile(t *testing.T) {
	end := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	commits := []Commit{
		{Hash: "1111111aaaa", When: end.Add(-2 * time.Hour), Files: []string{"internal/other.go"}},
		{Hash: "2222222bbbb", When: end.Add(20 * time.Minute), Files: []string{"internal/queue.go"}},
		{Hash: "3333333cccc", When: end.Add(time.Hour), Files: []string{"internal/queue.go"}},
	}
	got := MatchCommit(end.Add(-30*time.Minute), end, []string{"internal/queue.go"}, commits)
	if got != "2222222" {
		t.Fatalf("match = %q, want the earliest touching commit", got)
	}
	if got := MatchCommit(end, end, []string{"README.md"}, commits); got != "" {
		t.Fatalf("match = %q, want none", got)
	}
	if got := MatchCommit(end, end, nil, commits); got != "" {
		t.Fatalf("a session without files matched %q", got)
	}
	// A commit long after the chat is not the one that landed its work.
	distant := []Commit{{Hash: "4444444dddd", When: end.Add(7 * time.Hour), Files: []string{"internal/queue.go"}}}
	if got := MatchCommit(end, end, []string{"internal/queue.go"}, distant); got != "" {
		t.Fatalf("a distant commit matched: %q", got)
	}
}

func TestRecentCommitsReadsGitHistory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", root},
		{"-C", root, "config", "user.email", "test@example.com"},
		{"-C", root, "config", "user.name", "Test"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Skipf("git setup failed: %v (%s)", err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "queue.go"), []byte("package internal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", root, "add", ".").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v (%s)", err, out)
	}
	if out, err := exec.Command("git", "-C", root, "commit", "-qm", "add queue").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v (%s)", err, out)
	}

	commits := RecentCommits(root, time.Now().Add(-time.Hour))
	if len(commits) == 0 {
		t.Fatal("no commits read")
	}
	found := false
	for _, file := range commits[len(commits)-1].Files {
		if file == "internal/queue.go" {
			found = true
		}
	}
	if !found {
		t.Fatalf("commit files = %v", commits[len(commits)-1].Files)
	}
	if got := MatchCommit(time.Now().Add(-10*time.Minute), time.Now(), []string{"internal/queue.go"}, commits); got == "" {
		t.Fatal("a fresh session was not linked to its commit")
	}
}
