package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lore/internal/archive"
	"lore/internal/bank"
	"lore/internal/brief"
	"lore/internal/state"
	"lore/internal/transcripts"
)

func TestRetentionShortensTheJournalAndThenPruneArchivesOldDigests(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for i, days := range []int{60, 40, 2} {
		at := now.AddDate(0, 0, -days)
		st.Sessions = append(st.Sessions, transcripts.Session{
			ID:      "s" + string(rune('a'+i)),
			Source:  "codex",
			Title:   "old session " + string(rune('a'+i)),
			Started: at,
			Ended:   at,
			Did:     "result " + string(rune('a'+i)),
			Records: 2,
		})
	}
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}

	if _, _, err := SetRetention(root, state.Retention{JournalSessions: 2}, now); err != nil {
		t.Fatal(err)
	}
	journal := read(t, bank.JournalPath(root))
	if strings.Contains(journal, "old session a") {
		t.Fatalf("the journal ignored its session cap:\n%s", journal)
	}
	if !strings.Contains(journal, "old session b") || !strings.Contains(journal, "old session c") {
		t.Fatalf("the journal dropped a session inside its cap:\n%s", journal)
	}
	if !strings.Contains(journal, "showing the newest 2") {
		t.Fatalf("the journal does not say it is capped:\n%s", journal)
	}
	stored, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Sessions) != 3 {
		t.Fatalf("the journal cap dropped %d state digests", 3-len(stored.Sessions))
	}

	archivePath := filepath.Join(t.TempDir(), "old-sessions.json")
	dry, err := Prune(root, now.AddDate(0, 0, -10), archivePath, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if dry.Archived != 2 || dry.Remaining != 1 || dry.Archive != "" {
		t.Fatalf("dry run = %+v", dry)
	}
	if _, err := os.Stat(archivePath); !os.IsNotExist(err) {
		t.Fatal("a dry run wrote an archive")
	}

	result, err := Prune(root, now.AddDate(0, 0, -10), archivePath, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if result.Archived != 2 || result.Remaining != 1 {
		t.Fatalf("prune = %+v", result)
	}
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	archived, err := archive.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(archived.Sessions) != 2 {
		t.Fatalf("archive has %d sessions, want 2", len(archived.Sessions))
	}
	stored, err = state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Sessions) != 1 || stored.Sessions[0].Title != "old session c" {
		t.Fatalf("remaining sessions = %+v", stored.Sessions)
	}
	journal = read(t, bank.JournalPath(root))
	if strings.Contains(journal, "old session b") || !strings.Contains(journal, "old session c") {
		t.Fatalf("journal after prune:\n%s", journal)
	}
	if _, err := os.Stat(state.Path(root) + ".pre-prune"); err != nil {
		t.Fatalf("no pre-prune state backup: %v", err)
	}
	found := brief.SearchArchive(archivePath, "old session b", 8)
	if !strings.Contains(found, "old session b") || strings.Contains(found, "old session a") {
		t.Fatalf("archive search = %q", found)
	}
	if got := brief.SearchArchive(archivePath, "nothing-like-this", 8); !strings.Contains(got, "No archived session digests") {
		t.Fatalf("empty archive search = %q", got)
	}
}

func TestPruneRefusesToOverwriteAnArchive(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	old := now.AddDate(0, 0, -30)
	st.Sessions = []transcripts.Session{{ID: "old", Source: "codex", Title: "old", Did: "an old result", Started: old, Ended: old, Records: 2}}
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "existing.json")
	if err := os.WriteFile(archivePath, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Prune(root, now.AddDate(0, 0, -10), archivePath, false, now); err == nil {
		t.Fatal("prune overwrote an existing archive")
	}
	if raw, _ := os.ReadFile(archivePath); string(raw) != "keep me" {
		t.Fatalf("existing archive changed: %q", raw)
	}
	stored, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Sessions) != 1 {
		t.Fatalf("a refused prune still removed sessions: %+v", stored.Sessions)
	}
}

func TestRetentionRejectsAnImpossibleCap(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if _, _, err := SetRetention(root, state.Retention{JournalBytes: 1024}, now); err == nil {
		t.Fatal("a 1 KiB journal cap was accepted")
	}
	if _, _, err := SetRetention(root, state.Retention{JournalSessions: -1}, now); err == nil {
		t.Fatal("a negative session cap was accepted")
	}
}
