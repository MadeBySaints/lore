package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"lore/internal/bank"
	"lore/internal/brief"
	"lore/internal/config"
	"lore/internal/portfolio"
)

// portfolioEntry is the read-only view of one attached project, shared with the
// dashboard package.
type portfolioEntry = portfolio.Entry

// portfolioHit is one project's slice of a cross-project search.
type portfolioHit struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

// attachedProjects is the remembered list, most recently attached first. A
// missing folder stays in the list so the caller can report it by name instead
// of silently dropping it.
func attachedProjects() []config.Project {
	return config.Load().Projects
}

// portfolioEntries builds the list shown by `lore projects` and the dashboard.
func portfolioEntries(projects []config.Project) []portfolioEntry {
	return portfolio.Entries(projects)
}

// portfolioSearch reads each attached project's rendered memory. It is
// deliberately sequential and local-only: no shared index, no network, and no
// transcript reads. A broken project is reported and skipped.
func portfolioSearch(projects []config.Project, query string, limit int) []portfolioHit {
	hits := make([]portfolioHit, 0, len(projects))
	for _, project := range projects {
		name := project.Name
		if name == "" {
			name = bank.Name(project.Path)
		}
		hit := portfolioHit{Name: name, Path: project.Path}
		if info, err := os.Stat(project.Path); err != nil || !info.IsDir() {
			hit.Error = "folder not found"
			hits = append(hits, hit)
			continue
		}
		root, err := bank.Resolve(project.Path)
		if err != nil {
			hit.Error = err.Error()
			hits = append(hits, hit)
			continue
		}
		if !portfolio.Initialized(root) {
			hit.Error = "no memory yet (run lore init)"
			hits = append(hits, hit)
			continue
		}
		hit.Text = brief.Search(root, query, limit)
		hits = append(hits, hit)
	}
	return hits
}

func cmdProjects(args []string) {
	fs := flag.NewFlagSet("projects", flag.ExitOnError)
	jsonOut := fs.Bool("json", false, "print JSON")
	prune := fs.Bool("prune", false, "forget attached folders that no longer exist")
	fs.Parse(args)
	projects := attachedProjects()
	if *prune {
		projects = pruneMissing(projects)
	}
	entries := portfolioEntries(projects)
	if *jsonOut {
		printJSON(map[string]any{"projects": entries})
		return
	}
	if len(entries) == 0 {
		fmt.Println("No projects attached yet. Run `lore init`, or choose a folder in `lore desktop`.")
		return
	}
	fmt.Printf("Attached projects (%d)\n", len(entries))
	for _, entry := range entries {
		fmt.Printf("  %s\n    %s\n", entry.Name, entry.Path)
		if entry.Error != "" {
			fmt.Printf("    %s\n", entry.Error)
			continue
		}
		line := fmt.Sprintf("    %d session(s) · %d note(s) · %s", entry.Sessions, entry.Notes, syncedLabel(entry.LastSync))
		if entry.Handoff != "" {
			line += " · handoff " + agoLabel(entry.HandoffAt)
		}
		if entry.Conflicts > 0 {
			line += fmt.Sprintf(" · %d preserved block(s)", entry.Conflicts)
		}
		fmt.Println(line)
	}
}

func syncedLabel(when time.Time) string {
	if when.IsZero() {
		return "never synced"
	}
	return "synced " + agoLabel(when)
}

func agoLabel(when time.Time) string {
	if when.IsZero() {
		return "unknown"
	}
	elapsed := time.Since(when)
	switch {
	case elapsed < time.Minute:
		return "just now"
	case elapsed < time.Hour:
		return fmt.Sprintf("%d min ago", int(elapsed.Minutes()))
	case elapsed < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(elapsed.Hours()))
	case elapsed < 30*24*time.Hour:
		return fmt.Sprintf("%d d ago", int(elapsed.Hours()/24))
	default:
		return when.Format("2 Jan 2006")
	}
}

// printPortfolioSearch is the text form of `lore search --all`. Each result is
// labelled with its project so a match can never be mistaken for another
// project's memory.
func printPortfolioSearch(hits []portfolioHit) {
	if len(hits) == 0 {
		fmt.Println("No projects attached yet. Run `lore init`, or choose a folder in `lore desktop`.")
		return
	}
	var skipped []string
	printed := 0
	for _, hit := range hits {
		if hit.Error != "" {
			skipped = append(skipped, hit.Name+" ("+hit.Error+")")
			continue
		}
		if printed > 0 {
			fmt.Println()
		}
		fmt.Printf("## %s — %s\n\n", hit.Name, hit.Path)
		fmt.Println(strings.TrimSpace(hit.Text))
		printed++
	}
	if len(skipped) > 0 {
		if printed > 0 {
			fmt.Println()
		}
		fmt.Printf("Skipped %d attached project(s) that could not be read: %s\n", len(skipped), strings.Join(skipped, ", "))
	}
}

// pruneMissing forgets attached folders that no longer exist and saves the
// shortened list. It never tests a folder's memory, only whether it is there.
func pruneMissing(projects []config.Project) []config.Project {
	kept := make([]config.Project, 0, len(projects))
	for _, project := range projects {
		if info, err := os.Stat(project.Path); err == nil && info.IsDir() {
			kept = append(kept, project)
		}
	}
	if len(kept) != len(projects) {
		cfg := config.Load()
		cfg.Projects = kept
		if err := cfg.Save(); err != nil {
			fmt.Fprintln(os.Stderr, "lore: could not save the project list:", err)
		}
		fmt.Printf("Forgot %d attached project(s) that no longer exist.\n", len(projects)-len(kept))
	}
	return kept
}
