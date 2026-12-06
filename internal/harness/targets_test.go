package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lore/internal/bank"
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
	if len(changed) != 3 {
		t.Fatalf("changed = %v, want three targets", changed)
	}
	for _, rel := range []string{"CLAUDE.md", "GEMINI.md", ".github/copilot-instructions.md"} {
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

func TestLegacyCursorTargetIsRemovedWithoutLosingUserText(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".cursor", "rules", "lore.mdc")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	block := bank.MarkManaged(bank.StartMarker + "\nLore keeps this project's memory in wiki.md.\n" + bank.EndMarker)
	if err := os.WriteFile(path, []byte(legacyCursorHead+"\n"+block+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveLegacyInstructionTargets(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != legacyCursorRel {
		t.Fatalf("removed = %v", removed)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the generated Cursor file still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".cursor")); !os.IsNotExist(err) {
		t.Fatalf("the empty .cursor folder still exists: %v", err)
	}

	// A Cursor rule Lore did not create must stay exactly as it is.
	mine := filepath.Join(root, ".cursor", "rules", "mine.mdc")
	if err := os.MkdirAll(filepath.Dir(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("# My Cursor rules\n\nKeep me.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveLegacyInstructionTargets(root); err != nil {
		t.Fatal(err)
	}
	if got := read(t, mine); got != "# My Cursor rules\n\nKeep me.\n" {
		t.Fatalf("user Cursor rules changed: %q", got)
	}
}

func TestLegacyCursorBlockWithoutHashIsPreservedBeforeRemoval(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".cursor", "rules", "lore.mdc")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	block := bank.MarkManaged(bank.StartMarker + "\nCUSTOM USER RULE THAT MUST SURVIVE\n" + bank.EndMarker)
	if err := os.WriteFile(path, []byte(legacyCursorHead+"\n"+block+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !HasLegacyInstructionTarget(root) {
		t.Fatal("the legacy target was not detected")
	}
	removed, err := RemoveLegacyInstructionTargets(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != legacyCursorRel {
		t.Fatalf("removed = %v", removed)
	}
	conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", ".cursor_rules_lore.mdc.*.md"))
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %v", conflicts)
	}
	if !strings.Contains(read(t, conflicts[0]), "CUSTOM USER RULE THAT MUST SURVIVE") {
		t.Fatal("the unhashed block was removed without a conflict copy")
	}
	if HasLegacyInstructionTarget(root) {
		t.Fatal("the legacy target survived cleanup")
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
