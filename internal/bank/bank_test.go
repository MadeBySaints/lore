package bank_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lore/internal/bank"
	"lore/internal/render"
)

func TestEnsureCreatesTheThreeFiles(t *testing.T) {
	root := t.TempDir()
	created, err := bank.Ensure(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 3 {
		t.Fatalf("created %v, want three files", created)
	}
	for _, name := range bank.Files {
		if !bank.Exists(root, name) {
			t.Fatalf("%s was not created", name)
		}
	}
	again, err := bank.Ensure(root)
	if err != nil || len(again) != 0 {
		t.Fatalf("second Ensure created %v (%v)", again, err)
	}
}

func TestHashIgnoresLineEndings(t *testing.T) {
	lf := "<!-- lore:start -->\nline\n<!-- lore:end -->"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	if bank.Hash(lf) != bank.Hash(crlf) {
		t.Fatal("CRLF and LF copies of the same block hashed differently")
	}
}

func TestSetBlockPreservesTextOutsideTheMarkers(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, bank.AgentsFile)
	original := "# My project\n\nHandwritten instructions stay.\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := bank.SetBlock(path, render.AgentBlock())
	if err != nil || !changed {
		t.Fatalf("SetBlock = %v, %v", changed, err)
	}
	text := read(t, path)
	if !strings.Contains(text, "Handwritten instructions stay.") {
		t.Fatal("user text was lost")
	}
	if !strings.Contains(text, bank.StartMarker) || !strings.Contains(text, bank.EndMarker) {
		t.Fatal("markers missing")
	}
	if !strings.Contains(text, bank.WikiFile) || !strings.Contains(text, bank.IndexFile) {
		t.Fatal("prompt does not name the memory files")
	}
	changed, err = bank.SetBlock(path, render.AgentBlock())
	if err != nil || changed {
		t.Fatalf("second SetBlock changed the file again (%v)", err)
	}
}

func TestSetBlockReplacesOnlyTheManagedSection(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, bank.WikiFile)
	seed := "# Wiki\n\ntop text\n\n" + bank.StartMarker + "\nold\n" + bank.EndMarker + "\n\nbottom text\n"
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bank.SetBlock(path, bank.StartMarker+"\nnew\n"+bank.EndMarker); err != nil {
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

func TestSetBlockRefusesAnUnmatchedManagedMarker(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, bank.WikiFile)
	seed := "# Wiki\n\n" + bank.StartMarker + "\nold\n"
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bank.SetBlockExpected(path, "new", ""); err == nil {
		t.Fatal("an unmatched managed marker was appended to instead of refused")
	}
	if text := read(t, path); text != seed {
		t.Fatalf("a refused write changed the file:\n%s", text)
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
