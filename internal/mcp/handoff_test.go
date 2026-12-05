package mcp

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPHandoffRecentSearchAndForget(t *testing.T) {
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
	lines := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"lore_handoff","arguments":{"summary":"The installer is built but not run","next":["Run the Windows installer"],"source":"codex"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"lore_context","arguments":{"mode":"recent","maxBytes":6000}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"lore_search","arguments":{"query":"installer","limit":3}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"lore_remember","arguments":{"note":"remove this note"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"lore_forget","arguments":{"note":"remove this note"}}}`,
	}
	input.WriteString(strings.Join(lines, "\n") + "\n")
	var output bytes.Buffer
	if err := Serve(root, &input, &output); err != nil {
		t.Fatal(err)
	}
	replies := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(replies) != len(lines) {
		t.Fatalf("got %d replies:\n%s", len(replies), output.String())
	}
	toolsList := replies[1]
	for _, name := range []string{"lore_handoff", "lore_forget", "lore_search"} {
		if !strings.Contains(toolsList, name) {
			t.Fatalf("tools/list missing %s:\n%s", name, toolsList)
		}
	}
	if !strings.Contains(replies[3], "Run the Windows installer") {
		t.Fatalf("recent context missed the handoff:\n%s", replies[3])
	}
	if !strings.Contains(replies[4], "The installer is built") {
		t.Fatalf("search missed the handoff summary:\n%s", replies[4])
	}
	if !strings.Contains(replies[6], "Forgot 1 record") {
		t.Fatalf("forget reply:\n%s", replies[6])
	}
	wiki, err := os.ReadFile(filepath.Join(root, "wiki.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(wiki), "remove this note") {
		t.Fatalf("forgotten note is still in wiki:\n%s", wiki)
	}
}
