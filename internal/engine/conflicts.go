package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"lore/internal/bank"
)

// Conflict is one preserved managed block waiting for review. Text is the block
// Lore replaced, kept so a hand edit is never silently lost. Name is only the
// file name inside .lore/conflicts, never an absolute path.
type Conflict struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Conflicts lists the preserved blocks for a project, oldest name first. A
// project with no conflicts is not an error.
func Conflicts(root string) ([]Conflict, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(resolved, ".lore", "conflicts")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	conflicts := make([]Conflict, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		conflicts = append(conflicts, Conflict{Name: entry.Name(), Text: string(raw)})
	}
	sort.Slice(conflicts, func(a, b int) bool {
		return conflicts[a].Name < conflicts[b].Name
	})
	return conflicts, nil
}

// DismissConflict deletes one preserved block after the user has reviewed it.
// Only a plain file name inside .lore/conflicts is accepted, so a command or a
// dashboard request cannot reach another file.
func DismissConflict(root, name string) error {
	path, err := conflictPath(root, name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("no preserved block named %s", name)
		}
		return err
	}
	return nil
}

// DismissAllConflicts deletes every preserved block after the user has reviewed
// them. It reports how many were removed.
func DismissAllConflicts(root string) (int, error) {
	conflicts, err := Conflicts(root)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, conflict := range conflicts {
		if err := DismissConflict(root, conflict.Name); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

func conflictPath(root, name string) (string, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) ||
		!strings.HasSuffix(strings.ToLower(name), ".md") {
		return "", fmt.Errorf("give one preserved-block file name from `lore conflicts`")
	}
	resolved, err := bank.Resolve(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, ".lore", "conflicts", name), nil
}

// preservedBlockExists tells whether a conflict recorded in diagnostics still
// has its file. A dismissed block must stop being reported before the next sync
// rewrites the diagnostics.
func preservedBlockExists(root, message string) bool {
	const marker = ".lore/conflicts/"
	index := strings.Index(message, marker)
	if index < 0 {
		return true
	}
	rel := message[index:]
	if end := strings.LastIndex(rel, ".md"); end >= 0 {
		rel = rel[:end+len(".md")]
	}
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(strings.TrimSpace(rel))))
	return err == nil
}
