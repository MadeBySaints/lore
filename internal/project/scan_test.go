package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeProjectFile(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanFindsPackagesCommandsAndTestsWithoutGit(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "go.mod", "module demo\n\ngo 1.24\n")
	writeProjectFile(t, root, "internal/queue/queue.go", "// Package queue runs the retry queue.\npackage queue\n")
	writeProjectFile(t, root, "internal/queue/queue_test.go", "package queue\n")
	writeProjectFile(t, root, "cmd/demo/main.go", "// Command demo starts the app.\npackage main\n")
	writeProjectFile(t, root, "Makefile", "build:\n\tgo build ./...\n\ntest:\n\tgo test ./...\n")
	snap, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Packages) < 2 {
		t.Fatalf("packages = %+v, want the queue and command packages", snap.Packages)
	}
	var queuePurpose, commandPurpose string
	for _, pkg := range snap.Packages {
		switch pkg.Path {
		case "internal/queue":
			queuePurpose = pkg.Purpose
		case "cmd/demo":
			commandPurpose = pkg.Purpose
		}
	}
	if !strings.Contains(queuePurpose, "retry queue") || !strings.Contains(commandPurpose, "starts the app") {
		t.Fatalf("package purposes = %+v", snap.Packages)
	}
	commands := strings.Join(snap.Commands, "\n")
	for _, want := range []string{"go test ./...", "go build ./...", "make build"} {
		if !strings.Contains(commands, want) {
			t.Fatalf("commands missing %q:\n%s", want, commands)
		}
	}
	if snap.Tests != 1 || len(snap.TestFolders) != 1 || snap.TestFolders[0].Path != "internal/queue" {
		t.Fatalf("tests = %d %+v", snap.Tests, snap.TestFolders)
	}
}

func TestScanUsesGitIgnoreWithoutFloodingTheMap(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	writeProjectFile(t, root, "main.go", "package main\n")
	writeProjectFile(t, root, ".gitignore", "ignored/\n")
	writeProjectFile(t, root, "ignored/huge.go", "package ignored\n")
	writeProjectFile(t, root, "node_modules/pkg/index.js", "console.log(1)\n")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	run("add", "main.go", ".gitignore")
	run("commit", "-qm", "start")
	run("branch", "-M", "main")

	snap, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range snap.Files {
		if strings.HasPrefix(file.Rel, "ignored/") || strings.HasPrefix(file.Rel, "node_modules/") {
			t.Fatalf("ignored path reached the map: %s", file.Rel)
		}
	}
	if snap.Branch != "main" {
		t.Fatalf("branch = %q", snap.Branch)
	}
	if len(snap.Commits) != 1 || snap.Commits[0].Subject != "start" {
		t.Fatalf("commits = %+v", snap.Commits)
	}
}
