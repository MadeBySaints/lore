package transcripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeminiReportsMalformedTranscriptAndDoesNotCountItAsMatched(t *testing.T) {
	root := t.TempDir()
	gemini := filepath.Join(t.TempDir(), "gemini")
	project := filepath.Join(gemini, "tmp", "demo")
	chats := filepath.Join(project, "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".project_root"), []byte(root+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(chats, "broken.jsonl"), `{"sessionId":"partial","type":"user","content":"A valid prompt"}`+"\n"+`{"sessionId":"partial",`)
	isolateTranscripts(t)
	t.Setenv("LORE_GEMINI_DIR", gemini)

	sessions, seen, diag := Collect(root, nil)
	if len(sessions) != 0 {
		t.Fatalf("malformed transcript produced sessions: %+v", sessions)
	}
	assertGeminiBroken(t, diag)
	// A malformed read must not be stamped; the next sync reports it again.
	_, _, diag = Collect(root, seen)
	assertGeminiBroken(t, diag)
}

func assertGeminiBroken(t *testing.T, diag Diagnostics) {
	t.Helper()
	joined := strings.Join(diag.Issues, "\n")
	if !strings.Contains(joined, "gemini") || !strings.Contains(joined, "broken.jsonl") {
		t.Fatalf("malformed Gemini transcript was silent: %+v", diag.Issues)
	}
	if cov := coverageFor(diag, "gemini"); cov != nil && cov.Matched != 0 {
		t.Fatalf("malformed Gemini transcript counted as matched: %+v", diag.Coverage)
	}
}

func TestGeminiReadsJSONLAndLegacyJSONForThisProject(t *testing.T) {
	root := t.TempDir()
	gemini := filepath.Join(t.TempDir(), "gemini")
	project := filepath.Join(gemini, "tmp", "demo")
	chats := filepath.Join(project, "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".project_root"), []byte(root+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(chats, "session-2026-12-01T10-00-abcd.jsonl"),
		`{"sessionId":"g1","startTime":"2026-12-01T10:00:00Z","lastUpdated":"2026-12-01T10:05:00Z"}`,
		`{"id":"m1","type":"user","timestamp":"2026-12-01T10:00:30Z","content":"Add the retry"}`,
		`{"id":"m2","type":"gemini","timestamp":"2026-12-01T10:01:00Z","model":"gemini-2.5-pro","content":[{"text":"Wired the retry and added a test."}]}`,
	)
	writeText(t, filepath.Join(chats, "legacy.json"), `{
  "sessionId": "g2",
  "startTime": "2026-11-30T09:00:00Z",
  "lastUpdated": "2026-11-30T09:02:00Z",
  "messages": [
    {"id":"l1","type":"user","timestamp":"2026-11-30T09:00:10Z","content":"Update the docs"},
    {"id":"l2","type":"gemini","timestamp":"2026-11-30T09:01:00Z","content":"Updated the README."}
  ]
}`)
	// A different project in the same Gemini store must not be read.
	other := filepath.Join(gemini, "tmp", "other")
	if err := os.MkdirAll(filepath.Join(other, "chats"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, ".project_root"), []byte(filepath.Join(t.TempDir(), "elsewhere")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(other, "chats", "session.jsonl"),
		`{"sessionId":"other","type":"user","content":"not this project"}`,
	)
	isolateTranscripts(t)
	t.Setenv("LORE_GEMINI_DIR", gemini)

	sessions, _, diag := Collect(root, nil)
	if len(sessions) != 2 {
		t.Fatalf("got %d sessions, want 2: %+v", len(sessions), sessions)
	}
	byID := map[string]Session{}
	for _, session := range sessions {
		byID[session.ID] = session
	}
	first, ok := byID["g1"]
	if !ok || first.Title != "Add the retry" || !strings.Contains(first.Did, "Wired the retry") {
		t.Fatalf("jsonl session = %+v", first)
	}
	second, ok := byID["g2"]
	if !ok || second.Title != "Update the docs" || second.Did != "Updated the README." {
		t.Fatalf("legacy session = %+v", second)
	}
	if cov := coverageFor(diag, "gemini"); cov == nil || cov.Matched != 2 {
		t.Fatalf("gemini coverage = %+v", diag.Coverage)
	}
}
