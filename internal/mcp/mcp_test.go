package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lore/internal/bank"
	"lore/internal/brief"
)

func TestMCPInitializeListAndRemember(t *testing.T) {
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	t.Setenv("LORE_FREEBUFF_DESKTOP_DIR", filepath.Join(t.TempDir(), "freebuff-desktop"))
	t.Setenv("LORE_GEMINI_DIR", filepath.Join(t.TempDir(), "gemini"))
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var input bytes.Buffer
	input.WriteString(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n")
	input.WriteString(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n")
	input.WriteString(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"lore_remember","arguments":{"note":"Freebuff reads AGENTS.md at session start"}}}` + "\n")
	input.WriteString(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"lore_context","arguments":{}}}` + "\n")
	var output bytes.Buffer
	if err := Serve(root, &input, &output); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d replies:\n%s", len(lines), output.String())
	}
	var init struct {
		Result struct {
			ServerInfo struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &init); err != nil {
		t.Fatal(err)
	}
	if init.Result.ServerInfo.Name != "lore" {
		t.Fatalf("serverInfo = %+v", init.Result.ServerInfo)
	}
	if !strings.Contains(lines[1], "lore_context") {
		t.Fatalf("tools/list = %s", lines[1])
	}
	if !strings.Contains(lines[2], "Recorded in") {
		t.Fatalf("remember reply = %s", lines[2])
	}
	if !strings.Contains(lines[3], "wiki.md") || !strings.Contains(lines[3], "index.md") {
		t.Fatalf("context reply = %s", lines[3])
	}
	raw, err := os.ReadFile(filepath.Join(root, "wiki.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "Freebuff reads AGENTS.md at session start") {
		t.Fatal("note did not reach wiki.md")
	}
}

func TestSearchReadsTheJournal(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".lore"), 0o755); err != nil {
		t.Fatal(err)
	}
	journal := "## 1 Nov 2026 · codex · archived\n\n- Result: the migration is additive\n"
	if err := os.WriteFile(bank.JournalPath(root), []byte(journal), 0o644); err != nil {
		t.Fatal(err)
	}
	hits := brief.Search(root, "migration is additive", 8)
	if !strings.Contains(hits, bank.JournalRel) {
		t.Fatalf("search ignored the journal: %s", hits)
	}
}

func TestSearchCapsFileHits(t *testing.T) {
	root := t.TempDir()
	var wiki strings.Builder
	for i := 0; i < 60; i++ {
		wiki.WriteString("needle line\n")
	}
	if err := os.WriteFile(filepath.Join(root, "wiki.md"), []byte(wiki.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if hits := strings.Count(brief.Search(root, "needle", 8), "wiki.md:"); hits != 12 {
		t.Fatalf("search returned %d hits, want the 12 file-line cap", hits)
	}
}

func TestUnknownMethodReturnsAnError(t *testing.T) {
	t.Setenv("LORE_NO_SPAWN", "1")
	root := t.TempDir()
	var input bytes.Buffer
	input.WriteString(`{"jsonrpc":"2.0","id":9,"method":"nope"}` + "\n")
	var output bytes.Buffer
	if err := Serve(root, &input, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "-32601") {
		t.Fatalf("reply = %s", output.String())
	}
}
