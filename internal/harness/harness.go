// Package harness installs Lore's agent integrations: Claude Code lifecycle
// hooks and the Freebuff MCP registration.
package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lore/internal/bank"
	"lore/internal/fsutil"
)

var claudeEvents = []string{"SessionStart", "UserPromptSubmit", "Stop", "PreCompact", "SessionEnd"}

// ClaudeEvents is the lifecycle set Lore manages. Doctor uses it to name a
// partial install instead of only saying the hooks are off.
func ClaudeEvents() []string { return append([]string{}, claudeEvents...) }

func claudeSettings(root string) string {
	return filepath.Join(root, ".claude", "settings.local.json")
}

func freebuffConfig(root string) string {
	return filepath.Join(root, ".agents", "mcp.json")
}

func claudeMCPConfig(root string) string {
	return filepath.Join(root, ".mcp.json")
}

// InstallClaude merges Lore's hooks into .claude/settings.local.json, keeping
// every unrelated hook and setting. It replaces earlier Lore hooks in place.
func InstallClaude(root, exe string) (bool, error) {
	path := claudeSettings(root)
	settings := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&settings); err != nil {
			return false, fmt.Errorf("could not parse %s: %w", path, err)
		}
	}
	before, _ := json.Marshal(settings)

	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		hooks = map[string]any{}
		settings["hooks"] = hooks
	}
	for _, event := range claudeEvents {
		list, _ := hooks[event].([]any)
		kept := make([]any, 0, len(list)+1)
		for _, group := range list {
			groupMap, ok := group.(map[string]any)
			if !ok {
				kept = append(kept, group)
				continue
			}
			inner, _ := groupMap["hooks"].([]any)
			sub := make([]any, 0, len(inner))
			for _, handler := range inner {
				if !isLoreHandler(handler) {
					sub = append(sub, handler)
				}
			}
			if len(sub) == 0 {
				continue
			}
			groupMap["hooks"] = sub
			kept = append(kept, groupMap)
		}
		kept = append(kept, map[string]any{"hooks": []any{loreHandler(root, exe, event)}})
		hooks[event] = kept
	}

	after, _ := json.Marshal(settings)
	if bytes.Equal(before, after) {
		return false, nil
	}
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return false, err
	}
	return true, fsutil.Write(path, append(out, '\n'))
}

func loreHandler(root, exe, event string) map[string]any {
	return map[string]any{
		"type":          "command",
		"command":       exe,
		"args":          []any{"hook", "--project", root, "--event", event},
		"timeout":       20,
		"statusMessage": "Lore memory",
	}
}

// isLoreHandler recognizes only Lore's own hook shape, so a different tool
// that happens to accept `hook --project` is never removed on reconnect.
func isLoreHandler(value any) bool {
	handler, ok := value.(map[string]any)
	if !ok {
		return false
	}
	args, _ := handler["args"].([]any)
	if len(args) < 2 || fmt.Sprint(args[0]) != "hook" || fmt.Sprint(args[1]) != "--project" {
		return false
	}
	if command, _ := handler["command"].(string); strings.Contains(strings.ToLower(filepath.Base(command)), "lore") {
		return true
	}
	status, _ := handler["statusMessage"].(string)
	return strings.HasPrefix(status, "Lore")
}

// InstallClaudeMCP registers Lore's MCP server in the project .mcp.json, which
// Claude Code reads. Without it the session prompt names lore_context and
// lore_search but Claude has no way to call them. Existing servers are kept.
func InstallClaudeMCP(root, exe string) (bool, error) {
	return installMCPServer(claudeMCPConfig(root), root, exe)
}

// InstallFreebuff registers Lore's MCP server in .agents/mcp.json, the
// project file Freebuff reads for MCP servers. Existing servers are kept.
func InstallFreebuff(root, exe string) (bool, error) {
	return installMCPServer(freebuffConfig(root), root, exe)
}

func installMCPServer(path, root, exe string) (bool, error) {
	config := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&config); err != nil {
			return false, fmt.Errorf("could not parse %s: %w", path, err)
		}
	}
	before, _ := json.Marshal(config)
	servers, ok := config["mcpServers"].(map[string]any)
	if !ok {
		servers = map[string]any{}
		config["mcpServers"] = servers
	}
	servers["lore"] = map[string]any{
		"command": exe,
		"args":    []any{"mcp", "--project", root},
	}
	after, _ := json.Marshal(config)
	if bytes.Equal(before, after) {
		return false, nil
	}
	out, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return false, err
	}
	return true, fsutil.Write(path, append(out, '\n'))
}

// EnsureGitignore keeps Lore's bookkeeping and local Claude settings out of
// version control without touching the rest of the file.
func EnsureGitignore(root string) (bool, error) {
	path := filepath.Join(root, ".gitignore")
	block := "# lore:start\n/.lore/\n.claude/settings.local.json\n/.mcp.json\n/.agents/mcp.json\n# lore:end"
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	text := string(raw)
	start := strings.Index(text, "# lore:start")
	end := strings.Index(text, "# lore:end")
	var next string
	if start >= 0 && end > start {
		next = text[:start] + block + text[end+len("# lore:end"):]
	} else if strings.TrimSpace(text) == "" {
		next = block + "\n"
	} else {
		next = strings.TrimRight(text, "\n") + "\n\n" + block + "\n"
	}
	if next == text {
		return false, nil
	}
	return true, fsutil.WriteString(path, next)
}

// InstructionTarget is a project file another agent reads at startup.
var instructionTargets = []struct {
	Rel  string
	Head string
}{
	{Rel: "CLAUDE.md"},
	{Rel: "GEMINI.md"},
	{Rel: ".github/copilot-instructions.md"},
}

// Legacy Cursor target. Cursor support was removed in December 2026; install and
// doctor --fix delete the managed block Lore wrote there so an existing project
// stops carrying an instruction file for an agent Lore does not support. User
// text outside the block, including their own Cursor rules, is never touched.
const legacyCursorRel = ".cursor/rules/lore.mdc"

const legacyCursorHead = "---\ndescription: Lore project memory\nalwaysApply: true\n---\n"

// HasLegacyInstructionTarget reports whether a project still carries the old
// Cursor instruction file with a Lore-managed block. It lets doctor warn before
// --fix removes it.
func HasLegacyInstructionTarget(root string) bool {
	path := filepath.Join(root, filepath.FromSlash(legacyCursorRel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	block, ok := bank.ExtractBlock(string(raw))
	return ok && bank.GeneratedBlock(block)
}

// RemoveLegacyInstructionTargets deletes Lore's old Cursor block. A block whose
// recorded hash is missing or different is copied to .lore/conflicts first,
// because without a hash Lore cannot prove the text is its own. It returns the
// targets it removed from the project.
func RemoveLegacyInstructionTargets(root string) ([]string, error) {
	path := filepath.Join(root, filepath.FromSlash(legacyCursorRel))
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	text := string(raw)
	block, ok := bank.ExtractBlock(text)
	if !ok || !bank.GeneratedBlock(block) {
		return nil, nil
	}
	hashes := instructionBlockHashes(root)
	expected := hashes[legacyCursorRel]
	if expected == "" || bank.Hash(block) != expected {
		if err := preserveBlock(root, legacyCursorRel, block); err != nil {
			return nil, err
		}
	}
	if _, changed, err := bank.RemoveBlock(path, expected); err != nil {
		return nil, err
	} else if !changed {
		return nil, nil
	}
	// Lore created this file with its MDC frontmatter. If the block was the
	// only content, remove the file and then any folder that became empty.
	if remaining, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(remaining)) == strings.TrimSpace(legacyCursorHead) {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	for _, dir := range []string{
		filepath.Join(root, ".cursor", "rules"),
		filepath.Join(root, ".cursor"),
	} {
		_ = os.Remove(dir) // only succeeds while empty
	}
	if expected != "" || len(hashes) > 0 {
		delete(hashes, legacyCursorRel)
		if err := writeInstructionBlockHashes(root, hashes); err != nil {
			return nil, err
		}
	}
	return []string{legacyCursorRel}, nil
}

// InstallInstructionTargets writes the portable memory prompt into the files
// other agents read. It preserves every byte outside the lore markers and is
// idempotent. AGENTS.md is handled by the bank, not here.
func InstallInstructionTargets(root, body string) ([]string, error) {
	var changed []string
	body = bank.MarkManaged("<!-- lore:start -->\n" + strings.TrimSpace(body) + "\n<!-- lore:end -->")
	hashes := instructionBlockHashes(root)
	hashesChanged := false
	for _, target := range instructionTargets {
		path := filepath.Join(root, filepath.FromSlash(target.Rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return changed, err
		}
		if target.Head != "" {
			if _, err := os.Stat(path); os.IsNotExist(err) {
				if err := fsutil.WriteString(path, target.Head); err != nil {
					return changed, err
				}
			}
		}
		if raw, err := os.ReadFile(path); err == nil {
			oldBlock, _, _, ok := bank.SelectBlockAny(string(raw), hashes[target.Rel])
			if !ok {
				oldBlock, ok = bank.ExtractBlock(string(raw))
			}
			// A target may already contain a marker pair that Lore did not
			// generate, or the hash file may have been deleted. Preserve that
			// block before replacing it so a first install cannot discard prose.
			if ok && hashes[target.Rel] != bank.Hash(oldBlock) {
				if err := preserveBlock(root, target.Rel, oldBlock); err != nil {
					return changed, err
				}
			}
		}
		didChange, err := bank.SetBlockExpectedAny(path, body, hashes[target.Rel])
		if err != nil {
			return changed, err
		}
		if didChange {
			changed = append(changed, target.Rel)
		}
		if hashes[target.Rel] != bank.Hash(body) {
			hashes[target.Rel] = bank.Hash(body)
			hashesChanged = true
		}
	}
	if hashesChanged {
		if err := writeInstructionBlockHashes(root, hashes); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// MissingInstructionTargets names targets without a managed block. Doctor
// reports them without silently recreating them.
func MissingInstructionTargets(root string) []string {
	var missing []string
	for _, target := range instructionTargets {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(target.Rel)))
		if err != nil {
			missing = append(missing, target.Rel)
			continue
		}
		if block, ok := bank.ExtractBlock(string(raw)); !ok || !bank.GeneratedBlock(block) {
			missing = append(missing, target.Rel)
		}
	}
	return missing
}

func instructionHashPath(root string) string {
	return filepath.Join(root, ".lore", "instruction-blocks.json")
}

func instructionBlockHashes(root string) map[string]string {
	hashes := map[string]string{}
	raw, err := os.ReadFile(instructionHashPath(root))
	if err == nil {
		_ = json.Unmarshal(raw, &hashes)
	}
	return hashes
}

func writeInstructionBlockHashes(root string, hashes map[string]string) error {
	raw, err := json.MarshalIndent(hashes, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.Write(instructionHashPath(root), append(raw, '\n'))
}

func preserveBlock(root, rel, block string) error {
	dir := filepath.Join(root, ".lore", "conflicts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	safe := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(rel)
	name := fmt.Sprintf("%s.%s.md", safe, time.Now().Format("20060102-150405.000000000"))
	return fsutil.WriteString(filepath.Join(dir, name), strings.TrimSpace(block)+"\n")
}

// ClaudeHookInfo returns how many lifecycle events have a Lore handler and the
// command paths those handlers name. Shape alone is not enough: a moved or
// deleted executable must not look healthy.
func ClaudeHookInfo(root string) (events int, commands []string) {
	raw, err := os.ReadFile(claudeSettings(root))
	if err != nil {
		return 0, nil
	}
	var settings map[string]any
	if json.Unmarshal(raw, &settings) != nil {
		return 0, nil
	}
	hooks, _ := settings["hooks"].(map[string]any)
	for _, event := range claudeEvents {
		list, _ := hooks[event].([]any)
		found := false
		for _, group := range list {
			groupMap, _ := group.(map[string]any)
			inner, _ := groupMap["hooks"].([]any)
			for _, handler := range inner {
				if !isLoreHandler(handler) {
					continue
				}
				// A handler without a command cannot run. Counting it as
				// installed would hide a broken integration.
				if handlerMap, ok := handler.(map[string]any); ok {
					if command, _ := handlerMap["command"].(string); command != "" {
						found = true
						commands = append(commands, command)
					}
				}
			}
		}
		if found {
			events++
		}
	}
	return events, commands
}

// ClaudeInstalled reports whether every Lore lifecycle hook is present and its
// executable still exists.
func ClaudeInstalled(root string) bool {
	events, commands := ClaudeHookInfo(root)
	if events != len(claudeEvents) || len(commands) == 0 {
		return false
	}
	for _, command := range commands {
		if _, err := os.Stat(command); err != nil {
			return false
		}
	}
	return true
}

// ClaudeMCPInstalled reports whether Lore's MCP server is in .mcp.json.
func ClaudeMCPInstalled(root string) bool {
	return mcpInstalled(claudeMCPConfig(root))
}

// FreebuffInstalled reports whether Lore's MCP server is registered.
func FreebuffInstalled(root string) bool {
	return mcpInstalled(freebuffConfig(root))
}

func mcpInstalled(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var config map[string]any
	if json.Unmarshal(raw, &config) != nil {
		return false
	}
	servers, _ := config["mcpServers"].(map[string]any)
	_, ok := servers["lore"]
	return ok
}
