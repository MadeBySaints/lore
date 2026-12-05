package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHookExecutableMustExist(t *testing.T) {
	root := t.TempDir()
	if _, err := InstallClaude(root, filepath.Join(t.TempDir(), "missing", "lore.exe")); err != nil {
		t.Fatal(err)
	}
	if ClaudeInstalled(root) {
		t.Fatal("a missing hook executable was reported as healthy")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InstallClaude(root, exe); err != nil {
		t.Fatal(err)
	}
	if !ClaudeInstalled(root) {
		t.Fatal("a runnable hook set was reported as unhealthy")
	}
	if events, commands := ClaudeHookInfo(root); events != len(ClaudeEvents()) || len(commands) == 0 {
		t.Fatalf("hook info = %d events, %d commands", events, len(commands))
	}
}

func TestInstructionTargetConflictIsPreserved(t *testing.T) {
	root := t.TempDir()
	if _, err := InstallInstructionTargets(root, "first prompt"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "CLAUDE.md")
	text := read(t, path)
	text = strings.Replace(text, "first prompt", "my hand edit", 1)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallInstructionTargets(root, "second prompt"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, path), "second prompt") {
		t.Fatal("the new prompt was not installed")
	}
	conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "CLAUDE.md.*.md"))
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %v", conflicts)
	}
	if !strings.Contains(read(t, conflicts[0]), "my hand edit") {
		t.Fatal("the hand-edited block was not preserved")
	}
}

func TestInstructionTargetMarkerProseIsPreservedOnFirstInstall(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "CLAUDE.md")
	seed := "# My rules\n\nThese are my notes.\n\n<!-- lore:start -->\nThis is prose, not Lore's block.\n<!-- lore:end -->\n"
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallInstructionTargets(root, "portable prompt"); err != nil {
		t.Fatal(err)
	}
	text := read(t, path)
	if !strings.Contains(text, "portable prompt") || !strings.Contains(text, "These are my notes.") {
		t.Fatalf("install did not preserve the surrounding file:\n%s", text)
	}
	conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "CLAUDE.md.*.md"))
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %v", conflicts)
	}
	if !strings.Contains(read(t, conflicts[0]), "This is prose, not Lore's block.") {
		t.Fatal("marker prose was not preserved in a conflict copy")
	}
}

func TestHookWithoutCommandIsNotInstalled(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".claude", "settings.local.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","statusMessage":"Lore memory","args":["hook","--project","/x","--event","SessionStart"]}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ClaudeInstalled(root) {
		t.Fatal("a commandless hook was reported as installed")
	}
	if events, commands := ClaudeHookInfo(root); events != 0 || len(commands) != 0 {
		t.Fatalf("hook info = %d events, %v commands", events, commands)
	}
}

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

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
