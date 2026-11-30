package state

import (
	"fmt"
	"testing"
	"time"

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
