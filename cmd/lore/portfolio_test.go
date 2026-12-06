package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lore/internal/config"
	"lore/internal/engine"
	"lore/internal/portfolio"
)

func portfolioTestProject(t *testing.T, name, memory string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Install(root, filepath.Join(root, "lore")); err != nil {
		t.Fatal(err)
	}
	// Add a line outside the managed block so the search has a unique marker
	// without disturbing the generated memory.
	file := filepath.Join(root, "wiki.md")
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n" + memory + "\n"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestPortfolioSearchKeepsProjectsSeparate(t *testing.T) {
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	t.Setenv("LORE_GEMINI_DIR", filepath.Join(t.TempDir(), "gemini"))

	alpha := portfolioTestProject(t, "alpha", "alpha-only-marker")
	beta := portfolioTestProject(t, "beta", "beta-only-marker")
	missing := filepath.Join(t.TempDir(), "gone")

	projects := []config.Project{
		{Name: "Alpha", Path: alpha},
		{Name: "Beta", Path: beta},
		{Name: "Missing", Path: missing},
	}
	hits := portfolioSearch(projects, "alpha-only-marker", 5)
	if len(hits) != 3 {
		t.Fatalf("hits = %d, want 3", len(hits))
	}
	if !strings.Contains(hits[0].Text, "alpha-only-marker") {
		t.Fatalf("Alpha match missing: %q", hits[0].Text)
	}
	if strings.Contains(hits[1].Text, "alpha-only-marker") {
		t.Fatalf("Alpha text crossed into Beta: %q", hits[1].Text)
	}
	if hits[2].Error != "folder not found" {
		t.Fatalf("missing project error = %q", hits[2].Error)
	}
}

func TestPortfolioSearchSkipsUninitializedProject(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	plain := t.TempDir()
	projects := []config.Project{{Name: "Plain", Path: plain}}
	hits := portfolioSearch(projects, "anything", 5)
	if len(hits) != 1 || !strings.Contains(hits[0].Error, "no memory yet") {
		t.Fatalf("uninitialized project = %+v", hits)
	}
	if hits[0].Text != "" {
		t.Fatalf("uninitialized project produced text: %q", hits[0].Text)
	}
}

func TestPortfolioSearchReportsCorruptState(t *testing.T) {
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	root := portfolioTestProject(t, "broken", "a searchable marker")
	if err := os.WriteFile(filepath.Join(root, ".lore", "state.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	hits := portfolioSearch([]config.Project{{Name: "Broken", Path: root}}, "searchable", 5)
	if len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	if hits[0].Error == "" || !strings.Contains(hits[0].Error, "state") {
		t.Fatalf("corrupt project was not reported: %+v", hits[0])
	}
	if hits[0].Text != "" {
		t.Fatalf("corrupt project produced text: %q", hits[0].Text)
	}
}

func TestProjectEntryReportsFreshnessAndConflicts(t *testing.T) {
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	t.Setenv("LORE_GEMINI_DIR", filepath.Join(t.TempDir(), "gemini"))

	root := portfolioTestProject(t, "demo", "a decision")
	if err := os.MkdirAll(filepath.Join(root, ".lore", "conflicts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".lore", "conflicts", "AGENTS.md.1.md"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := portfolio.EntryFor(config.Project{Name: "Demo", Path: root})
	if entry.Error != "" {
		t.Fatalf("entry error = %q", entry.Error)
	}
	if entry.Name != "Demo" || entry.Resolved == "" {
		t.Fatalf("entry = %+v", entry)
	}
	if entry.Conflicts != 1 {
		t.Fatalf("conflicts = %d, want 1", entry.Conflicts)
	}
	if entry.LastSync.IsZero() || time.Since(entry.LastSync) > time.Minute {
		t.Fatalf("last sync = %v", entry.LastSync)
	}
}

func TestPruneMissingProjects(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	keep := t.TempDir()
	gone := filepath.Join(t.TempDir(), "gone")
	cfg := config.Load()
	cfg.Remember(gone, "Gone")
	cfg.Remember(keep, "Keep")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	kept := pruneMissing(config.Load().Projects)
	if len(kept) != 1 || kept[0].Path != keep {
		t.Fatalf("kept = %+v", kept)
	}
	reloaded := config.Load()
	if len(reloaded.Projects) != 1 || reloaded.Projects[0].Path != keep {
		t.Fatalf("saved projects = %+v", reloaded.Projects)
	}
}

func TestAgoLabel(t *testing.T) {
	now := time.Now()
	cases := []struct {
		when time.Time
		want string
	}{
		{now.Add(-10 * time.Second), "just now"},
		{now.Add(-5 * time.Minute), "5 min ago"},
		{now.Add(-3 * time.Hour), "3 h ago"},
		{now.Add(-48 * time.Hour), "2 d ago"},
		{time.Time{}, "unknown"},
	}
	for _, c := range cases {
		if got := agoLabel(c.when); got != c.want {
			t.Fatalf("agoLabel(%v) = %q, want %q", c.when, got, c.want)
		}
	}
}
