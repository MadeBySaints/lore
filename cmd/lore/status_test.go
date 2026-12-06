package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusPrintsPreservedConflicts(t *testing.T) {
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	root := portfolioTestProject(t, "conflicted", "status marker")
	conflicts := filepath.Join(root, ".lore", "conflicts")
	if err := os.MkdirAll(conflicts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conflicts, "wiki.md.20261206-120000.md"), []byte("old block\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = writer
	cmdStatus([]string{"--project", root})
	writer.Close()
	os.Stdout = old
	out, _ := io.ReadAll(reader)
	if !strings.Contains(string(out), "Preserved:  1 block(s) in .lore/conflicts need review") {
		t.Fatalf("status did not report the conflict:\n%s", out)
	}
}
