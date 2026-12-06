package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"lore/internal/transcripts"
)

func TestMergeSessionsKeepsHistoryBeyondTheRenderedLimit(t *testing.T) {
	s := &State{Version: Version}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var in []transcripts.Session
	// More than the old 300 cap. Their stamps would stay in Files, so a dropped
	// session could never be parsed again.
	for i := 0; i < 320; i++ {
		at := base.Add(time.Duration(i) * time.Hour)
		in = append(in, transcripts.Session{
			ID:      fmt.Sprintf("s%d", i),
			Source:  "claude-code",
			Title:   "routine work",
			Started: at,
			Ended:   at,
			Records: 2,
		})
	}
	s.MergeSessions(in)
	if len(s.Sessions) != 320 {
		t.Fatalf("kept %d sessions, want all 320", len(s.Sessions))
	}
	if s.Sessions[0].ID != "s319" {
		t.Fatalf("sessions are not newest first: %q", s.Sessions[0].ID)
	}
}

func TestLoadMigratesAnUnversionedFileAndKeepsABackup(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".lore"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A state file from before the version field existed.
	original := `{"notes":[{"at":"2026-11-01T10:00:00Z","text":"keep me"}],"sessions":[]}`
	if err := os.WriteFile(Path(root), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != Version || len(st.Notes) != 1 || st.Notes[0].Text != "keep me" {
		t.Fatalf("migrated state = %+v", st)
	}
	if st.Files == nil {
		t.Fatal("migration left Files nil")
	}
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(Path(root) + ".bak")
	if err != nil {
		t.Fatalf("no backup was kept: %v", err)
	}
	if string(backup) != original {
		t.Fatalf("backup = %q, want the original bytes", backup)
	}
	raw, err := os.ReadFile(Path(root))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Version != Version {
		t.Fatalf("saved version = %d, want %d", saved.Version, Version)
	}
}

func TestLoadRefusesAFileFromANewerLore(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".lore"), 0o755); err != nil {
		t.Fatal(err)
	}
	newer := fmt.Sprintf(`{"version":%d,"notes":[]}`, Version+1)
	if err := os.WriteFile(Path(root), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("Load accepted a schema this build cannot read")
	}
	raw, err := os.ReadFile(Path(root))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != newer {
		t.Fatal("the newer state file was rewritten")
	}
}

func TestEmptyDigestsAreStoredButNotShown(t *testing.T) {
	s := &State{Version: Version, Sessions: []transcripts.Session{
		{ID: "empty", Source: "claude-code", Title: "Untitled session"},
		{ID: "real", Source: "codex", Title: "Fix the queue", Asked: []string{"Fix the queue"}},
	}}
	recent := s.RecentSessions(5)
	if len(recent) != 1 || recent[0].ID != "real" {
		t.Fatalf("recent = %+v, want only the real digest", recent)
	}
	if s.SessionCount() != 1 {
		t.Fatalf("session count = %d, want 1", s.SessionCount())
	}
	if hits := s.SearchSessions("Untitled", 5); len(hits) != 0 {
		t.Fatalf("an empty digest matched a search: %+v", hits)
	}
}

func TestAddNoteRedactsCredentialsAndKeepsTextValid(t *testing.T) {
	s := &State{Version: Version}
	if !s.AddNote("token=abcdefghijklmnop12345 is the deploy token", time.Now()) {
		t.Fatal("note was not recorded")
	}
	if strings.Contains(s.Notes[0].Text, "abcdefghijklmnop12345") || !strings.Contains(s.Notes[0].Text, "[redacted]") {
		t.Fatalf("note was stored unredacted: %q", s.Notes[0].Text)
	}

	long := strings.Repeat("é", 700)
	if !s.AddNote(long, time.Now()) {
		t.Fatal("long note was not recorded")
	}
	clipped := s.Notes[1].Text
	if !utf8.ValidString(clipped) {
		t.Fatalf("clipping split a multi-byte character: %q", clipped)
	}
	if runes := []rune(clipped); len(runes) > 600 {
		t.Fatalf("clipped note has %d runes, want at most 600", len(runes))
	}
}

func TestRetentionValidationAndMigrationDefault(t *testing.T) {
	if err := (Retention{JournalSessions: 10, JournalBytes: 8192}).Validate(); err != nil {
		t.Fatalf("a valid policy was refused: %v", err)
	}
	for _, bad := range []Retention{
		{JournalSessions: -1},
		{JournalBytes: -1},
		{JournalBytes: 1024},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("policy %+v was accepted", bad)
		}
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".lore"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(root), []byte(`{"version":2,"notes":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != Version || st.Retention != (Retention{}) {
		t.Fatalf("schema 2 migration = %+v", st)
	}
}

func TestCleanCardURL(t *testing.T) {
	good := map[string]string{
		"": "",
		"https://boardhydra.com/app/board?card=abc": "https://boardhydra.com/app/board?card=abc",
		"  https://example.com/cards/42  ":          "https://example.com/cards/42",
	}
	for in, want := range good {
		got, err := CleanCardURL(in)
		if err != nil || got != want {
			t.Fatalf("CleanCardURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{
		"http://boardhydra.com/card/1",
		"javascript:alert(1)",
		"https://user:pass@boardhydra.com/card/1",
		"https://boardhydra.com/a b",
		"https://boardhydra.com/<script>",
		"boardhydra.com/card/1",
		"https://" + strings.Repeat("a", 500),
	}
	for _, in := range bad {
		if got, err := CleanCardURL(in); err == nil {
			t.Fatalf("CleanCardURL(%q) = %q, want an error", in, got)
		}
	}
}

func TestSearchSessionsFindsHistoryThatIsNotRendered(t *testing.T) {
	s := &State{Version: Version}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.Sessions = []transcripts.Session{
		{ID: "new", Title: "Add a tray icon", Started: base.Add(2 * time.Hour), Ended: base.Add(2 * time.Hour)},
		{ID: "old", Title: "Retire the Qt build", Started: base, Ended: base,
			Asked: []string{"Remove the legacy build"}, Did: "Removed qmake", Files: []string{"CMakeLists.txt"}},
	}
	hits := s.SearchSessions("qmake", 10)
	if len(hits) != 1 || hits[0].ID != "old" {
		t.Fatalf("hits = %+v", hits)
	}
	if hits := s.SearchSessions("CMakeLists", 10); len(hits) != 1 {
		t.Fatalf("file path search = %+v", hits)
	}
	if hits := s.SearchSessions("nothing-here", 10); len(hits) != 0 {
		t.Fatalf("unexpected hits: %+v", hits)
	}
	if hits := s.SearchSessions("  ", 10); len(hits) != 0 {
		t.Fatalf("an empty query matched: %+v", hits)
	}
}
