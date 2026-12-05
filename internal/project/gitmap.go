package project

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// gitFileCache avoids re-listing a large repository on every watcher tick. The
// key is HEAD plus the index mtime, so a commit or a stage invalidates it. The
// short TTL lets newly created untracked files appear without waiting for the
// next commit.
var gitFileCache = struct {
	sync.Mutex
	entries map[string]gitFilesEntry
}{entries: map[string]gitFilesEntry{}}

type gitFilesEntry struct {
	key   string
	files []string
	at    time.Time
}

// listProjectFiles returns the files that belong to the project. A git
// repository uses tracked plus untracked-but-not-ignored files, which keeps
// node_modules, build output and virtualenvs out without hard-coding every
// ecosystem's ignore rules. A folder without git falls back to the walk.
func listProjectFiles(root string) ([]string, bool) {
	if !isGitRepo(root) {
		return nil, false
	}
	files, err := gitProjectFiles(root)
	if err != nil {
		return nil, false
	}
	return files, true
}

func isGitRepo(root string) bool {
	info, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

func gitProjectFiles(root string) ([]string, error) {
	key := gitCacheKey(root)
	if key != "" {
		gitFileCache.Lock()
		entry, ok := gitFileCache.entries[root]
		gitFileCache.Unlock()
		if ok && entry.key == key && time.Since(entry.at) < 8*time.Second {
			return entry.files, nil
		}
	}
	out, err := gitOutput(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var files []string
	seen := map[string]bool{}
	for _, raw := range bytes.Split(out, []byte{0}) {
		rel := filepath.ToSlash(strings.TrimSpace(string(raw)))
		if rel == "" || seen[rel] {
			continue
		}
		seen[rel] = true
		files = append(files, rel)
		if len(files) >= 5000 {
			break
		}
	}
	gitFileCache.Lock()
	if len(gitFileCache.entries) > 32 {
		gitFileCache.entries = map[string]gitFilesEntry{}
	}
	gitFileCache.entries[root] = gitFilesEntry{key: key, files: files, at: time.Now()}
	gitFileCache.Unlock()
	return files, nil
}

// gitCacheKey is HEAD plus the index mtime. It is deliberately cheap: this runs
// before every sync, while the listing it protects can walk thousands of files.
func gitCacheKey(root string) string {
	head := strings.TrimSpace(string(mustGit(root, "rev-parse", "HEAD")))
	index := filepath.Join(root, ".git", "index")
	if info, err := os.Stat(index); err == nil {
		return head + "|" + info.ModTime().UTC().Format(time.RFC3339Nano)
	}
	return head
}

func gitOutput(root string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	return cmd.Output()
}

func mustGit(root string, args ...string) []byte {
	out, _ := gitOutput(root, args...)
	return out
}

func gitBranch(root string) string {
	if !isGitRepo(root) {
		return ""
	}
	out, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	branch := strings.TrimSpace(string(out))
	if branch == "HEAD" {
		return "detached HEAD"
	}
	return branch
}

// CommitInfo is a compact commit line for index.md; it is separate from Commit
// because the map only needs the subject, not the touched paths.
type CommitInfo struct {
	Hash    string
	Subject string
	When    time.Time
}

func recentCommitInfo(root string) []CommitInfo {
	if !isGitRepo(root) {
		return nil
	}
	out, err := gitOutput(root, "log", "-n", "5", "--date=short", "--pretty=format:%h%x1f%cs%x1f%s")
	if err != nil {
		return nil
	}
	var commits []CommitInfo
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "\x1f", 3)
		if len(parts) != 3 || parts[0] == "" {
			continue
		}
		when, _ := time.Parse("2006-01-02", parts[1])
		commits = append(commits, CommitInfo{Hash: parts[0], When: when, Subject: parts[2]})
	}
	return commits
}
