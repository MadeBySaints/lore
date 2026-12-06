package render

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lore/internal/bank"
	"lore/internal/project"
	"lore/internal/state"
	"lore/internal/transcripts"
)

var update = flag.Bool("update", false, "rewrite testdata goldens")

func sample() (*state.State, project.Snapshot, time.Time) {
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	st := &state.State{
		Notes: []state.Note{
			{At: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC), Text: "Hooks are merged, never replaced."},
			{At: time.Date(2026, 12, 1, 16, 45, 0, 0, time.UTC), Text: "The journal is local; `wiki.md` is committed."},
		},
		Sessions: []transcripts.Session{
			{
				ID: "s3", Source: "claude-code", Title: "Cap the wiki and add a journal",
				Started: now.Add(-2 * time.Hour), Ended: now.Add(-1 * time.Hour),
				Asked: []string{"Keep wiki.md short", "Move the digests to a journal"},
				Did:   "Split the renderer out and capped the wiki at five headlines.",
				Model: "opus", Changed: []string{"internal/render/render.go", "internal/engine/engine.go"},
				Read: []string{"internal/state/state.go"}, Commit: "45d1408", CommitSubject: "Split the renderer and cap the wiki",
				File: "/home/dev/.claude/projects/-demo/s3.jsonl", Records: 42,
			},
			{
				ID: "s2", Source: "codex", Title: "Delete the Qt tree",
				Started: now.AddDate(0, 0, -1), Ended: now.AddDate(0, 0, -1),
				Asked: []string{"Remove the legacy build"}, Did: "Removed src and the qmake project.",
				Changed: []string{"README.md"}, ChangedMore: 3,
			},
			{
				ID: "s1", Source: "freebuff-desktop", Title: "Wire the dashboard",
				Started: now.AddDate(0, 0, -3), Ended: now.AddDate(0, 0, -3),
				Did: "Served the loopback dashboard from an embedded file system.", Execution: "local",
			},
		},
		Handoffs: []state.Handoff{{
			At: now, Source: "codex", Summary: "The renderer is split; the installer is untested.",
			Next: []string{"Run the Windows installer"}, Avoid: []string{"Do not restyle the dashboard"},
			Card: "https://boardhydra.com/app/board?card=abc",
		}},
		Diagnostics: transcripts.Diagnostics{CloudOnly: 2},
	}
	snap := project.Snapshot{
		Manifest: "Go module `demo`",
		Entries:  []string{"README.md", "cmd/demo/main.go"},
		Languages: []project.Language{
			{Name: "Go", Files: 12},
			{Name: "Markdown", Files: 3},
		},
		Folders: []project.Folder{
			{Name: "root files", Files: 3, Lines: 40},
			{Name: "internal", Files: 10, Lines: 2400},
			{Name: "cmd", Files: 2, Lines: 120},
		},
		Changed: []project.File{
			{Rel: "internal/render/render.go", Mod: now.Add(-3 * time.Hour)},
			{Rel: "README.md", Mod: now.AddDate(0, 0, -2)},
		},
		TotalFiles: 15,
		TotalLines: 2560,
		Packages: []project.Package{
			{Path: ".", Purpose: "Demo keeps a small project map."},
			{Path: "internal/render", Purpose: "Render turns state into Markdown."},
		},
		Commands: []string{"go test ./...", "go build ./..."},
		Tests:    3,
		TestFolders: []project.TestFolder{
			{Path: "internal/render", Files: 2},
			{Path: "internal/state", Files: 1},
		},
		Branch: "main",
		Commits: []project.CommitInfo{
			{Hash: "45d1408", When: now.Add(-time.Hour), Subject: "Split the renderer and cap the wiki"},
		},
	}
	return st, snap, now
}

func TestDocumentsMatchGolden(t *testing.T) {
	st, snap, now := sample()
	docs, err := Bank("/home/dev/demo", st, snap, now)
	if err != nil {
		t.Fatal(err)
	}
	// Goldens are stored with forward slashes so the same files pass on every
	// platform; the prompt embeds the project path.
	normalize := func(body string) string { return strings.ReplaceAll(body, `\`, "/") }
	documents := []struct {
		name string
		body string
	}{
		{"agent", normalize(docs.Agent)},
		{"wiki", normalize(docs.Wiki)},
		{"index", normalize(docs.Index)},
		{"journal", normalize(docs.Journal)},
		{"prompt", normalize(Prompt("/home/dev/demo"))},
	}
	for _, document := range documents {
		path := filepath.Join("testdata", document.name+".golden")
		if *update {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(document.body), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s is missing; run `go test ./internal/render -update`", path)
		}
		if string(raw) != document.body {
			t.Errorf("%s changed:\n--- got ---\n%s\n--- want ---\n%s", document.name, document.body, raw)
		}
	}
}

func TestWikiKeepsItsCaps(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	st := &state.State{}
	for i := 0; i < maxWikiNotes+3; i++ {
		st.Notes = append(st.Notes, state.Note{At: now, Text: fmt.Sprintf("note %02d", i)})
	}
	for i := 0; i < 8; i++ {
		st.Sessions = append(st.Sessions, transcripts.Session{
			ID:     fmt.Sprintf("s%d", i),
			Source: "codex",
			Title:  fmt.Sprintf("session %d", i),
			Ended:  now.Add(-time.Duration(i) * time.Hour),
			Did:    fmt.Sprintf("result %d", i),
		})
	}
	docs, err := Bank("/home/dev/demo", st, project.Snapshot{TotalFiles: 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(docs.Wiki, "note 00") {
		t.Fatalf("wiki.md kept the oldest note past its cap:\n%s", docs.Wiki)
	}
	if !strings.Contains(docs.Wiki, "older note(s)") {
		t.Fatalf("wiki.md does not say where the older notes went:\n%s", docs.Wiki)
	}
	if strings.Contains(docs.Wiki, "result 7") {
		t.Fatalf("wiki.md rendered a digest instead of a headline:\n%s", docs.Wiki)
	}
	if n := strings.Count(docs.Wiki, "· codex ·"); n != maxWikiSessions {
		t.Fatalf("wiki.md shows %d session headlines, want %d:\n%s", n, maxWikiSessions, docs.Wiki)
	}
	if !strings.Contains(docs.Wiki, bank.JournalRel) {
		t.Fatalf("wiki.md does not point at the journal:\n%s", docs.Wiki)
	}
	if !strings.Contains(docs.Journal, "session 7") || !strings.Contains(docs.Journal, "result 7") {
		t.Fatalf("the journal dropped an older session:\n%s", docs.Journal)
	}
	if !strings.Contains(docs.Journal, "result 0") {
		t.Fatalf("the journal dropped the newest digest:\n%s", docs.Journal)
	}
}

func TestJournalRetentionShortensOnlyTheView(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	st := &state.State{
		Version:   state.Version,
		Retention: state.Retention{JournalSessions: 1},
	}
	for i := 0; i < 3; i++ {
		st.Sessions = append(st.Sessions, transcripts.Session{
			ID:     fmt.Sprintf("s%d", i),
			Source: "codex",
			Title:  fmt.Sprintf("session %d", i),
			Ended:  now.Add(-time.Duration(i) * time.Hour),
			Did:    fmt.Sprintf("result %d", i),
		})
	}
	docs, err := Bank("/home/dev/demo", st, project.Snapshot{TotalFiles: 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(docs.Journal, "session 0") || strings.Contains(docs.Journal, "session 1") {
		t.Fatalf("journal retention did not keep only the newest digest:\n%s", docs.Journal)
	}
	if !strings.Contains(docs.Journal, "showing the newest 1") || !strings.Contains(docs.Journal, "3 sessions") {
		t.Fatalf("journal footer does not describe the cap:\n%s", docs.Journal)
	}
	if len(st.Sessions) != 3 {
		t.Fatalf("rendering changed the stored digests: %d", len(st.Sessions))
	}
}

func TestBankCanSuppressCloudChatNotices(t *testing.T) {
	st, snap, now := sample()
	visible, err := Bank("/home/dev/demo", st, snap, now)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"wiki": visible.Wiki, "index": visible.Index} {
		if !strings.Contains(body, "Freebuff Cloud") {
			t.Fatalf("%s does not explain the Cloud chats:\n%s", name, body)
		}
	}

	hidden, err := BankWithOptions("/home/dev/demo", st, snap, now, Options{SuppressCloudWarnings: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"wiki": hidden.Wiki, "index": hidden.Index} {
		if strings.Contains(body, "Freebuff Cloud") {
			t.Fatalf("%s still shows the suppressed Cloud notice:\n%s", name, body)
		}
	}
}

func TestCommittedDocumentsRedactPackageCommitAndBranchSecrets(t *testing.T) {
	token := "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	st := &state.State{Version: state.Version, Sessions: []transcripts.Session{{
		ID: "s1", Source: "codex", Title: "Land the queue", Did: "Landed it.",
		Ended: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC), Commit: "abc1234", CommitSubject: token,
	}}}
	snap := project.Snapshot{
		Packages: []project.Package{{Path: "internal/queue", Purpose: token}},
		Branch:   token,
		Commits:  []project.CommitInfo{{Hash: "abc1234", Subject: token}},
	}
	docs, err := Bank("/home/dev/demo", st, snap, time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"wiki": docs.Wiki, "index": docs.Index, "journal": docs.Journal} {
		if strings.Contains(body, token) {
			t.Fatalf("%s leaked the token:\n%s", name, body)
		}
		if !strings.Contains(body, "[redacted]") {
			t.Fatalf("%s did not record a redaction:\n%s", name, body)
		}
	}
}

func TestWikiPinsTheLatestHandoff(t *testing.T) {
	st, snap, now := sample()
	docs, err := Bank("/home/dev/demo", st, snap, now)
	if err != nil {
		t.Fatal(err)
	}
	handoffAt := strings.Index(docs.Wiki, "Where we left off")
	notesAt := strings.Index(docs.Wiki, "## Decisions and notes")
	if handoffAt < 0 || notesAt < 0 || handoffAt > notesAt {
		t.Fatalf("handoff is not pinned before the notes:\n%s", docs.Wiki)
	}
	if !strings.Contains(docs.Wiki, "Run the Windows installer") {
		t.Fatalf("handoff details missing:\n%s", docs.Wiki)
	}
	if !strings.Contains(docs.Agent, "Where we left off") {
		t.Fatalf("agent block has no handoff:\n%s", docs.Agent)
	}
}

func TestPromptUsesTheAbsoluteExecutableWhenKnown(t *testing.T) {
	prompt := Prompt("/home/dev/demo", `/opt/lore/lore`)
	if !strings.Contains(prompt, "`/opt/lore/lore remember") {
		t.Fatalf("prompt does not name the executable:\n%s", prompt)
	}
	if !strings.Contains(Prompt("/home/dev/demo"), "`lore remember") {
		t.Fatal("prompt without an executable should fall back to lore")
	}
}

func TestPromptNamesEveryFile(t *testing.T) {
	prompt := strings.ReplaceAll(Prompt("/home/dev/demo"), `\`, "/")
	for _, name := range bank.Files {
		if !strings.Contains(prompt, name) {
			t.Fatalf("prompt is missing %s:\n%s", name, prompt)
		}
	}
	if !strings.Contains(prompt, bank.JournalRel) {
		t.Fatalf("prompt does not mention the journal:\n%s", prompt)
	}
}
