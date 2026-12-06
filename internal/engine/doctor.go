package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lore/internal/bank"
	"lore/internal/harness"
	"lore/internal/project"
	"lore/internal/render"
	"lore/internal/state"
	"lore/internal/transcripts"
)

// DoctorCheck is one diagnostic line.
type DoctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
}

// DoctorReport is what `lore doctor` prints and returns as JSON.
type DoctorReport struct {
	Root   string        `json:"root"`
	OK     bool          `json:"ok"`
	Checks []DoctorCheck `json:"checks"`
	Fixed  []string      `json:"fixed,omitempty"`
}

// Doctor checks the memory files, state, integrations, prompt, stores and
// conflicts. With fix set it repairs only Lore's own integrations; it never
// rewrites user text or deletes memory.
func Doctor(root string, fix bool) (DoctorReport, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return DoctorReport{}, err
	}
	root = resolved
	report := DoctorReport{Root: root}
	check := func(name, status, detail string) {
		report.Checks = append(report.Checks, DoctorCheck{Name: name, Status: status, Detail: detail})
	}
	if fix {
		exe, _ := os.Executable()
		if err := ensureShim(root); err != nil {
			check("shim repair", "fail", err.Error())
		} else {
			report.Fixed = append(report.Fixed, "project shim")
		}
		if _, err := harness.InstallClaude(root, exe); err == nil {
			report.Fixed = append(report.Fixed, "Claude hooks")
		} else {
			check("Claude hook repair", "fail", err.Error())
		}
		if _, err := harness.InstallClaudeMCP(root, exe); err == nil {
			report.Fixed = append(report.Fixed, "Claude MCP")
		} else {
			check("Claude MCP repair", "fail", err.Error())
		}
		if _, err := harness.InstallFreebuff(root, exe); err == nil {
			report.Fixed = append(report.Fixed, "Freebuff MCP")
		} else {
			check("Freebuff MCP repair", "fail", err.Error())
		}
		if _, err := harness.EnsureGitignore(root); err == nil {
			report.Fixed = append(report.Fixed, "gitignore guard")
		} else {
			check("gitignore repair", "fail", err.Error())
		}
		if targets, err := harness.InstallInstructionTargets(root, render.PortablePrompt()); err == nil {
			for _, target := range targets {
				report.Fixed = append(report.Fixed, target)
			}
		} else {
			check("instruction target repair", "fail", err.Error())
		}
		if removed, err := harness.RemoveLegacyInstructionTargets(root); err == nil {
			for _, target := range removed {
				report.Fixed = append(report.Fixed, "removed "+target)
			}
		} else {
			check("legacy target cleanup", "fail", err.Error())
		}
	}

	if missing := harness.MissingInstructionTargets(root); len(missing) == 0 {
		check("instruction targets", "ok", "CLAUDE.md, GEMINI.md and Copilot blocks present")
	} else {
		check("instruction targets", "warn", "missing: "+strings.Join(missing, ", ")+"; run `lore doctor --fix`")
	}
	if harness.HasLegacyInstructionTarget(root) {
		check("legacy Cursor target", "warn", ".cursor/rules/lore.mdc still carries Lore's old block; run `lore doctor --fix` to remove it")
	}

	for _, name := range bank.Files {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			check(name, "fail", "missing or unreadable")
			continue
		}
		text := string(raw)
		starts, ends, startLine, endLine := markerLines(text)
		switch {
		case starts == 0 && ends == 0:
			check(name, "fail", "no lore markers; run `lore sync`")
		case starts != 1 || ends != 1:
			check(name, "fail", fmt.Sprintf("expected one start and one end marker, found %d and %d", starts, ends))
		case startLine > endLine:
			check(name, "fail", "the end marker comes before the start marker")
		default:
			check(name, "ok", "managed block present")
		}
	}

	rawAgents, _ := os.ReadFile(filepath.Join(root, bank.AgentsFile))
	if block, ok := bank.ExtractBlock(string(rawAgents)); ok {
		if strings.Contains(block, `C:\`) || strings.Contains(block, "/home/") || strings.Contains(block, "/Users/") {
			check("portable prompt", "warn", "the committed block contains an absolute path; prefer the project shim")
		} else {
			check("portable prompt", "ok", "uses project-relative names")
		}
	}

	st, stateErr := state.Load(root)
	if stateErr != nil {
		check("state", "fail", stateErr.Error())
	} else {
		check("state", "ok", fmt.Sprintf("schema %d, %d sessions, %d notes", st.Version, st.SessionCount(), len(st.Notes)))
		if st.LatestHandoff() == nil {
			check("handoff", "ok", "none recorded yet (optional)")
		} else {
			h := st.LatestHandoff()
			check("handoff", "ok", fmt.Sprintf("%s · %s", h.At.Format("2 Jan 2006 15:04"), h.Summary))
		}
		if conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "*.md")); len(conflicts) > 0 {
			check("conflicts", "warn", fmt.Sprintf("%d preserved block(s) in .lore/conflicts; review them", len(conflicts)))
		}
	}

	events, commands := harness.ClaudeHookInfo(root)
	switch {
	case events == 0:
		check("Claude hooks", "warn", "not installed; run `lore doctor --fix` or `lore init`")
	case events < len(harness.ClaudeEvents()):
		check("Claude hooks", "warn", fmt.Sprintf("%d of %d lifecycle hooks installed; run `lore doctor --fix`", events, len(harness.ClaudeEvents())))
	default:
		missing := []string{}
		for _, command := range commands {
			if _, err := os.Stat(command); err != nil {
				missing = append(missing, command)
			}
		}
		if len(missing) > 0 {
			check("Claude hooks", "fail", "hook executable missing: "+strings.Join(missing, ", "))
		} else {
			check("Claude hooks", "ok", "all lifecycle hooks installed and runnable")
		}
	}
	for _, mcp := range []struct {
		name string
		path string
		ok   bool
	}{
		{"Claude MCP", filepath.Join(root, ".mcp.json"), harness.ClaudeMCPInstalled(root)},
		{"Freebuff MCP", filepath.Join(root, ".agents", "mcp.json"), harness.FreebuffInstalled(root)},
	} {
		if !mcp.ok {
			check(mcp.name, "warn", "no Lore server; run `lore doctor --fix`")
			continue
		}
		command, ok := mcpCommand(mcp.path)
		if !ok {
			check(mcp.name, "fail", "Lore entry has no command")
			continue
		}
		if _, err := os.Stat(command); err != nil {
			check(mcp.name, "fail", "command does not exist: "+command+" (rebuild or run --fix)")
			continue
		}
		check(mcp.name, "ok", "command exists")
	}
	if _, err := os.Stat(render.ShimPath(root)); err == nil {
		check("project shim", "ok", filepath.ToSlash(render.ShimPath(root)))
	} else {
		check("project shim", "warn", "missing; the committed prompt cannot run `lore` without PATH")
	}
	if raw, err := os.ReadFile(filepath.Join(root, ".gitignore")); err == nil && strings.Contains(string(raw), "/.lore/") {
		check("gitignore", "ok", "local state is ignored")
	} else {
		check("gitignore", "warn", "missing the Lore guard; run `lore doctor --fix`")
	}

	for _, name := range bank.Files {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		if kinds := transcripts.SecretKinds(string(raw)); len(kinds) > 0 {
			check("secrets: "+name, "fail", "remove the credential-like text: "+strings.Join(kinds, ", "))
		}
	}

	if stateErr == nil {
		_, _, diag := transcripts.Collect(root, st.Files)
		if len(diag.Issues) == 0 {
			check("stores", "ok", "all configured transcript stores readable")
		} else {
			for _, issue := range diag.Issues {
				check("store", "warn", issue)
			}
		}
	}

	if snap, err := project.Scan(root); err == nil {
		var newest time.Time
		for _, file := range snap.Files {
			if file.Mod.After(newest) {
				newest = file.Mod
			}
		}
		if info, err := os.Stat(filepath.Join(root, bank.IndexFile)); err == nil && !newest.IsZero() && newest.After(info.ModTime().Add(2*time.Minute)) {
			check("index freshness", "warn", "a source file is newer than index.md; run `lore sync`")
		} else {
			check("index freshness", "ok", "index.md is current")
		}
	}

	report.OK = true
	for _, c := range report.Checks {
		if c.Status == "fail" {
			report.OK = false
		}
	}
	return report, nil
}

// markerLines counts markers that stand on their own line. The contributor
// docs quote the marker strings in prose; a raw substring count would call that
// a second managed block.
func markerLines(text string) (starts, ends, startLine, endLine int) {
	startLine, endLine = -1, -1
	for i, line := range strings.Split(text, "\n") {
		switch strings.TrimSpace(line) {
		case bank.StartMarker:
			starts++
			if startLine < 0 {
				startLine = i
			}
		case bank.EndMarker:
			ends++
			if endLine < 0 {
				endLine = i
			}
		}
	}
	return starts, ends, startLine, endLine
}

func mcpCommand(path string) (string, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var config struct {
		Servers map[string]struct {
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &config) != nil {
		return "", false
	}
	server, ok := config.Servers["lore"]
	return server.Command, ok && server.Command != ""
}
