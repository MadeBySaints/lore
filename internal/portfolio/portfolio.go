// Package portfolio builds the read-only view of the projects Lore has attached
// to. It reads each project's own memory and state; it never opens a provider
// transcript and never crosses a project boundary.
package portfolio

import (
	"os"
	"path/filepath"
	"time"

	"lore/internal/bank"
	"lore/internal/config"
	"lore/internal/engine"
)

// Entry is one attached project's health and freshness.
type Entry struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Resolved  string    `json:"resolved,omitempty"`
	Sessions  int       `json:"sessions"`
	Notes     int       `json:"notes"`
	LastSync  time.Time `json:"lastSync,omitempty"`
	Handoff   string    `json:"handoff,omitempty"`
	HandoffAt time.Time `json:"handoffAt,omitempty"`
	Conflicts int       `json:"conflicts"`
	Error     string    `json:"error,omitempty"`
}

// EntryFor reads one project without syncing it. A missing folder or an
// uninitialized one is reported in Error rather than looking like an empty
// project.
func EntryFor(project config.Project) Entry {
	name := project.Name
	if name == "" {
		name = bank.Name(project.Path)
	}
	entry := Entry{Name: name, Path: project.Path}
	info, err := os.Stat(project.Path)
	if err != nil || !info.IsDir() {
		entry.Error = "folder not found"
		return entry
	}
	root, err := bank.Resolve(project.Path)
	if err != nil {
		entry.Error = err.Error()
		return entry
	}
	entry.Resolved = root
	if !Initialized(root) {
		entry.Error = "no memory yet (run lore init)"
		return entry
	}
	status, inspectErr := engine.Inspect(root)
	entry.Sessions = status.Sessions
	entry.Notes = status.Notes
	entry.LastSync = status.LastSync
	entry.Handoff = status.Handoff
	entry.HandoffAt = status.HandoffAt
	entry.Conflicts = ConflictCount(root)
	if inspectErr != nil {
		entry.Error = inspectErr.Error()
	}
	return entry
}

// Entries builds the list shown by `lore projects` and the dashboard.
func Entries(projects []config.Project) []Entry {
	entries := make([]Entry, 0, len(projects))
	for _, project := range projects {
		entries = append(entries, EntryFor(project))
	}
	return entries
}

// Initialized reports whether a folder already has any of the three memory
// files. A folder with none is attached but has no memory to read.
func Initialized(root string) bool {
	for _, name := range bank.Files {
		if bank.Exists(root, name) {
			return true
		}
	}
	return false
}

// ConflictCount counts preserved managed blocks waiting for review.
func ConflictCount(root string) int {
	matches, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "*.md"))
	return len(matches)
}
