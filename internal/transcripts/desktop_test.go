package transcripts

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newDesktopDB builds the subset of the Freebuff Desktop schema Lore reads.
func newDesktopDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE threads (
			id TEXT PRIMARY KEY, project_id TEXT, project_path TEXT, title TEXT,
			status TEXT, model TEXT, created_at INTEGER, updated_at INTEGER,
			last_prompt_at INTEGER, last_turn_finished_at INTEGER,
			execution_target TEXT, sidebar_archived_at INTEGER)`,
		`CREATE TABLE messages (
			seq INTEGER PRIMARY KEY AUTOINCREMENT, thread_id TEXT, request_id TEXT,
			input_id TEXT, origin TEXT, steering INTEGER, role TEXT,
			parts_json TEXT, attachments_json TEXT, metrics_json TEXT, ts INTEGER)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func addDesktopThread(t *testing.T, db *sql.DB, id, root, title string, created, updated int64) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO threads
		(id, project_id, project_path, title, status, model, created_at, updated_at,
		 last_prompt_at, execution_target)
		VALUES (?, ?, ?, ?, 'open', 'test-model', ?, ?, ?, 'local')`,
		id, root, root, title, created, updated, created)
	if err != nil {
		t.Fatal(err)
	}
}

func markDesktopCloud(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	if _, err := db.Exec(`UPDATE threads SET execution_target = 'cloud' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
}

func addDesktopMessage(t *testing.T, db *sql.DB, thread, role string, ts int64, parts ...map[string]any) {
	t.Helper()
	raw, err := json.Marshal(parts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO messages (thread_id, role, parts_json, ts) VALUES (?, ?, ?, ?)`,
		thread, role, string(raw), ts); err != nil {
		t.Fatal(err)
	}
}

func desktopAt(hour, minute int) int64 {
	return time.Date(2026, 11, 29, hour, minute, 0, 0, time.UTC).UnixMilli()
}

func TestCollectReadsFreebuffDesktopLocalThreads(t *testing.T) {
	root := t.TempDir()
	isolateTranscripts(t)
	path := filepath.Join(root, ".freebuff", desktopFile)
	db := newDesktopDB(t, path)

	addDesktopThread(t, db, "thread-local", root, "Give Quartet Office separate app windows", desktopAt(10, 0), desktopAt(10, 5))
	addDesktopMessage(t, db, "thread-local", "user", desktopAt(10, 0),
		map[string]any{"kind": "text", "text": "Give Quartet Office separate app windows"})
	addDesktopMessage(t, db, "thread-local", "assistant", desktopAt(10, 2),
		map[string]any{"kind": "reasoning", "text": "hidden chain of thought"},
		map[string]any{"kind": "tool", "toolName": "apply_patch", "input": map[string]any{
			"file_path": filepath.Join(root, "desktop", "main.js"),
		}},
		map[string]any{"kind": "text", "text": "Split the hub into five apps."})
	addDesktopMessage(t, db, "thread-local", "user", desktopAt(10, 3),
		map[string]any{"kind": "text", "text": "Update the desktop shortcuts too"})
	addDesktopMessage(t, db, "thread-local", "assistant", desktopAt(10, 4),
		map[string]any{"kind": "text", "text": "Updated the shortcuts."})

	// A Cloud chat keeps a thread row but no local messages.
	addDesktopThread(t, db, "thread-cloud", root, "Cloud-only chat", desktopAt(9, 0), desktopAt(9, 30))
	markDesktopCloud(t, db, "thread-cloud")
	// Another project's local chat must not leak in.
	other := filepath.Join(t.TempDir(), "elsewhere")
	addDesktopThread(t, db, "thread-other", other, "Other project", desktopAt(8, 0), desktopAt(8, 30))
	addDesktopMessage(t, db, "thread-other", "user", desktopAt(8, 0),
		map[string]any{"kind": "text", "text": "Not this project"})

	sessions, seen, diag := Collect(root, nil)
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want only the local thread: %+v", len(sessions), sessions)
	}
	session := sessions[0]
	if session.Source != "freebuff-desktop" {
		t.Fatalf("source = %q", session.Source)
	}
	if session.ID != "thread-local" || session.File != path {
		t.Fatalf("id/file = %q/%q", session.ID, session.File)
	}
	if session.Title != "Give Quartet Office separate app windows" {
		t.Fatalf("title = %q", session.Title)
	}
	if len(session.Asked) != 2 || session.Asked[1] != "Update the desktop shortcuts too" {
		t.Fatalf("asked = %v", session.Asked)
	}
	if session.Did != "Updated the shortcuts." {
		t.Fatalf("did = %q", session.Did)
	}
	if len(session.Files) != 1 || session.Files[0] != "desktop/main.js" {
		t.Fatalf("files = %v", session.Files)
	}
	if len(session.Changed) != 1 || session.Changed[0] != "desktop/main.js" {
		t.Fatalf("changed = %v, want the apply_patch path", session.Changed)
	}
	if len(session.Read) != 0 {
		t.Fatalf("read = %v, want none", session.Read)
	}
	if session.Records != 4 {
		t.Fatalf("records = %d", session.Records)
	}
	if session.Model != "test-model" {
		t.Fatalf("model = %q, want the thread's model", session.Model)
	}
	if diag.CloudOnly != 1 {
		t.Fatalf("cloudOnly = %d, want the cloud thread counted", diag.CloudOnly)
	}
	if strings.Contains(session.Did, "hidden") || strings.Contains(strings.Join(session.Asked, " "), "hidden") {
		t.Fatal("reasoning leaked into the digest")
	}
	if got := session.Started.UTC().Format(time.RFC3339); got != "2026-11-29T10:00:00Z" {
		t.Fatalf("started = %s", got)
	}
	if got := session.Ended.UTC().Format(time.RFC3339); got != "2026-11-29T10:04:00Z" {
		t.Fatalf("ended = %s", got)
	}
	if len(seen) != 1 {
		t.Fatalf("seen = %v", seen)
	}

	again, _, _ := Collect(root, seen)
	if len(again) != 0 {
		t.Fatalf("unchanged desktop store was read again: %+v", again)
	}

	addDesktopMessage(t, db, "thread-local", "assistant", desktopAt(10, 6),
		map[string]any{"kind": "text", "text": "Added a smoke test for the shortcuts."})
	grown, _, _ := Collect(root, seen)
	if len(grown) != 1 || grown[0].Did != "Added a smoke test for the shortcuts." {
		t.Fatalf("a later message was not picked up: %+v", grown)
	}
	if grown[0].Records != 5 {
		t.Fatalf("records after growth = %d", grown[0].Records)
	}
}

func TestCollectReadsLegacyFreebuffDesktopStore(t *testing.T) {
	root := t.TempDir()
	isolateTranscripts(t)
	base := t.TempDir()
	t.Setenv("LORE_FREEBUFF_DESKTOP_DIR", base)

	dir := filepath.Join(base, "projects", "Quartet-Office-1234")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"projectPath":` + mustJSON(root) + `,"database":"desktop-v2.db"}`
	writeText(t, filepath.Join(dir, "project.json"), meta)
	db := newDesktopDB(t, filepath.Join(dir, desktopFile))
	addDesktopThread(t, db, "legacy-thread", root, "Legacy layout chat", desktopAt(11, 0), desktopAt(11, 2))
	addDesktopMessage(t, db, "legacy-thread", "user", desktopAt(11, 0),
		map[string]any{"kind": "text", "text": "Capture this Desktop chat"})

	// A different project's store sits beside it and must not be opened.
	otherDir := filepath.Join(base, "projects", "Other-5678")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(otherDir, "project.json"),
		`{"projectPath":`+mustJSON(filepath.Join(t.TempDir(), "other"))+`,"database":"desktop-v2.db"}`)

	sessions, _, diag := Collect(root, nil)
	if len(sessions) != 1 || sessions[0].ID != "legacy-thread" {
		t.Fatalf("got %+v, want the legacy store's thread", sessions)
	}
	if diag.Scanned != 1 {
		t.Fatalf("scanned = %d, want the legacy store counted", diag.Scanned)
	}
}

func TestFreebuffDesktopSkipsThreadsWithoutLocalMessages(t *testing.T) {
	root := t.TempDir()
	isolateTranscripts(t)
	db := newDesktopDB(t, filepath.Join(root, ".freebuff", desktopFile))
	addDesktopThread(t, db, "cloud-1", root, "Cloud chat with no local transcript", desktopAt(7, 0), desktopAt(7, 20))
	addDesktopThread(t, db, "cloud-2", root, "Another cloud chat", desktopAt(8, 0), desktopAt(8, 20))
	markDesktopCloud(t, db, "cloud-1")
	markDesktopCloud(t, db, "cloud-2")

	sessions, _, diag := Collect(root, nil)
	if len(sessions) != 0 {
		t.Fatalf("cloud-only threads produced sessions: %+v", sessions)
	}
	if diag.CloudOnly != 2 {
		t.Fatalf("cloudOnly = %d, want both Cloud chats counted", diag.CloudOnly)
	}
}

func TestFreebuffDesktopReportsUnreadableStore(t *testing.T) {
	root := t.TempDir()
	isolateTranscripts(t)
	path := filepath.Join(root, ".freebuff", desktopFile)
	writeText(t, path, "this is not a database")

	sessions, seen, diag := Collect(root, nil)
	if len(sessions) != 0 {
		t.Fatalf("a broken store produced sessions: %+v", sessions)
	}
	if len(diag.Issues) == 0 {
		t.Fatal("a broken store was reported as an empty project")
	}
	if _, ok := seen[path]; ok {
		t.Fatal("a failed read was stamped, so it would never be retried")
	}
}

func mustJSON(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
