package transcripts

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEverySourceHasAUniqueName(t *testing.T) {
	seen := map[string]bool{}
	for _, src := range allSources {
		name := src.Name()
		if name == "" {
			t.Fatalf("%T has no name", src)
		}
		if seen[name] {
			t.Fatalf("%q is used by two sources", name)
		}
		seen[name] = true
	}
}

func TestCollectReadsClaudeSessionsForThisProject(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(t.TempDir(), "-project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"type":"user","sessionId":"s1","timestamp":"2026-11-29T10:00:00Z","cwd":"` + slash(root) + `","message":{"role":"user","content":"Fix the hook timeout"}}`,
		`{"type":"assistant","sessionId":"s1","timestamp":"2026-11-29T10:01:00Z","cwd":"` + slash(root) + `","message":{"role":"assistant","content":[{"type":"text","text":"Updated the hook."},{"type":"tool_use","name":"Edit","input":{"file_path":"` + slash(filepath.Join(root, "src", "main.go")) + `"}}]}}`,
		`{"type":"user","sessionId":"s1","timestamp":"2026-11-29T10:02:00Z","cwd":"` + slash(root) + `","isMeta":true,"message":{"role":"user","content":"<system-reminder>noise</system-reminder>"}}`,
	}
	path := filepath.Join(dir, "s1.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.jsonl")
	otherLine := `{"type":"user","sessionId":"s2","timestamp":"2026-11-29T10:00:00Z","cwd":"` + slash(filepath.Join(t.TempDir(), "elsewhere")) + `","message":{"role":"user","content":"Not this project"}}`
	if err := os.WriteFile(other, []byte(otherLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LORE_CLAUDE_DIR", filepath.Dir(dir))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("LORE_FREEBUFF_DESKTOP_DIR", filepath.Join(t.TempDir(), "missing"))

	sessions, seen, diag := Collect(root, nil)
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1: %+v", len(sessions), sessions)
	}
	if cov := coverageFor(diag, "claude-code"); cov == nil || cov.Seen != 2 || cov.Matched != 1 || cov.Other != 1 {
		t.Fatalf("coverage = %+v, want two transcripts read and one for another folder", diag.Coverage)
	}
	session := sessions[0]
	if session.Title != "Fix the hook timeout" {
		t.Fatalf("title = %q", session.Title)
	}
	if session.Did != "Updated the hook." {
		t.Fatalf("did = %q", session.Did)
	}
	if len(session.Files) != 1 || session.Files[0] != "src/main.go" {
		t.Fatalf("files = %v", session.Files)
	}
	if len(session.Asked) != 1 {
		t.Fatalf("meta message leaked into asked: %v", session.Asked)
	}
	if len(seen) != 2 {
		t.Fatalf("seen %d files, want 2", len(seen))
	}

	again, _, _ := Collect(root, seen)
	if len(again) != 0 {
		t.Fatalf("unchanged transcripts were read again: %+v", again)
	}
}

func TestDigestsRedactCredentials(t *testing.T) {
	secrets := []string{
		"Use sk-proj-abcdefghijklmnopqrstuvwxyz to call it",
		"export GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"password = \"hunter2secret\" then restart",
		"Authorization: Bearer abcdefghijklmnopqrstuvwxyz123456",
		"AKIAIOSFODNN7EXAMPLE is the access key",
	}
	for _, input := range secrets {
		got := clean(input)
		if !strings.Contains(got, "[redacted]") {
			t.Fatalf("clean(%q) = %q, want a redaction", input, got)
		}
		for _, field := range []string{"abcdefghijklmnopqrstuvwxyz", "hunter2secret", "AKIAIOSFODNN7EXAMPLE"} {
			if strings.Contains(got, field) {
				t.Fatalf("clean(%q) leaked %q: %q", input, field, got)
			}
		}
	}
	// A short word after a key name is prose, not a credential.
	if got := clean("we keep the token: in memory"); !strings.Contains(got, "in memory") {
		t.Fatalf("clean redacted prose: %q", got)
	}
}

func TestAskedKeepsTheFirstRequestsAndTheLatest(t *testing.T) {
	session := Session{}
	for _, text := range []string{"one", "two", "three", "four", "five", "six"} {
		addAsked(&session, text)
	}
	want := []string{"one", "two", "three", "six"}
	if len(session.Asked) != len(want) {
		t.Fatalf("asked = %v", session.Asked)
	}
	for i := range want {
		if session.Asked[i] != want[i] {
			t.Fatalf("asked = %v, want %v", session.Asked, want)
		}
	}
	if session.Title != "one" {
		t.Fatalf("title = %q", session.Title)
	}
}

func TestCleanDropsInjectedContext(t *testing.T) {
	text := clean("<system-reminder>hidden</system-reminder>\nCaveat: local\nReal request")
	if text != "Real request" {
		t.Fatalf("clean = %q", text)
	}
	if !ignorable("Lore keeps this project's memory in three files:") {
		t.Fatal("Lore's own prompt should be ignored as evidence")
	}
	if ignorable("Add a hook for Freebuff") {
		t.Fatal("a real request was ignored")
	}
	if !ignorable("<command-args></command-args>") {
		t.Fatal("an empty command wrapper should be ignored as evidence")
	}
}

func TestClaudeCommandWrapperDoesNotBecomeATitle(t *testing.T) {
	root := t.TempDir()
	claude, _, _ := isolateTranscripts(t)
	writeLines(t, filepath.Join(claude, "-commands", "commands.jsonl"),
		`{"type":"user","sessionId":"cmd-1","timestamp":"2026-11-29T09:00:00Z","cwd":"`+slash(root)+`","message":{"role":"user","content":"<command-name>/review</command-name>\n<command-args></command-args>"}}`,
		`{"type":"assistant","sessionId":"cmd-1","timestamp":"2026-11-29T09:01:00Z","cwd":"`+slash(root)+`","message":{"role":"assistant","content":"Ready."}}`,
		`{"type":"user","sessionId":"cmd-1","timestamp":"2026-11-29T09:02:00Z","cwd":"`+slash(root)+`","message":{"role":"user","content":"<command-args>audit the hooks</command-args>"}}`,
		`{"type":"assistant","sessionId":"cmd-1","timestamp":"2026-11-29T09:03:00Z","cwd":"`+slash(root)+`","message":{"role":"assistant","content":"Audited the hooks."}}`,
	)

	sessions, _, _ := Collect(root, nil)
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	session := sessions[0]
	if session.Title != "audit the hooks" {
		t.Fatalf("title = %q, want the command arguments", session.Title)
	}
	if len(session.Asked) != 1 || session.Asked[0] != "audit the hooks" {
		t.Fatalf("asked = %v, want only the real command argument", session.Asked)
	}
}

func TestUnreadableStoresAreReported(t *testing.T) {
	root := t.TempDir()
	blocked := func(name string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("not a directory"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	t.Setenv("LORE_CLAUDE_DIR", blocked("claude"))
	t.Setenv("LORE_CODEX_DIR", blocked("codex"))
	t.Setenv("LORE_FREEBUFF_DIR", blocked("freebuff"))
	t.Setenv("LORE_FREEBUFF_DESKTOP_DIR", filepath.Join(t.TempDir(), "freebuff-desktop"))

	_, _, diag := Collect(root, nil)
	joined := strings.Join(diag.Issues, "\n")
	for _, source := range []string{"Claude Code store", "Codex store", "Freebuff CLI store"} {
		if !strings.Contains(joined, source) {
			t.Fatalf("unreadable %s was silent: %+v", source, diag.Issues)
		}
	}
}

func slash(path string) string {
	return strings.ReplaceAll(path, `\`, `\\`)
}

// isolateTranscripts points every reader at a temporary root so a test never
// reads the machine's real conversations.
func isolateTranscripts(t *testing.T) (claude, codex, freebuff string) {
	t.Helper()
	claude = filepath.Join(t.TempDir(), "claude")
	codex = filepath.Join(t.TempDir(), "codex")
	freebuff = filepath.Join(t.TempDir(), "freebuff")
	t.Setenv("LORE_CLAUDE_DIR", claude)
	t.Setenv("LORE_CODEX_DIR", codex)
	t.Setenv("LORE_FREEBUFF_DIR", freebuff)
	t.Setenv("LORE_FREEBUFF_DESKTOP_DIR", filepath.Join(t.TempDir(), "freebuff-desktop"))
	t.Setenv("LORE_GEMINI_DIR", filepath.Join(t.TempDir(), "gemini"))
	return claude, codex, freebuff
}

func writeText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	writeText(t, path, strings.Join(lines, "\n")+"\n")
}

// The fixture mirrors a Codex rollout: session_meta first, then response_item
// entries and a final event_msg agent_message.
func TestCollectReadsCodexRollouts(t *testing.T) {
	root := filepath.Join(t.TempDir(), "queue")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	_, codex, _ := isolateTranscripts(t)
	path := filepath.Join(codex, "2026", "11", "29", "rollout-2026-11-29T08-00-00-codex-1.jsonl")
	writeLines(t, path,
		`{"timestamp":"2026-11-29T08:00:00Z","type":"session_meta","payload":{"id":"codex-1","timestamp":"2026-11-29T08:00:00Z","cwd":"`+slash(root)+`"}}`,
		`{"timestamp":"2026-11-29T08:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Wire the retry into the queue"}]}}`,
		`{"timestamp":"2026-11-29T08:02:00Z","type":"response_item","payload":{"type":"function_call","name":"apply_patch","arguments":"{\"patch\":\"*** Begin Patch\\n*** Update File: internal/queue.go\\n*** End Patch\"}"}}`,
		`{"timestamp":"2026-11-29T08:02:30Z","type":"response_item","payload":{"type":"function_call","name":"read_file","arguments":"{\"file_path\":\"cmd/queue/main.go\"}"}}`,
		`{"timestamp":"2026-11-29T08:02:40Z","type":"response_item","payload":{"type":"function_call","name":"read_file","arguments":"{\"file_path\":\"../../escape.go\"}"}}`,
		`{"timestamp":"2026-11-29T08:03:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Wired retries into the queue and added a test."}]}}`,
		`{"timestamp":"2026-11-29T08:04:00Z","type":"event_msg","payload":{"type":"agent_message","message":"Done: retries are wired."}}`,
	)

	sessions, seen, _ := Collect(root, nil)
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1: %+v", len(sessions), sessions)
	}
	session := sessions[0]
	if session.Source != "codex" {
		t.Fatalf("source = %q", session.Source)
	}
	if session.ID != "codex-1" {
		t.Fatalf("id = %q", session.ID)
	}
	if session.Title != "Wire the retry into the queue" {
		t.Fatalf("title = %q", session.Title)
	}
	if session.Did != "Done: retries are wired." {
		t.Fatalf("did = %q", session.Did)
	}
	if len(session.Files) != 2 || session.Files[0] != "internal/queue.go" || session.Files[1] != "cmd/queue/main.go" {
		t.Fatalf("files = %v (want the apply_patch path, the direct file_path, and no ../ escape)", session.Files)
	}
	if len(session.Changed) != 1 || session.Changed[0] != "internal/queue.go" {
		t.Fatalf("changed = %v, want only the apply_patch path", session.Changed)
	}
	if len(session.Read) != 1 || session.Read[0] != "cmd/queue/main.go" {
		t.Fatalf("read = %v, want the inspected file", session.Read)
	}
	if session.Records != 3 {
		t.Fatalf("records = %d, want the two messages and the agent_message", session.Records)
	}
	if got := session.Ended.UTC().Format(time.RFC3339); got != "2026-11-29T08:04:00Z" {
		t.Fatalf("ended = %s", got)
	}
	if session.File != path {
		t.Fatalf("file = %q, want %q", session.File, path)
	}
	if len(seen) != 1 {
		t.Fatalf("seen = %v", seen)
	}

	again, _, _ := Collect(root, seen)
	if len(again) != 0 {
		t.Fatalf("unchanged rollout was read again: %+v", again)
	}
}

func TestCodexIgnoresOtherProjectsMissingMetaAndUnchangedFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	_, codex, _ := isolateTranscripts(t)
	other := filepath.Join(t.TempDir(), "elsewhere")
	writeLines(t, filepath.Join(codex, "other.jsonl"),
		`{"timestamp":"2026-11-29T08:00:00Z","type":"session_meta","payload":{"id":"codex-other","cwd":"`+slash(other)+`"}}`,
		`{"timestamp":"2026-11-29T08:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Not this project"}]}}`,
	)
	// A rollout without session_meta has no project, so it must be skipped.
	writeLines(t, filepath.Join(codex, "meta-less.jsonl"),
		`{"timestamp":"2026-11-29T08:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Orphan rollout"}]}}`,
	)
	writeLines(t, filepath.Join(codex, "ours.jsonl"),
		`{"timestamp":"2026-11-29T08:00:00Z","type":"session_meta","payload":{"id":"codex-ours","cwd":"`+slash(root)+`"}}`,
		`{"timestamp":"2026-11-29T08:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Only this one"}]}}`,
	)

	sessions, seen, _ := Collect(root, nil)
	if len(sessions) != 1 || sessions[0].ID != "codex-ours" {
		t.Fatalf("got %+v, want only codex-ours", sessions)
	}
	if len(seen) != 3 {
		t.Fatalf("seen %d rollouts, want all three considered", len(seen))
	}
	again, _, _ := Collect(root, seen)
	if len(again) != 0 {
		t.Fatalf("unchanged rollouts were read again: %+v", again)
	}
}

func TestCollectReadsFreebuffCLIChats(t *testing.T) {
	root := filepath.Join(t.TempDir(), "NotesApp")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, freebuff := isolateTranscripts(t)
	// Freebuff stores chats per project folder name, so the match must not
	// depend on the folder's case.
	wallet := filepath.Join(freebuff, "notesapp", "chats", "2026-11-29T08-00-00", "chat-messages.json")
	writeText(t, wallet, `[
  {"role":"system","content":"You are a coding agent."},
  {"role":"user","content":"Add a --tag flag to search"},
  {"role":"assistant","content":[{"type":"text","text":"Added --tag and a test."}]},
  {"role":"user","content":[{"type":"text","text":"Update the README too"}]},
  {"role":"assistant","content":"Updated the README."}
]`)
	wrapper := filepath.Join(freebuff, "notesapp", "chats", "chat-wrapper", "chat-messages.json")
	writeText(t, wrapper, `{"messages":[{"role":"user","content":"Wrapper chat about retries"},{"role":"assistant","content":[{"type":"text","text":"Wrapper reply."}]}]}`)

	sessions, seen, _ := Collect(root, nil)
	if len(sessions) != 2 {
		t.Fatalf("got %d sessions, want 2: %+v", len(sessions), sessions)
	}
	byID := map[string]Session{}
	for _, session := range sessions {
		byID[session.ID] = session
	}
	first, ok := byID["2026-11-29T08-00-00"]
	if !ok {
		t.Fatalf("array-form chat missing: %+v", sessions)
	}
	if first.Source != "freebuff" {
		t.Fatalf("source = %q", first.Source)
	}
	if first.Title != "Add a --tag flag to search" {
		t.Fatalf("title = %q", first.Title)
	}
	if first.Did != "Updated the README." {
		t.Fatalf("did = %q", first.Did)
	}
	if len(first.Asked) != 2 || first.Asked[0] != "Add a --tag flag to search" || first.Asked[1] != "Update the README too" {
		t.Fatalf("asked = %v", first.Asked)
	}
	if first.Records != 4 {
		t.Fatalf("records = %d, want the four user/assistant messages", first.Records)
	}
	if first.Started.IsZero() || !first.Started.Equal(first.Ended) {
		t.Fatalf("timestamps = %s..%s, want the chat file's time", first.Started, first.Ended)
	}
	wrapped, ok := byID["chat-wrapper"]
	if !ok || wrapped.Title != "Wrapper chat about retries" || wrapped.Did != "Wrapper reply." {
		t.Fatalf("wrapper-form chat missing or wrong: %+v", wrapped)
	}
	if len(seen) != 2 {
		t.Fatalf("seen = %v", seen)
	}

	again, _, _ := Collect(root, seen)
	if len(again) != 0 {
		t.Fatalf("unchanged chats were read again: %+v", again)
	}
}

func TestFreebuffIgnoresOtherProjectsAndUnreadableChats(t *testing.T) {
	root := filepath.Join(t.TempDir(), "notesapp")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, freebuff := isolateTranscripts(t)
	writeText(t, filepath.Join(freebuff, "other-app", "chats", "c1", "chat-messages.json"),
		`[{"role":"user","content":"Other project's chat"}]`)
	broken := filepath.Join(freebuff, "notesapp", "chats", "broken", "chat-messages.json")
	writeText(t, broken, `{not json`)
	// An object without a messages array is not a chat either.
	writeText(t, filepath.Join(freebuff, "notesapp", "chats", "empty", "chat-messages.json"), `{"id":"empty"}`)

	sessions, seen, diag := Collect(root, nil)
	if len(sessions) != 0 {
		t.Fatalf("got sessions from other projects or broken files: %+v", sessions)
	}
	if _, ok := seen[StampVersion+broken]; ok {
		t.Fatal("the unreadable chat was stamped, so its diagnostic would disappear")
	}
	joined := strings.Join(diag.Issues, "\n")
	if !strings.Contains(joined, "freebuff store") || !strings.Contains(joined, "broken") {
		t.Fatalf("the unreadable chat was silent: %+v", diag.Issues)
	}
}

func TestCollectCapturesSessionsStartedBelowTheProject(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	sub := filepath.Join(root, "backend", "api")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	claude, _, _ := isolateTranscripts(t)
	writeLines(t, filepath.Join(claude, "-sub", "sub.jsonl"),
		`{"type":"user","sessionId":"sub-1","timestamp":"2026-11-29T09:00:00Z","cwd":"`+slash(sub)+`","message":{"role":"user","content":"Work in the API folder"}}`,
		`{"type":"assistant","sessionId":"sub-1","timestamp":"2026-11-29T09:01:00Z","cwd":"`+slash(sub)+`","message":{"role":"assistant","content":[{"type":"text","text":"Done in the subfolder."}]}}`,
	)

	sessions, _, diag := Collect(root, nil)
	if len(sessions) != 1 || sessions[0].ID != "sub-1" {
		t.Fatalf("a session started below the project was dropped: %+v", sessions)
	}
	if cov := coverageFor(diag, "claude-code"); cov == nil || cov.Seen != 1 || cov.Matched != 1 || cov.Other != 0 {
		t.Fatalf("coverage = %+v", diag.Coverage)
	}
}

func TestCollectCapturesSessionsInGitWorktrees(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
	}
	runGit("init", "-q", root)
	runGit("-C", root, "config", "user.email", "test@example.com")
	runGit("-C", root, "config", "user.name", "Test")
	writeText(t, filepath.Join(root, "main.go"), "package main\n")
	runGit("-C", root, "add", ".")
	runGit("-C", root, "commit", "-qm", "start")
	worktree := filepath.Join(t.TempDir(), "app-feature")
	runGit("-C", root, "worktree", "add", "-q", worktree)

	claude, _, _ := isolateTranscripts(t)
	writeLines(t, filepath.Join(claude, "-worktree", "wt.jsonl"),
		`{"type":"user","sessionId":"wt-1","timestamp":"2026-11-29T09:00:00Z","cwd":"`+slash(worktree)+`","message":{"role":"user","content":"Fix the parser on the feature branch"}}`,
		`{"type":"assistant","sessionId":"wt-1","timestamp":"2026-11-29T09:01:00Z","cwd":"`+slash(worktree)+`","message":{"role":"assistant","content":[{"type":"text","text":"Fixed it."}]}}`,
	)

	sessions, _, diag := Collect(root, nil)
	if len(sessions) != 1 || sessions[0].ID != "wt-1" {
		list, _ := exec.Command("git", "-C", root, "worktree", "list", "--porcelain").CombinedOutput()
		t.Fatalf("a worktree session was dropped: %+v (root=%q worktree=%q list=%s diag=%+v)", sessions, root, worktree, list, diag)
	}
	if cov := coverageFor(diag, "claude-code"); cov == nil || cov.Matched != 1 {
		t.Fatalf("coverage = %+v", diag.Coverage)
	}
}

func TestSymlinkedProjectRootMatchesAndRelativizesFiles(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "project-link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot create a directory symlink: %v", err)
	}
	file := filepath.Join(real, "src", "main.go")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, ok := relPath(link, file)
	if !ok || got != "src/main.go" {
		t.Fatalf("relPath(%q, %q) = %q, %v", link, file, got, ok)
	}
	if got, ok := relPath(link, filepath.Join(real, "src", "new.go")); !ok || got != "src/new.go" {
		t.Fatalf("relPath for a new file = %q, %v", got, ok)
	}
	c := &collector{root: link, matchRoot: canonicalPath(link)}
	if !c.owns(filepath.Join(real, "src")) {
		t.Fatal("a session at the real project path was not owned by a symlinked root")
	}
	outside := t.TempDir()
	escape := filepath.Join(real, "escape")
	if err := os.Symlink(outside, escape); err == nil {
		if c.owns(escape) {
			t.Fatal("a symlink inside the project that points outside was owned")
		}
		if err := os.WriteFile(filepath.Join(outside, "secret.go"), []byte("package secret\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, ok := relPath(link, "escape/secret.go"); ok {
			t.Fatalf("a relative path through an escaping symlink was accepted as %q", got)
		}
	}

	claude, _, _ := isolateTranscripts(t)
	newFile := filepath.Join(real, "src", "new.go")
	writeLines(t, filepath.Join(claude, "-link", "link.jsonl"),
		`{"type":"user","sessionId":"link-1","timestamp":"2026-11-29T09:00:00Z","cwd":"`+slash(real)+`","message":{"role":"user","content":"Add the file"}}`,
		`{"type":"assistant","sessionId":"link-1","timestamp":"2026-11-29T09:01:00Z","cwd":"`+slash(real)+`","message":{"role":"assistant","content":[{"type":"tool_use","name":"Write","input":{"file_path":"`+slash(newFile)+`"}}]}}`,
	)
	sessions, _, _ := Collect(link, nil)
	if len(sessions) != 1 || len(sessions[0].Files) != 1 || sessions[0].Files[0] != "src/new.go" {
		t.Fatalf("symlinked root session files = %+v", sessions)
	}
}

func TestDigestSeparatesChangedFilesFromReadFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	claude, _, _ := isolateTranscripts(t)
	readMe := filepath.Join(root, "docs", "spec.md")
	edited := filepath.Join(root, "src", "queue.go")
	writeLines(t, filepath.Join(claude, "-files", "s1.jsonl"),
		`{"type":"user","sessionId":"files-1","timestamp":"2026-11-29T09:00:00Z","cwd":"`+slash(root)+`","message":{"role":"user","content":"Update the queue"}}`,
		`{"type":"assistant","sessionId":"files-1","timestamp":"2026-11-29T09:01:00Z","cwd":"`+slash(root)+`","message":{"role":"assistant","content":[{"type":"tool_use","name":"Read","input":{"file_path":"`+slash(readMe)+`"}},{"type":"tool_use","name":"Edit","input":{"file_path":"`+slash(edited)+`"}}]}}`,
	)

	sessions, _, _ := Collect(root, nil)
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	session := sessions[0]
	if len(session.Changed) != 1 || session.Changed[0] != "src/queue.go" {
		t.Fatalf("changed = %v", session.Changed)
	}
	if len(session.Read) != 1 || session.Read[0] != "docs/spec.md" {
		t.Fatalf("read = %v", session.Read)
	}
	if len(session.Files) != 2 {
		t.Fatalf("files = %v, want both paths in the union", session.Files)
	}
}

func TestDigestCountsPathsBeyondTheCap(t *testing.T) {
	root := t.TempDir()
	session := Session{}
	for i := 0; i < 15; i++ {
		addChanged(&session, root, filepath.Join(root, "src", fmt.Sprintf("f%02d.go", i)))
	}
	if len(session.Changed) != maxPaths || session.ChangedMore != 3 {
		t.Fatalf("changed = %d (+%d), want %d (+3)", len(session.Changed), session.ChangedMore, maxPaths)
	}
	// A file that was read and then changed is a change, not a read.
	addRead(&session, root, filepath.Join(root, "src", "f00.go"))
	if len(session.Read) != 0 || session.ReadMore != 0 {
		t.Fatalf("read = %v (+%d), want none", session.Read, session.ReadMore)
	}
}

func TestAddCoverageKeepsACensusPerSource(t *testing.T) {
	prev := []Coverage{{Source: "claude-code", Seen: 10, Matched: 2, Other: 8}}
	got := AddCoverage(prev, []Coverage{
		{Source: "claude-code", Seen: 1, Matched: 1},
		{Source: "codex", Seen: 3, Matched: 1, Other: 2},
	})
	if len(got) != 2 {
		t.Fatalf("coverage = %+v", got)
	}
	if got[0] != (Coverage{Source: "claude-code", Seen: 11, Matched: 3, Other: 8}) {
		t.Fatalf("claude-code coverage = %+v", got[0])
	}
	if got[1].Source != "codex" || got[1].Other != 2 {
		t.Fatalf("codex coverage = %+v", got[1])
	}
	// A sync that read nothing keeps the previous census.
	if again := AddCoverage(got, nil); len(again) != 2 || again[0].Seen != 11 {
		t.Fatalf("coverage after an empty sync = %+v", again)
	}
}

func TestSourcesHaveUniqueLowercaseNames(t *testing.T) {
	seen := map[string]bool{}
	for _, src := range allSources {
		name := src.Name()
		if name == "" {
			t.Fatalf("%T has no source name", src)
		}
		if name != strings.ToLower(name) {
			t.Fatalf("source name %q is not lowercase", name)
		}
		if seen[name] {
			t.Fatalf("duplicate source name %q", name)
		}
		seen[name] = true
	}
	for _, want := range []string{"claude-code", "codex", "freebuff", "freebuff-desktop", "aider", "gemini"} {
		if !seen[want] {
			t.Fatalf("source %q is not registered; status order would change", want)
		}
	}
}

func coverageFor(diag Diagnostics, source string) *Coverage {
	for i := range diag.Coverage {
		if diag.Coverage[i].Source == source {
			return &diag.Coverage[i]
		}
	}
	return nil
}
