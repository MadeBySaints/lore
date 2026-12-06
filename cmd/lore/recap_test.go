package main

import (
	"strings"
	"testing"
	"time"

	"lore/internal/project"
	"lore/internal/state"
	"lore/internal/transcripts"
)

func TestBuildRecapFiltersToWindow(t *testing.T) {
	until := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	since := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	st := &state.State{
		Sessions: []transcripts.Session{
			{ID: "inside", Source: "codex", Started: until.Add(-2 * time.Hour), Ended: until.Add(-time.Hour), Title: "Inside work", Did: "Finished the card"},
			{ID: "outside", Source: "codex", Started: since.Add(-48 * time.Hour), Ended: since.Add(-47 * time.Hour), Title: "Old work"},
			{ID: "empty", Source: "codex", Started: until.Add(-time.Hour), Ended: until.Add(-30 * time.Minute)},
			{ID: "forgotten", Source: "codex", Started: until.Add(-3 * time.Hour), Ended: until.Add(-2 * time.Hour), Title: "Forgotten", Asked: []string{"remove me"}},
		},
		Notes: []state.Note{
			{At: until.Add(-time.Hour), Text: "Inside decision"},
			{At: since.Add(-time.Hour), Text: "Old decision"},
		},
		// Handoffs are stored oldest last, and LatestHandoff uses that order.
		Handoffs: []state.Handoff{
			{At: since.Add(-time.Hour), Summary: "Old handoff"},
			{At: until.Add(-90 * time.Minute), Summary: "Inside handoff", Next: []string{"Next step"}},
		},
	}
	st.Forgotten = append(st.Forgotten, state.Forgotten{Source: "codex", ID: "forgotten", At: until})
	commits := []project.Commit{
		{Hash: "1234567890", Subject: "Inside commit", When: until.Add(-45 * time.Minute)},
		{Hash: "abcdef1234", Subject: "Old commit", When: since.Add(-time.Minute)},
	}
	report := buildRecap("Lore", "/tmp/lore", st, commits, since, until)
	if len(report.Sessions) != 1 || report.Sessions[0].Title != "Inside work" {
		t.Fatalf("sessions = %+v", report.Sessions)
	}
	if len(report.Commits) != 1 || report.Commits[0].Hash != "1234567" {
		t.Fatalf("commits = %+v", report.Commits)
	}
	if len(report.Notes) != 1 || report.Notes[0].Text != "Inside decision" {
		t.Fatalf("notes = %+v", report.Notes)
	}
	if len(report.Handoffs) != 1 || report.Handoffs[0].Summary != "Inside handoff" {
		t.Fatalf("handoffs = %+v", report.Handoffs)
	}
	if report.LatestHandoff == nil || report.LatestHandoff.Summary != "Inside handoff" {
		t.Fatalf("latest handoff = %+v", report.LatestHandoff)
	}
	text := formatRecap(report)
	for _, want := range []string{"Recap for Lore", "Inside work", "Inside commit", "Inside decision", "Inside handoff", "Next: Next step", "nothing inferred"} {
		if !strings.Contains(text, want) {
			t.Fatalf("recap is missing %q:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"Old work", "Old commit", "Old decision", "Old handoff", "remove me"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("recap leaked %q:\n%s", unwanted, text)
		}
	}
}

func TestRecapShowsOlderLatestHandoff(t *testing.T) {
	until := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	since := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	st := &state.State{Handoffs: []state.Handoff{{
		At:      since.Add(-72 * time.Hour),
		Summary: "Still the latest",
		Open:    []string{"A question"},
	}}}
	report := buildRecap("Lore", "/tmp/lore", st, nil, since, until)
	text := formatRecap(report)
	if !strings.Contains(text, "No recorded activity in this window.") {
		t.Fatalf("empty window not stated:\n%s", text)
	}
	if !strings.Contains(text, "Latest handoff (older than this window)") || !strings.Contains(text, "Still the latest") || !strings.Contains(text, "Open: A question") {
		t.Fatalf("older handoff not surfaced:\n%s", text)
	}
}

func TestWindowLabel(t *testing.T) {
	cases := []struct {
		since, until time.Time
		want         string
	}{
		{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), "1–7 Dec 2026"},
		{time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), "29 Nov – 6 Dec 2026"},
		{time.Date(2025, 12, 29, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC), "29 Dec 2025 – 4 Jan 2026"},
	}
	for _, c := range cases {
		if got := windowLabel(c.since, c.until); got != c.want {
			t.Fatalf("windowLabel = %q, want %q", got, c.want)
		}
	}
}
