// Package project builds the compact code map rendered into index.md.
package project

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// File is one indexed source file.
type File struct {
	Rel   string
	Lines int
	Mod   time.Time
}

// Folder summarizes one top-level directory.
type Folder struct {
	Name  string
	Files int
	Lines int
}

// Language counts files by language.
type Language struct {
	Name  string
	Files int
}

// Snapshot is the data index.md is rendered from.
type Snapshot struct {
	Files      []File
	Folders    []Folder
	Languages  []Language
	Entries    []string
	Manifest   string
	Changed    []File
	TotalFiles int
	TotalLines int
	Truncated  bool
}

var skipDirs = map[string]bool{
	".git": true, ".lore": true, ".freebuff": true, ".idea": true, ".vs": true,
	".vscode": true, ".venv": true, "venv": true, "env": true, "node_modules": true,
	"vendor": true, "build": true, "dist": true, "out": true, "target": true,
	"__pycache__": true, ".pytest_cache": true, ".mypy_cache": true, ".next": true,
	"coverage": true, ".gradle": true, ".cache": true,
}

var skipExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true,
	".pdf": true, ".zip": true, ".gz": true, ".7z": true, ".exe": true, ".dll": true,
	".so": true, ".dylib": true, ".o": true, ".a": true, ".obj": true, ".pdb": true,
	".class": true, ".jar": true, ".woff": true, ".woff2": true, ".ttf": true, ".otf": true,
	".mp4": true, ".mov": true, ".mp3": true, ".wav": true, ".sqlite": true, ".db": true,
	".bin": true, ".iso": true, ".msi": true, ".pkg": true, ".zipx": true, ".lockb": true,
	".syso": true,
}

var languageByExt = map[string]string{
	".go": "Go", ".c": "C", ".h": "C/C++ headers", ".cc": "C++", ".cpp": "C++", ".hpp": "C++",
	".cs": "C#", ".rs": "Rust", ".py": "Python", ".js": "JavaScript", ".mjs": "JavaScript",
	".cjs": "JavaScript", ".ts": "TypeScript", ".tsx": "TypeScript", ".jsx": "JavaScript",
	".java": "Java", ".kt": "Kotlin", ".swift": "Swift", ".rb": "Ruby", ".php": "PHP",
	".sh": "Shell", ".ps1": "PowerShell", ".sql": "SQL", ".html": "HTML",
	".css": "CSS", ".scss": "CSS", ".md": "Markdown", ".json": "JSON", ".yml": "YAML",
	".yaml": "YAML", ".toml": "TOML",
}

var entryCandidates = []string{
	"README.md", "AGENTS.md", "go.mod", "package.json", "Cargo.toml", "pyproject.toml",
	"CMakeLists.txt", "Makefile", "Dockerfile", "index.html",
	"cmd/lore/main.go", "src/main.go", "main.go",
}

// Scan walks the project and returns the index snapshot.
func Scan(root string) (Snapshot, error) {
	root = filepath.Clean(root)
	snap := Snapshot{Changed: []File{}}
	folders := map[string]*Folder{}
	languages := map[string]int{}

	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return fs.SkipDir
			}
			if path != root && strings.HasPrefix(d.Name(), ".") && d.Name() != ".github" {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		// Local agent configuration is not project source; it is gitignored and
		// would otherwise move the file count on every install.
		if rel == ".mcp.json" {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if skipExt[ext] || strings.HasSuffix(d.Name(), ".min.js") || strings.HasSuffix(d.Name(), ".map") {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		snap.TotalFiles++
		top := "root files"
		if i := strings.Index(rel, "/"); i >= 0 {
			top = rel[:i]
		}
		folder := folders[top]
		if folder == nil {
			folder = &Folder{Name: top}
			folders[top] = folder
		}
		folder.Files++
		if lang := languageByExt[ext]; lang != "" {
			languages[lang]++
		}
		if len(snap.Files) >= 900 {
			snap.Truncated = true
			return nil
		}
		file := File{Rel: rel, Mod: info.ModTime(), Lines: -1}
		if info.Size() <= 512*1024 && len(snap.Files) < 400 {
			if n, ok := countLines(path); ok {
				file.Lines = n
				snap.TotalLines += n
				folder.Lines += n
			}
		}
		snap.Files = append(snap.Files, file)
		return nil
	})
	if walkErr != nil {
		return snap, walkErr
	}

	for _, f := range folders {
		snap.Folders = append(snap.Folders, *f)
	}
	sort.Slice(snap.Folders, func(a, b int) bool {
		if snap.Folders[a].Files != snap.Folders[b].Files {
			return snap.Folders[a].Files > snap.Folders[b].Files
		}
		return snap.Folders[a].Name < snap.Folders[b].Name
	})
	if len(snap.Folders) > 18 {
		snap.Folders = snap.Folders[:18]
	}

	for name, count := range languages {
		snap.Languages = append(snap.Languages, Language{Name: name, Files: count})
	}
	sort.Slice(snap.Languages, func(a, b int) bool {
		if snap.Languages[a].Files != snap.Languages[b].Files {
			return snap.Languages[a].Files > snap.Languages[b].Files
		}
		return snap.Languages[a].Name < snap.Languages[b].Name
	})
	if len(snap.Languages) > 6 {
		snap.Languages = snap.Languages[:6]
	}

	snap.Entries = entries(root)
	snap.Manifest = manifest(root)
	snap.Changed = changed(root, snap.Files)
	return snap, nil
}

func countLines(path string) (int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	lines := 0
	last := byte('\n')
	buf := make([]byte, 64*1024)
	for {
		n, err := f.Read(buf)
		for _, b := range buf[:n] {
			if b == '\n' {
				lines++
			}
			last = b
		}
		if err != nil {
			break
		}
	}
	if last != '\n' {
		lines++
	}
	return lines, true
}

func entries(root string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(rel string) {
		if seen[rel] || len(out) >= 8 {
			return
		}
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !info.IsDir() {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	for _, c := range entryCandidates {
		add(c)
	}
	if matches, err := filepath.Glob(filepath.Join(root, "cmd", "*", "main.go")); err == nil {
		sort.Strings(matches)
		for _, m := range matches {
			if rel, err := filepath.Rel(root, m); err == nil {
				add(filepath.ToSlash(rel))
			}
		}
	}
	return out
}

func manifest(root string) string {
	if raw, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "module ") {
				return "Go module `" + strings.TrimSpace(strings.TrimPrefix(line, "module ")) + "`"
			}
		}
		return "Go module"
	}
	if raw, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
		var pkg struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &pkg) == nil && pkg.Name != "" {
			return "Node package `" + pkg.Name + "`"
		}
	}
	if raw, err := os.ReadFile(filepath.Join(root, "Cargo.toml")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "name =") {
				return "Rust crate " + strings.TrimSpace(strings.TrimPrefix(line, "name ="))
			}
		}
	}
	return ""
}

func memoryFile(rel string) bool {
	switch rel {
	case "AGENTS.md", "wiki.md", "index.md":
		return true
	}
	return false
}

func changed(root string, files []File) []File {
	if list := changedGit(root); len(list) > 0 {
		var out []File
		for _, rel := range list {
			if memoryFile(rel) {
				continue
			}
			for _, f := range files {
				if f.Rel == rel {
					out = append(out, f)
					break
				}
			}
			if len(out) == 10 {
				break
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	sorted := make([]File, 0, len(files))
	for _, file := range files {
		if !memoryFile(file.Rel) {
			sorted = append(sorted, file)
		}
	}
	sort.Slice(sorted, func(a, b int) bool { return sorted[a].Mod.After(sorted[b].Mod) })
	if len(sorted) > 10 {
		sorted = sorted[:10]
	}
	return sorted
}

func changedGit(root string) []string {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return nil
	}
	cmd := exec.Command("git", "-C", root, "log", "-n", "20", "--name-only", "--pretty=format:")
	cmd.Stderr = nil
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var list []string
	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		list = append(list, line)
		if len(list) == 12 {
			break
		}
	}
	return list
}
