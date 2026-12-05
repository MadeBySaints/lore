package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lore/internal/transcripts"
)

func TestHandoffIsRedactedAndTheLatestWins(t *testing.T) {
	s := &State{Version: Version}
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	if !s.AddHandoff(Handoff{
		Summary: "Use sk-proj-abcdefghijklmnopqrstuvwxyz for the deploy",
		Next:    []string{"  run   the installer  ", "check the tray"},
		Avoid:   []string{"do not rewrite the generated block"},
		Open:    []string{"which port?"},
		Source:  "codex",
		At:      now,
	}, now) {
		t.Fatal("handoff rejected")
	}
	if !s.AddHandoff(Handoff{Summary: "Second", At: now.Add(time.Minute)}, now) {
		t.Fatal("second handoff rejected")
	}
	latest := s.LatestHandoff()
	if latest == nil || latest.Summary != "Second" {
		t.Fatalf("latest = %+v", latest)
	}
	first := s.Handoffs[0]
	if strings.Contains(first.Summary, "sk-proj") || !strings.Contains(first.Summary, "[redacted]") {
		t.Fatalf("handoff summary was not redacted: %q", first.Summary)
	}
	if first.Next[0] != "run the installer" {
		t.Fatalf("next = %v", first.Next)
	}
	if s.AddHandoff(Handoff{Summary: "   "}, now) {
		t.Fatal("an empty handoff was accepted")
	}
}

func TestMergeKeepsTheSameIDFromTwoProviders(t *testing.T) {
	base := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s := &State{Version: Version, Sessions: []transcripts.Session{
		{ID: "same", Source: "codex", Asked: []string{"codex work"}, Ended: base},
		{ID: "same", Source: "claude-code", Asked: []string{"claude work"}, Ended: base.Add(time.Hour)},
	}}
	s.MergeSessions([]transcripts.Session{
		{ID: "same", Source: "codex", Asked: []string{"updated codex"}, Ended: base.Add(2 * time.Hour)},
	})
	if len(s.Sessions) != 2 {
		t.Fatalf("sessions = %+v, want both providers", s.Sessions)
	}
	if s.Sessions[0].Source != "codex" || s.Sessions[1].Source != "claude-code" {
		t.Fatalf("sources = %+v", s.Sessions)
	}
}

func TestMergeKeepsTheRicherDigest(t *testing.T) {
	base := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s := &State{Version: Version, Sessions: []transcripts.Session{{
		ID: "s1", Source: "codex", Asked: []string{"first", "second"}, Records: 10, Ended: base,
	}}}
	s.MergeSessions([]transcripts.Session{{
		ID: "s1", Source: "codex", Asked: []string{"truncated"}, Records: 1, Ended: base.Add(time.Hour),
	}})
	if len(s.Sessions) != 1 || len(s.Sessions[0].Asked) != 2 || s.Sessions[0].Records != 10 {
		t.Fatalf("a weaker re-read replaced the richer digest: %+v", s.Sessions)
	}
}

func TestMergePreservesCommitMetadataOnReRead(t *testing.T) {
	base := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s := &State{Version: Version, Sessions: []transcripts.Session{{
		ID: "s1", Source: "codex", Asked: []string{"work"}, Ended: base,
		Commit: "abc1234", CommitSubject: "Land the queue",
	}}}
	s.MergeSessions([]transcripts.Session{{
		ID: "s1", Source: "codex", Asked: []string{"work again"}, Ended: base.Add(time.Hour), Records: 2,
	}})
	if len(s.Sessions) != 1 || s.Sessions[0].Commit != "abc1234" || s.Sessions[0].CommitSubject != "Land the queue" {
		t.Fatalf("commit metadata was lost: %+v", s.Sessions)
	}
}

func TestForgetSessionTombstonesAndCannotBeReadded(t *testing.T) {
	base := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s := &State{Version: Version, Sessions: []transcripts.Session{
		{ID: "secret", Source: "codex", Title: "Pasted a key", Ended: base, Asked: []string{"record this"}},
		{ID: "keep", Source: "codex", Title: "Keep me", Ended: base.Add(time.Hour), Asked: []string{"keep this"}},
	}}
	if !s.ForgetSession("codex", "secret", base) {
		t.Fatal("forget made no change")
	}
	if s.ForgotSession("codex", "secret") == false {
		t.Fatal("tombstone missing")
	}
	if s.SessionCount() != 1 || len(s.RecentSessions(5)) != 1 {
		t.Fatalf("forgotten session is still shown: count=%d recent=%+v", s.SessionCount(), s.RecentSessions(5))
	}
	s.MergeSessions([]transcripts.Session{{ID: "secret", Source: "codex", Title: "Came back", Ended: base}})
	if len(s.Sessions) != 1 || s.Sessions[0].ID != "keep" {
		t.Fatalf("forgotten session was re-added: %+v", s.Sessions)
	}
	if !s.ForgetSession("codex", "never-seen", base) {
		t.Fatal("forgetting a future session should add a tombstone")
	}
	if !s.ForgotSession("codex", "never-seen") {
		t.Fatal("future tombstone missing")
	}
}

func TestForgetNoteMatchesExactlyAndKeepsTheRest(t *testing.T) {
	s := &State{Version: Version, Notes: []Note{
		{Text: "Keep this"},
		{Text: "Remove this"},
	}}
	if s.ForgetNote("remove THIS") != 1 {
		t.Fatalf("removed = %d", s.ForgetNote("remove THIS"))
	}
	if len(s.Notes) != 1 || s.Notes[0].Text != "Keep this" {
		t.Fatalf("notes = %+v", s.Notes)
	}
	if s.ForgetNote("Keep") != 0 {
		t.Fatal("a partial note match was removed")
	}
}

func TestSchemaTwoInitializesTheBlockMap(t *testing.T) {
	root := t.TempDir()
	old := `{"version":1,"notes":[{"at":"2026-12-01T10:00:00Z","text":"keep"}],"sessions":[]}`
	if err := os.MkdirAll(filepath.Join(root, ".lore"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(root), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if s.Version != Version || s.Blocks == nil {
		t.Fatalf("migrated state = version %d blocks %v", s.Version, s.Blocks)
	}
	if s.Handoffs != nil || s.Forgotten != nil {
		t.Fatalf("new slices should start empty: %+v", s)
	}
}
