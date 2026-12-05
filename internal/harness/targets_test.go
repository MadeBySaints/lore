package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstructionTargetsAreManagedAndPreserveUserText(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "CLAUDE.md")
	if err := os.WriteFile(path, []byte("# My rules\n\nKeep me.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	body := "Read wiki.md before planning."
	changed, err := InstallInstructionTargets(root, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 4 {
		t.Fatalf("changed = %v, want four targets", changed)
	}
	for _, rel := range []string{"CLAUDE.md", "GEMINI.md", ".github/copilot-instructions.md", ".cursor/rules/lore.mdc"} {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		text := string(raw)
		if !strings.Contains(text, body) || !strings.Contains(text, "<!-- lore:end -->") {
			t.Fatalf("%s has no managed block:\n%s", rel, text)
		}
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "Keep me.") {
		t.Fatalf("user text was lost:\n%s", raw)
	}
	if !strings.Contains(string(raw), "# My rules") {
		t.Fatalf("user heading was lost:\n%s", raw)
	}
	again, err := InstallInstructionTargets(root, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("a second install changed %v", again)
	}
}
