package transcripts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// This file decides which transcripts belong to a project. A transcript is the
// project's when the agent ran in the project folder, in a folder below it, or
// in a linked git worktree: work is often done from a subdirectory or a
// worktree, and those sessions used to be dropped because only an exact folder
// match counted.

// gitWorktreeTimeout bounds the one git call made for a path outside the
// project folder.
const gitWorktreeTimeout = 2 * time.Second

// gitWorktrees lists a repository's linked worktrees. It returns nothing when
// git is missing or root is not a repository, so containment alone still works.
func gitWorktrees(root string) []string {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitWorktreeTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", root, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return nil
	}
	var roots []string
	for _, line := range strings.Split(string(out), "\n") {
		path, ok := strings.CutPrefix(strings.TrimSpace(line), "worktree ")
		if !ok {
			continue
		}
		path = strings.TrimSpace(path)
		if path == "" || samePath(path, root) {
			continue
		}
		roots = append(roots, filepath.Clean(path))
	}
	return roots
}

// inside reports whether path is root or sits below it. filepath.Rel compares
// components case-insensitively on Windows, where paths often differ in case.
func inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// owns reports whether a transcript's working directory belongs to the
// project. The worktree list is fetched only when a path falls outside the
// folder, so a normal project costs no git process.
func (c *collector) owns(path string) bool {
	if path == "" {
		return false
	}
	path = filepath.Clean(path)
	if inside(c.root, path) {
		return true
	}
	if !c.worktreesLoaded {
		c.worktrees = gitWorktrees(c.root)
		c.worktreesLoaded = true
	}
	for _, worktree := range c.worktrees {
		if inside(worktree, path) {
			return true
		}
	}
	return false
}

// writeTool reports whether a tool edits files. Anything else counts as a read,
// so inspecting code is not reported as changing it.
func writeTool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "edit", "write", "multiedit", "notebookedit", "str_replace", "write_file",
		"create_file", "update_file", "delete_file", "apply_patch", "applypatch":
		return true
	}
	return false
}

// toolName is the tool a block came from; Claude and the Desktop store use
// different keys for it.
func toolName(block map[string]any) string {
	for _, key := range []string{"name", "toolName"} {
		if name, ok := block[key].(string); ok {
			return name
		}
	}
	return ""
}

// relPath turns a tool argument into a project-relative path, refusing anything
// outside the project.
func relPath(root, file string) (string, bool) {
	file = strings.TrimSpace(file)
	if file == "" {
		return "", false
	}
	rel := file
	if filepath.IsAbs(file) {
		r, err := filepath.Rel(root, file)
		if err != nil || strings.HasPrefix(r, "..") {
			return "", false
		}
		rel = r
	}
	rel = filepath.ToSlash(filepath.Clean(rel))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
