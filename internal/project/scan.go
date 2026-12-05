// Package project builds the compact code map rendered into index.md.
package project

import (
	"bufio"
	"encoding/json"
	"go/parser"
	"go/token"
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

// Package is a module or folder with a purpose an agent can navigate by.
type Package struct {
	Path    string
	Purpose string
}

// TestFolder is a directory holding test files.
type TestFolder struct {
	Path  string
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

	Packages    []Package
	Commands    []string
	Tests       int
	TestFolders []TestFolder
	Branch      string
	Commits     []CommitInfo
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

// Scan discovers the project's source files and builds the code map. A git
// repository is read through git ls-files so ignored dependency and build
// folders never flood the map; without git it falls back to a bounded walk.
func Scan(root string) (Snapshot, error) {
	root = filepath.Clean(root)
	snap := Snapshot{Changed: []File{}}
	folders := map[string]*Folder{}
	languages := map[string]int{}

	rels, fromGit := listProjectFiles(root)
	if !fromGit {
		walked, err := walkProject(root)
		if err != nil {
			return snap, err
		}
		rels = walked
	}
	for i := range rels {
		rels[i] = filepath.ToSlash(rels[i])
	}
	sort.Strings(rels)

	for _, rel := range rels {
		rel = filepath.ToSlash(strings.TrimSpace(rel))
		if rel == "" || rel == ".mcp.json" || strings.HasPrefix(rel, ".lore/") {
			continue
		}
		if skipRel(rel) {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(rel))
		if skipExt[ext] || strings.HasSuffix(rel, ".min.js") || strings.HasSuffix(rel, ".map") {
			continue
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
			continue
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
	snap.Packages = packages(root, rels)
	snap.Tests, snap.TestFolders = tests(rels)
	snap.Commands = commands(root, rels, snap.Tests > 0)
	if snap.Tests > 0 && len(snap.Commands) == 0 {
		snap.Commands = append(snap.Commands, "the project's own test command")
	}
	snap.Branch = gitBranch(root)
	snap.Commits = recentCommitInfo(root)
	return snap, nil
}

func skipRel(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		if skipDirs[part] {
			return true
		}
		// Keep .github (workflows are useful), skip other hidden folders.
		if strings.HasPrefix(part, ".") && part != ".github" {
			return true
		}
	}
	return false
}

// walkProject is the no-git fallback. It is bounded and skips the same folders
// as the old scan, so a huge dependency tree cannot stall a sync.
func walkProject(root string) ([]string, error) {
	var rels []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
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
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	return rels, err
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
	if !isGitRepo(root) {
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

// packages finds a one-line purpose per Go package and per manifest. It reads
// only package doc comments and top-level descriptions; this is a map, not a
// symbol index.
func packages(root string, rels []string) []Package {
	byDir := map[string][]string{}
	for _, rel := range rels {
		if !strings.HasSuffix(rel, ".go") {
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		byDir[dir] = append(byDir[dir], rel)
	}
	var out []Package
	for dir, files := range byDir {
		sort.Strings(files)
		if purpose := goPackagePurpose(root, files); purpose != "" {
			out = append(out, Package{Path: dir, Purpose: purpose})
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Path == "." {
			return true
		}
		if out[b].Path == "." {
			return false
		}
		return out[a].Path < out[b].Path
	})
	if len(out) > 20 {
		// Keep the root and the first packages in path order; they are the ones
		// a new reader is most likely to open.
		out = out[:20]
	}
	if desc := manifestPurpose(root); desc != "" {
		for i := range out {
			if out[i].Path == "." {
				out[i].Purpose = desc
				return out
			}
		}
		out = append([]Package{{Path: ".", Purpose: desc}}, out...)
	}
	return out
}

func goPackagePurpose(root string, files []string) string {
	fset := token.NewFileSet()
	for _, rel := range files {
		if strings.HasSuffix(rel, "_test.go") {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Stat(path)
		if err != nil || info.Size() > 256*1024 {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil || file.Doc == nil {
			continue
		}
		if purpose := firstSentence(file.Doc.Text()); purpose != "" {
			return purpose
		}
	}
	return ""
}

func firstSentence(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return ""
	}
	if i := strings.Index(text, ". "); i > 0 {
		text = text[:i]
	}
	runes := []rune(text)
	if len(runes) > 140 {
		return strings.TrimSpace(string(runes[:137])) + "..."
	}
	return text
}

func manifestPurpose(root string) string {
	if raw, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
		var pkg struct {
			Description string `json:"description"`
		}
		if json.Unmarshal(raw, &pkg) == nil {
			return firstSentence(pkg.Description)
		}
	}
	for _, name := range []string{"pyproject.toml", "Cargo.toml"} {
		if raw, err := os.ReadFile(filepath.Join(root, name)); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "description") {
					if _, value, ok := strings.Cut(line, "="); ok {
						return firstSentence(strings.Trim(strings.TrimSpace(value), `"'`))
					}
				}
			}
		}
	}
	return ""
}

// commands lists the few commands a new agent actually needs. It prefers
// manifests and Make targets over guessing from file extensions.
func commands(root string, rels []string, hasTests bool) []string {
	var out []string
	add := func(command string) {
		if command == "" || len(out) >= 8 {
			return
		}
		for _, existing := range out {
			if existing == command {
				return
			}
		}
		out = append(out, command)
	}
	has := func(name string) bool {
		for _, rel := range rels {
			if rel == name {
				return true
			}
		}
		return false
	}
	if has("go.mod") {
		add("go test ./...")
		add("go build ./...")
		add("go vet ./...")
	}
	if has("package.json") {
		runner := "npm"
		switch {
		case has("bun.lockb") || has("bun.lock"):
			runner = "bun"
		case has("pnpm-lock.yaml"):
			runner = "pnpm"
		case has("yarn.lock"):
			runner = "yarn"
		}
		if raw, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
			var pkg struct {
				Scripts map[string]string `json:"scripts"`
			}
			if json.Unmarshal(raw, &pkg) == nil {
				for _, name := range []string{"dev", "build", "test", "lint", "start"} {
					if _, ok := pkg.Scripts[name]; ok {
						add(runner + " run " + name)
					}
				}
			}
		}
	}
	if has("pyproject.toml") && hasTests {
		add("python -m pytest")
	}
	if has("Cargo.toml") {
		add("cargo test")
		add("cargo build")
	}
	if has("Makefile") {
		if raw, err := os.ReadFile(filepath.Join(root, "Makefile")); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "#") {
					continue
				}
				name, _, ok := strings.Cut(line, ":")
				name = strings.TrimSpace(name)
				if !ok || name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "%$ ") {
					continue
				}
				add("make " + name)
				if len(out) >= 8 {
					break
				}
			}
		}
	}
	return out
}

// tests counts test files and the folders they live in, so index.md points at
// where to run or extend them instead of only saying a total.
func tests(rels []string) (int, []TestFolder) {
	counts := map[string]int{}
	total := 0
	for _, rel := range rels {
		base := strings.ToLower(filepath.Base(rel))
		if !isTestFile(base) {
			continue
		}
		total++
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "." {
			dir = "root"
		}
		counts[dir]++
	}
	var folders []TestFolder
	for path, files := range counts {
		folders = append(folders, TestFolder{Path: path, Files: files})
	}
	sort.Slice(folders, func(a, b int) bool {
		if folders[a].Files != folders[b].Files {
			return folders[a].Files > folders[b].Files
		}
		return folders[a].Path < folders[b].Path
	})
	if len(folders) > 6 {
		folders = folders[:6]
	}
	return total, folders
}

func isTestFile(base string) bool {
	switch {
	case strings.HasSuffix(base, "_test.go"),
		strings.HasSuffix(base, ".test.js"), strings.HasSuffix(base, ".test.ts"),
		strings.HasSuffix(base, ".test.tsx"), strings.HasSuffix(base, ".test.jsx"),
		strings.HasSuffix(base, ".spec.js"), strings.HasSuffix(base, ".spec.ts"),
		strings.HasSuffix(base, ".spec.tsx"), strings.HasSuffix(base, ".spec.jsx"),
		strings.HasSuffix(base, "_test.py"), strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py"):
		return true
	}
	return false
}
