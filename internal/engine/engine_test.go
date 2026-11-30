package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lore/internal/bank"
	"lore/internal/state"
	"lore/internal/transcripts"
)

func demoProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n\ngo 1.23\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "cmd", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "demo", "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	t.Setenv("LORE_NO_SPAWN", "1")
	return root
}

func TestSyncWritesTheMemoryBank(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	result, err := Sync(root, now)
	if err != nil {
		t.Fatal(err)
	}
	if result.Files < 2 {
		t.Fatalf("indexed %d files", result.Files)
	}
	if len(result.Created) != 3 {
		t.Fatalf("created %v", result.Created)
	}
	agents := read(t, filepath.Join(root, bank.AgentsFile))
	if !strings.Contains(agents, bank.StartMarker) || !strings.Contains(agents, "wiki.md") {
		t.Fatalf("AGENTS.md missing the prompt:\n%s", agents)
	}
	wiki := read(t, filepath.Join(root, bank.WikiFile))
	if !strings.Contains(wiki, "## Recent sessions") || !strings.Contains(wiki, "## Decisions and notes") {
		t.Fatalf("wiki.md missing sections:\n%s", wiki)
	}
	if journal := read(t, bank.JournalPath(root)); !strings.Contains(journal, "No sessions captured yet") {
		t.Fatalf("the journal should exist and say it is empty:\n%s", journal)
	}
	index := read(t, filepath.Join(root, bank.IndexFile))
	if !strings.Contains(index, "cmd/demo/main.go") {
		t.Fatalf("index.md missing the entry point:\n%s", index)
	}
	if !strings.Contains(index, "Go module `demo`") {
		t.Fatalf("index.md missing the manifest:\n%s", index)
	}

	_, added, err := Remember(root, "Hooks run in the worker thread", now)
	if err != nil || !added {
		t.Fatalf("Remember = %v, %v", added, err)
	}
	if _, added, err = Remember(root, "Hooks run in the worker thread", now); err != nil || added {
		t.Fatalf("duplicate note changed the bank (%v, %v)", added, err)
	}
	wiki = read(t, filepath.Join(root, bank.WikiFile))
	if !strings.Contains(wiki, "Hooks run in the worker thread") {
		t.Fatalf("note missing from wiki:\n%s", wiki)
	}
	status, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	if status.Notes != 1 || !status.Agents || !status.Wiki || !status.Index {
		t.Fatalf("status = %+v", status)
	}

	second, err := Sync(root, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Updated) != 0 {
		t.Fatalf("a no-op sync rewrote %v", second.Updated)
	}
}

func TestPromptIsInjectedAtSessionStart(t *testing.T) {
	root := demoProject(t)
	out, err := HandleHook(root, HookInput{HookEventName: "SessionStart", CWD: root})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "additionalContext") || !strings.Contains(out, "wiki.md") || !strings.Contains(out, "journal.md") {
		t.Fatalf("session start output = %s", out)
	}
	quiet, err := HandleHook(root, HookInput{HookEventName: "Stop"})
	if err != nil || quiet != "" {
		t.Fatalf("Stop hook printed %q (%v)", quiet, err)
	}
}

func TestInstallRegistersBothHarnesses(t *testing.T) {
	root := demoProject(t)
	result, err := Install(root, `C:\Lore\lore.exe`)
	if err != nil {
		t.Fatal(err)
	}
	if !result.ClaudeHooks || !result.FreebuffMCP {
		t.Fatalf("install result = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "settings.local.json")); err != nil {
		t.Fatal("Claude settings were not written")
	}
	if _, err := os.Stat(filepath.Join(root, ".agents", "mcp.json")); err != nil {
		t.Fatal("Freebuff MCP config was not written")
	}
	gitignore := read(t, filepath.Join(root, ".gitignore"))
	if !strings.Contains(gitignore, "/.lore/") {
		t.Fatalf(".gitignore = %q", gitignore)
	}
}

func TestSyncRendersChangedFilesAndCoverage(t *testing.T) {
	root := demoProject(t)
	claude := os.Getenv("LORE_CLAUDE_DIR")
	dir := filepath.Join(claude, "-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(root, "src", "app.go")
	readMe := filepath.Join(root, "docs", "spec.md")
	fixture := strings.Join([]string{
		`{"type":"user","sessionId":"demo-1","timestamp":"2026-11-29T09:00:00Z","cwd":"` + strings.ReplaceAll(root, `\`, `\\`) + `","message":{"role":"user","content":"Add the queue"}}`,
		`{"type":"assistant","sessionId":"demo-1","timestamp":"2026-11-29T09:01:00Z","cwd":"` + strings.ReplaceAll(root, `\`, `\\`) + `","message":{"role":"assistant","content":[{"type":"text","text":"Added the queue."},{"type":"tool_use","name":"Read","input":{"file_path":"` + strings.ReplaceAll(readMe, `\`, `\\`) + `"}},{"type":"tool_use","name":"Write","input":{"file_path":"` + strings.ReplaceAll(edited, `\`, `\\`) + `"}}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "demo-1.jsonl"), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Sync(root, time.Now()); err != nil {
		t.Fatal(err)
	}
	wiki := read(t, filepath.Join(root, bank.WikiFile))
	if !strings.Contains(wiki, "Add the queue") {
		t.Fatalf("wiki.md lost the session headline:\n%s", wiki)
	}
	if strings.Contains(wiki, "- Changed:") || strings.Contains(wiki, "- Result:") {
		t.Fatalf("wiki.md should hold headlines, not the digest:\n%s", wiki)
	}
	journal := read(t, bank.JournalPath(root))
	if !strings.Contains(journal, "- Changed: `src/app.go`") {
		t.Fatalf("the journal lost the change:\n%s", journal)
	}
	if !strings.Contains(journal, "- Read: `docs/spec.md`") {
		t.Fatalf("the journal lost the read:\n%s", journal)
	}
	if strings.Contains(journal, "- Touched:") {
		t.Fatalf("a session with change information fell back to Touched:\n%s", journal)
	}
	status, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Coverage) != 1 || status.Coverage[0].Source != "claude-code" || status.Coverage[0].Matched != 1 {
		t.Fatalf("status coverage = %+v", status.Coverage)
	}
}

func TestWikiStaysShortAndTheJournalKeepsEverything(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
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
	wiki := wikiMarkdown(st)
	if strings.Contains(wiki, "note 00") {
		t.Fatalf("wiki.md kept the oldest note past its cap:\n%s", wiki)
	}
	if !strings.Contains(wiki, "older note(s)") {
		t.Fatalf("wiki.md does not say where the older notes went:\n%s", wiki)
	}
	if strings.Contains(wiki, "result 7") {
		t.Fatalf("wiki.md rendered a digest instead of a headline:\n%s", wiki)
	}
	if n := strings.Count(wiki, "· codex ·"); n != maxWikiSessions {
		t.Fatalf("wiki.md shows %d session headlines, want %d:\n%s", n, maxWikiSessions, wiki)
	}
	if !strings.Contains(wiki, bank.JournalRel) {
		t.Fatalf("wiki.md does not point at the journal:\n%s", wiki)
	}
	journal := journalMarkdown(root, st)
	if !strings.Contains(journal, "session 7") || !strings.Contains(journal, "result 7") {
		t.Fatalf("the journal dropped an older session:\n%s", journal)
	}
	if !strings.Contains(journal, "result 0") {
		t.Fatalf("the journal dropped the newest digest:\n%s", journal)
	}
}

func TestSyncRefusesToOverwriteCorruptState(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	broken := "{ this is not json"
	if err := os.WriteFile(state.Path(root), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(root, now); err == nil {
		t.Fatal("Sync accepted a corrupt state file")
	}
	raw, err := os.ReadFile(state.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != broken {
		t.Fatalf("corrupt state was overwritten:\n%s", raw)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
