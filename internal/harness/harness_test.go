package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallClaudeKeepsUnrelatedSettingsAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := `{
  "permissions": {"allow": ["Read"]},
  "hooks": {
    "Stop": [{"hooks": [{"type": "command", "command": "echo existing"}, {"type": "command", "command": "other-tool", "args": ["hook", "--project", "/elsewhere"]}]}],
    "SessionStart": [{"hooks": [{"type": "command", "command": "old-lore", "args": ["hook", "--project", "/old"]}]}]
  }
}`
	path := filepath.Join(root, ".claude", "settings.local.json")
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	changed, err := InstallClaude(root, exe)
	if err != nil || !changed {
		t.Fatalf("InstallClaude = %v, %v", changed, err)
	}
	settings := readSettings(t, path)
	if _, ok := settings["permissions"]; !ok {
		t.Fatal("permissions were dropped")
	}
	hooks := settings["hooks"].(map[string]any)
	stop := hooks["Stop"].([]any)
	if len(stop) != 2 {
		t.Fatalf("Stop has %d groups, want the existing one plus Lore's", len(stop))
	}
	stopHooks := stop[0].(map[string]any)["hooks"].([]any)
	if len(stopHooks) != 2 {
		t.Fatalf("unrelated Stop hooks were changed: %v", stopHooks)
	}
	if got := stopHooks[0].(map[string]any)["command"]; got != "echo existing" {
		t.Fatalf("unrelated Stop hook changed: %v", got)
	}
	if got := stopHooks[1].(map[string]any)["command"]; got != "other-tool" {
		t.Fatalf("a foreign hook with hook/--project args was removed: %v", got)
	}
	start := hooks["SessionStart"].([]any)
	if len(start) != 1 {
		t.Fatalf("SessionStart has %d groups, want only the replaced Lore hook", len(start))
	}
	handler := start[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	args := handler["args"].([]any)
	if len(args) != 5 || args[3] != "--event" || args[4] != "SessionStart" {
		t.Fatalf("unexpected hook args: %v", args)
	}
	if !ClaudeInstalled(root) {
		t.Fatal("ClaudeInstalled is false after install")
	}
	changed, err = InstallClaude(root, exe)
	if err != nil || changed {
		t.Fatalf("second install changed settings (%v, %v)", changed, err)
	}
}

func TestInstallClaudeMCPKeepsOtherServers(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".mcp.json")
	seed := `{"mcpServers": {"other": {"command": "npx", "args": ["-y", "thing"]}}}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := InstallClaudeMCP(root, `C:\Lore\lore.exe`)
	if err != nil || !changed {
		t.Fatalf("InstallClaudeMCP = %v, %v", changed, err)
	}
	servers := readSettings(t, path)["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Fatal("unrelated MCP server was dropped")
	}
	lore := servers["lore"].(map[string]any)
	if lore["command"] != `C:\Lore\lore.exe` {
		t.Fatalf("lore command = %v", lore["command"])
	}
	args := lore["args"].([]any)
	if args[0] != "mcp" || args[1] != "--project" || args[2] != root {
		t.Fatalf("lore args = %v", args)
	}
	if !ClaudeMCPInstalled(root) {
		t.Fatal("ClaudeMCPInstalled is false after install")
	}
	if changed, err := InstallClaudeMCP(root, `C:\Lore\lore.exe`); err != nil || changed {
		t.Fatalf("second install changed the file (%v, %v)", changed, err)
	}
}

func TestInstallFreebuffKeepsOtherServers(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".agents", "mcp.json")
	seed := `{"mcpServers": {"other": {"command": "npx", "args": ["-y", "thing"]}}}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallFreebuff(root, `C:\Lore\lore.exe`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	servers := config["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Fatal("unrelated MCP server was dropped")
	}
	lore := servers["lore"].(map[string]any)
	if lore["command"] != `C:\Lore\lore.exe` {
		t.Fatalf("lore command = %v", lore["command"])
	}
	args := lore["args"].([]any)
	if args[0] != "mcp" || args[1] != "--project" || args[2] != root {
		t.Fatalf("lore args = %v", args)
	}
	if !FreebuffInstalled(root) {
		t.Fatal("FreebuffInstalled is false after install")
	}
}

func TestEnsureGitignoreKeepsUserRules(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".gitignore")
	if err := os.WriteFile(path, []byte("node_modules/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureGitignore(root); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	text := string(raw)
	if !contains(text, "node_modules/") || !contains(text, "/.lore/") || !contains(text, ".claude/settings.local.json") || !contains(text, "/.mcp.json") || !contains(text, "/.agents/mcp.json") {
		t.Fatalf("gitignore = %q", text)
	}
	changed, err := EnsureGitignore(root)
	if err != nil || changed {
		t.Fatalf("second EnsureGitignore changed the file (%v, %v)", changed, err)
	}
}

func contains(text, part string) bool {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return true
		}
	}
	return false
}

func readSettings(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	return settings
}
