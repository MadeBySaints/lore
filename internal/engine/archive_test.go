package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lore/internal/fsutil"
	"lore/internal/state"
	"lore/internal/transcripts"
)

func TestExportImportRoundTrip(t *testing.T) {
	source := demoProject(t)
	now := time.Date(2026, 12, 5, 13, 0, 0, 0, time.UTC)
	if _, err := Sync(source, now); err != nil {
		t.Fatal(err)
	}
	if _, added, err := Remember(source, "The archive is additive", now); err != nil || !added {
		t.Fatalf("Remember = %v, %v", added, err)
	}
	if _, err := Handoff(source, state.Handoff{
		Summary: "Export the memory",
		Next:    []string{"Import it in the other project"},
	}, now); err != nil {
		t.Fatal(err)
	}
	st, err := state.Load(source)
	if err != nil {
		t.Fatal(err)
	}
	st.Sessions = append(st.Sessions, transcripts.Session{
		ID:      "archived-session",
		Source:  "codex",
		Title:   "A digest worth moving",
		Asked:   []string{"Keep this"},
		Did:     "It is in the archive",
		Files:   []string{"internal/example.go"},
		Started: now.Add(-time.Hour),
		Ended:   now.Add(-30 * time.Minute),
		Records: 3,
	})
	if err := st.Save(source); err != nil {
		t.Fatal(err)
	}

	exported, err := Export(source, now)
	if err != nil {
		t.Fatal(err)
	}
	if exported.Notes != 1 || exported.Handoffs != 1 || exported.Sessions != 1 {
		t.Fatalf("export = %+v", exported)
	}
	if len(exported.Data) == 0 {
		t.Fatal("export returned no archive bytes")
	}

	target := demoProject(t)
	imported, err := Import(target, exported.Data, now)
	if err != nil {
		t.Fatal(err)
	}
	if imported.Counts.NotesAdded != 1 || imported.Counts.HandoffsAdded != 1 || imported.Counts.SessionsAdded != 1 {
		t.Fatalf("import counts = %+v", imported.Counts)
	}
	targetState, err := state.Load(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(targetState.Notes) != 1 || targetState.Notes[0].Text != "The archive is additive" {
		t.Fatalf("target notes = %+v", targetState.Notes)
	}
	if targetState.LatestHandoff() == nil || targetState.LatestHandoff().Summary != "Export the memory" {
		t.Fatalf("target handoff = %+v", targetState.Handoffs)
	}
	if len(targetState.Sessions) != 1 || targetState.Sessions[0].ID != "archived-session" {
		t.Fatalf("target sessions = %+v", targetState.Sessions)
	}
	wiki := read(t, target+"/wiki.md")
	if !strings.Contains(wiki, "The archive is additive") || !strings.Contains(wiki, "Export the memory") {
		t.Fatalf("target memory was not refreshed:\n%s", wiki)
	}

	// The same archive is idempotent.
	again, err := Import(target, exported.Data, now)
	if err != nil {
		t.Fatal(err)
	}
	if again.Counts.Total() != 0 {
		t.Fatalf("re-import changed the project: %+v", again.Counts)
	}
}

func TestImportFailsWhenTheProjectIsLocked(t *testing.T) {
	target := demoProject(t)
	lock, err := fsutil.Acquire(filepath.Join(target, ".lore", "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	raw := []byte(`{"format":"lore-memory","version":1,"notes":[{"at":"2026-12-05T12:00:00Z","text":"locked note"}]}`)
	if _, err := Import(target, raw, time.Now()); err == nil {
		t.Fatal("Import ignored the project lock")
	}
	st, err := state.Load(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Notes) != 0 {
		t.Fatalf("a locked import changed state: %+v", st.Notes)
	}
}

func TestImportKeepsAPreImportStateCopy(t *testing.T) {
	target := demoProject(t)
	now := time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)
	if _, err := Sync(target, now); err != nil {
		t.Fatal(err)
	}
	if _, added, err := Remember(target, "target-only note", now); err != nil || !added {
		t.Fatalf("Remember = %v, %v", added, err)
	}
	raw := []byte(`{"format":"lore-memory","version":1,"notes":[{"at":"2026-12-05T18:00:00Z","text":"imported note"}]}`)
	if _, err := Import(target, raw, now); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(state.Path(target) + ".pre-import")
	if err != nil {
		t.Fatalf("pre-import state missing: %v", err)
	}
	if !strings.Contains(string(backup), "target-only note") || strings.Contains(string(backup), "imported note") {
		t.Fatalf("pre-import copy = %s", backup)
	}
}

func TestImportRejectsBadArchiveWithoutWriting(t *testing.T) {
	target := demoProject(t)
	if _, err := Import(target, []byte(`{"format":"other","version":1}`), time.Now()); err == nil {
		t.Fatal("Import accepted a foreign archive")
	}
	st, err := state.Load(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Notes) != 0 || len(st.Sessions) != 0 {
		t.Fatalf("a rejected archive changed state: %+v", st)
	}
}
