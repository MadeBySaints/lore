package archive

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"lore/internal/state"
	"lore/internal/transcripts"
)

func TestRoundTripRedactsAndStripsLocalPaths(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	st := &state.State{
		Notes: []state.Note{{
			At:   now.Add(-2 * time.Hour),
			Text: "Use sk-proj-abcdefghijklmnopqrstuvwxyz for this experiment",
		}},
		Handoffs: []state.Handoff{{
			At:      now.Add(-time.Hour),
			Summary: "Set password=hunter2secret then restart",
			Next:    []string{"Check password=hunter2secret"},
		}},
		Sessions: []transcripts.Session{{
			ID:      "s1",
			Source:  "codex",
			File:    `/home/me/.codex/sessions/s1.jsonl`,
			Started: now.Add(-3 * time.Hour),
			Ended:   now.Add(-2 * time.Hour),
			Title:   "Use token=abcdefghijklmnopqrstuvwxyz",
			Asked:   []string{"Keep sk-proj-abcdefghijklmnopqrstuvwxyz out"},
			Did:     "The key was sk-proj-abcdefghijklmnopqrstuvwxyz",
			Files:   []string{"C:\\Program Files\\Example\\thing.go"},
			Records: 4,
		}},
	}
	a := New("demo", st, now)
	if a.Project != "demo" || a.Format != Format || a.Version != Version {
		t.Fatalf("archive header = %+v", a)
	}
	if len(a.Notes) != 1 || len(a.Handoffs) != 1 || len(a.Sessions) != 1 {
		t.Fatalf("archive counts = %d/%d/%d", len(a.Notes), len(a.Handoffs), len(a.Sessions))
	}
	raw, err := Encode(a)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sk-proj-") || strings.Contains(string(raw), "hunter2secret") {
		t.Fatalf("archive leaked a credential:\n%s", raw)
	}
	if strings.Contains(string(raw), "/home/me/.codex") {
		t.Fatalf("archive leaked a local transcript path:\n%s", raw)
	}
	decoded, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Sessions[0].Files) != 1 || decoded.Sessions[0].Files[0] != `C:\Program Files\Example\thing.go` {
		t.Fatalf("path with spaces changed: %v", decoded.Sessions[0].Files)
	}
	if decoded.Sessions[0].File != "" {
		t.Fatalf("decoded local file = %q", decoded.Sessions[0].File)
	}
	if !strings.Contains(decoded.Notes[0].Text, "[redacted]") {
		t.Fatalf("decoded note was not redacted: %q", decoded.Notes[0].Text)
	}
}

func TestMergeIsAdditiveAndKeepsTheRicherDigest(t *testing.T) {
	now := time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC)
	target := &state.State{
		Notes: []state.Note{{At: now, Text: "already here"}},
		Handoffs: []state.Handoff{{
			At:      now.Add(-time.Hour),
			Summary: "target briefing",
		}},
		Sessions: []transcripts.Session{{
			ID: "same", Source: "codex", Title: "richer target", Records: 9,
		}},
	}
	in := Archive{
		Notes: []state.Note{
			{At: now.Add(-time.Hour), Text: "already here"},
			{At: now.Add(-2 * time.Hour), Text: "new note"},
		},
		Handoffs: []state.Handoff{
			{At: now.Add(-time.Hour), Summary: "target briefing"},
			{At: now.Add(-30 * time.Minute), Summary: "newer archived briefing"},
		},
		Sessions: []transcripts.Session{
			{ID: "same", Source: "codex", Title: "shorter archive", Did: "archive", Records: 2},
			{ID: "fresh", Source: "codex", Title: "fresh archive", Did: "archive", Records: 1},
		},
	}
	counts := Merge(target, in, now)
	if counts.NotesAdded != 1 || counts.HandoffsAdded != 1 || counts.SessionsAdded != 1 || counts.SessionsMerged != 0 {
		t.Fatalf("counts = %+v", counts)
	}
	if len(target.Notes) != 2 {
		t.Fatalf("notes = %+v", target.Notes)
	}
	if len(target.Handoffs) != 2 || target.LatestHandoff().Summary != "newer archived briefing" {
		t.Fatalf("handoffs = %+v", target.Handoffs)
	}
	if len(target.Sessions) != 2 {
		t.Fatalf("sessions = %+v", target.Sessions)
	}
	for _, session := range target.Sessions {
		if session.ID == "same" && session.Title != "richer target" {
			t.Fatalf("archive overwrote a richer digest: %+v", session)
		}
	}

	// A second import of the same archive is a no-op.
	again := Merge(target, in, now)
	if again.Total() != 0 {
		t.Fatalf("re-import changed records: %+v", again)
	}
}

func TestMergeHonorsForgetAndHandoffOrder(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	target := &state.State{
		Forgotten: []state.Forgotten{{Source: "codex", ID: "gone"}},
		Handoffs:  []state.Handoff{{At: now.Add(-time.Hour), Summary: "target latest"}},
	}
	in := Archive{
		Sessions: []transcripts.Session{{ID: "gone", Source: "codex", Title: "old secret", Records: 3}},
		Handoffs: []state.Handoff{{At: now.Add(-2 * time.Hour), Summary: "old archive"}},
	}
	counts := Merge(target, in, now)
	if counts.SessionsAdded != 0 || counts.SessionsSkipped != 1 {
		t.Fatalf("forgotten session counts = %+v", counts)
	}
	if target.LatestHandoff().Summary != "target latest" {
		t.Fatalf("older archive became latest: %+v", target.Handoffs)
	}
}

func TestDecodeRejectsWrongFormatAndVersions(t *testing.T) {
	cases := []string{
		`not json`,
		`{"format":"other","version":1}`,
		`{"format":"lore-memory","version":2}`,
		`{"format":"lore-memory","version":0}`,
	}
	for _, raw := range cases {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Fatalf("Decode(%q) succeeded", raw)
		}
	}
}

func TestDecodeAcceptsAnEmptyArchive(t *testing.T) {
	raw, err := json.Marshal(Archive{Format: Format, Version: Version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(raw); err != nil {
		t.Fatal(err)
	}
}
