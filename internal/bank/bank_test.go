package bank

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureCreatesTheThreeFiles(t *testing.T) {
	root := t.TempDir()
	created, err := Ensure(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 3 {
		t.Fatalf("created %v, want three files", created)
	}
	for _, name := range Files {
		if !Exists(root, name) {
			t.Fatalf("%s was not created", name)
		}
	}
	again, err := Ensure(root)
	if err != nil || len(again) != 0 {
		t.Fatalf("second Ensure created %v (%v)", again, err)
	}
}

func TestSetBlockPreservesTextOutsideTheMarkers(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, AgentsFile)
	original := "# My project\n\nHandwritten instructions stay.\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := SetBlock(path, AgentBlock(root))
	if err != nil || !changed {
		t.Fatalf("SetBlock = %v, %v", changed, err)
	}
	text := read(t, path)
	if !strings.Contains(text, "Handwritten instructions stay.") {
		t.Fatal("user text was lost")
	}
	if !strings.Contains(text, StartMarker) || !strings.Contains(text, EndMarker) {
		t.Fatal("markers missing")
	}
	if !strings.Contains(text, WikiFile) || !strings.Contains(text, IndexFile) {
		t.Fatal("prompt does not name the memory files")
	}
	changed, err = SetBlock(path, AgentBlock(root))
	if err != nil || changed {
		t.Fatalf("second SetBlock changed the file again (%v)", err)
	}
}

func TestSetBlockReplacesOnlyTheManagedSection(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, WikiFile)
	seed := "# Wiki\n\ntop text\n\n" + StartMarker + "\nold\n" + EndMarker + "\n\nbottom text\n"
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SetBlock(path, StartMarker+"\nnew\n"+EndMarker); err != nil {
		t.Fatal(err)
	}
	text := read(t, path)
	if !strings.Contains(text, "top text") || !strings.Contains(text, "bottom text") {
		t.Fatal("surrounding text was lost")
	}
	if strings.Contains(text, "old") || !strings.Contains(text, "new") {
		t.Fatalf("managed section was not replaced: %q", text)
	}
}

func TestPromptNamesEveryFile(t *testing.T) {
	root := t.TempDir()
	prompt := Prompt(root)
	for _, name := range Files {
		if !strings.Contains(prompt, name) {
			t.Fatalf("prompt is missing %s", name)
		}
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
