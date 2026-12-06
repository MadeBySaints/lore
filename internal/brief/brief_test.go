package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"lore/internal/bank"
	"lore/internal/state"
	"lore/internal/transcripts"
)

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if _, err := bank.Ensure(root); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	st := &state.State{
		Version: state.Version,
		Notes: []state.Note{
			{At: now.AddDate(0, 0, -2), Text: "The sync lock uses a heartbeat."},
			{At: now.AddDate(0, 0, -1), Text: "Dashboard styling is deliberate."},
		},
		Sessions: []transcripts.Session{
			{ID: "s1", Source: "codex", Title: "Fix the sync lock", Ended: now.Add(-2 * time.Hour),
				Did: "Added a heartbeat and an owner token to the sync lock.", Changed: []string{"internal/fsutil/lock.go"},
				Commit: "abc1234", CommitSubject: "Harden the sync lock"},
			{ID: "s2", Source: "claude-code", Title: "Style the dashboard", Ended: now.AddDate(0, 0, -3),
				Did: "Kept the dashboard styling and split the embedded files.", Changed: []string{"internal/server/web/app.js"}},
			{ID: "s3", Source: "freebuff", Title: "Other work", Ended: now.AddDate(0, 0, -10),
				Did: "Unrelated queue work."},
		},
	}
	if !st.AddHandoff(state.Handoff{
		Summary: "The lock is hardened; the dashboard was not touched.",
		Next:    []string{"Run the Windows installer"},
		Avoid:   []string{"Do not restyle the dashboard"},
		Source:  "codex",
		At:      now,
	}, now) {
		t.Fatal("handoff rejected")
	}
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, bank.WikiFile), []byte("# Demo\n"+bank.StartMarker+"\n## Decisions and notes\n\n- The sync lock uses a heartbeat.\n"+bank.EndMarker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, bank.IndexFile), []byte("# Demo index\n"+bank.StartMarker+"\n## Packages\n\n- `internal/fsutil` — locks\n"+bank.EndMarker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSearchRanksSessionsFirstAndSupportsFilters(t *testing.T) {
	root := fixture(t)
	out := Search(root, "sync lock", 8)
	if !strings.Contains(out, "Fix the sync lock") {
		t.Fatalf("ranked search missed the session:\n%s", out)
	}
	if !strings.Contains(out, "Added a heartbeat") || !strings.Contains(out, "Landed in: abc1234 Harden the sync lock") {
		t.Fatalf("session hit lacks its result or commit:\n%s", out)
	}
	if !strings.Contains(out, "## Notes") {
		t.Fatalf("note hit missing:\n%s", out)
	}
	filtered := Search(root, "lock source:claude-code", 8)
	if strings.Contains(filtered, "Fix the sync lock") {
		t.Fatalf("source filter did not exclude codex:\n%s", filtered)
	}
	if strings.Contains(filtered, "## Handoffs") || strings.Contains(filtered, "## Notes") {
		t.Fatalf("source filter leaked unrelated memory:\n%s", filtered)
	}
	fileHit := Search(root, "heartbeat file:lock.go", 8)
	if !strings.Contains(fileHit, "Fix the sync lock") {
		t.Fatalf("file filter missed the changed path:\n%s", fileHit)
	}
	after := Search(root, "dashboard after:2026-12-06", 8)
	if strings.Contains(after, "Style the dashboard") {
		t.Fatalf("after filter kept an older session:\n%s", after)
	}
	if strings.Contains(after, "## Handoffs") || strings.Contains(after, "## Notes") {
		t.Fatalf("after filter leaked older memory:\n%s", after)
	}
	if no := Search(root, "definitely-absent", 8); !strings.Contains(no, "No matches") {
		t.Fatalf("empty result = %q", no)
	}
}

func TestTrimToDoesNotSplitARune(t *testing.T) {
	text := "aaaaaaaé"
	got := trimTo(text, len(text)-1)
	if !utf8.ValidString(got) || got != "aaaaaaa" {
		t.Fatalf("trimTo = %q (valid=%v)", got, utf8.ValidString(got))
	}
}

func TestContextStartsWithTheHandoffAndStaysInsideTheBudget(t *testing.T) {
	root := fixture(t)
	out := Context(root, "", 5000)
	if len(out) > 5000 {
		t.Fatalf("context is %d bytes, want <= 5000", len(out))
	}
	handoffAt := strings.Index(out, "Where we left off")
	if handoffAt < 0 {
		t.Fatalf("context has no handoff:\n%s", out)
	}
	if wikiAt := strings.Index(out, "--- wiki.md ---"); wikiAt >= 0 && handoffAt > wikiAt {
		t.Fatalf("handoff is not before the wiki:\n%s", out)
	}
	if !strings.Contains(out, "Run the Windows installer") {
		t.Fatalf("handoff details missing:\n%s", out)
	}
}

func TestRecentReportsPreservedBlocks(t *testing.T) {
	root := fixture(t)
	conflicts := filepath.Join(root, ".lore", "conflicts")
	if err := os.MkdirAll(conflicts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conflicts, "wiki.md.20261206-120000.md"), []byte("old block\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := Recent(root)
	if !strings.Contains(out, "1 preserved block(s) in .lore/conflicts need review") {
		t.Fatalf("Recent hid the preserved block:\n%s", out)
	}
}

func TestRecentHonorsItsByteBudget(t *testing.T) {
	root := fixture(t)
	out := Recent(root, 1000)
	if len(out) > 1000 {
		t.Fatalf("recent is %d bytes, want <= 1000", len(out))
	}
}

func TestRecentPutsHandoffBeforeSessions(t *testing.T) {
	root := fixture(t)
	out := Recent(root)
	handoffAt := strings.Index(out, "Where we left off")
	sessionAt := strings.Index(out, "Fix the sync lock")
	if handoffAt < 0 || sessionAt < 0 || handoffAt > sessionAt {
		t.Fatalf("recent order is wrong:\n%s", out)
	}
	if !strings.Contains(out, "not whether the work finished") {
		t.Fatalf("recent does not set the evidence boundary:\n%s", out)
	}
}

func TestSearchRejectsAnEmptyQuery(t *testing.T) {
	out := Search(t.TempDir(), "   ", 8)
	if !strings.Contains(out, "give at least one search term") {
		t.Fatalf("empty query = %q", out)
	}
}
