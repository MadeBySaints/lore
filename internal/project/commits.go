package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Commit is one git commit with the paths it touched.
type Commit struct {
	Hash    string
	Subject string
	When    time.Time
	Files   []string
}

// RecentCommits reads the project's commits since a time, oldest first. It
// returns nothing when git is absent or the folder is not a repository, so
// Lore keeps working in projects without git.
func RecentCommits(root string, since time.Time) []Commit {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return nil
	}
	args := []string{"-C", root, "log", "-n", "200", "--name-only", "--pretty=format:%x00%H%x1f%ct%x1f%s"}
	if !since.IsZero() {
		args = append(args, "--since="+since.Format(time.RFC3339))
	}
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil
	}
	var commits []Commit
	for _, chunk := range strings.Split(string(out), "\x00") {
		lines := strings.Split(strings.TrimSpace(chunk), "\n")
		if len(lines) == 0 {
			continue
		}
		fields := strings.Split(lines[0], "\x1f")
		if len(fields) < 3 {
			continue
		}
		var seconds int64
		for _, c := range fields[1] {
			if c < '0' || c > '9' {
				seconds = 0
				break
			}
			seconds = seconds*10 + int64(c-'0')
		}
		if seconds == 0 {
			continue
		}
		commit := Commit{Hash: fields[0], Subject: strings.TrimSpace(fields[2]), When: time.Unix(seconds, 0)}
		for _, line := range lines[1:] {
			line = strings.TrimSpace(line)
			if line != "" {
				commit.Files = append(commit.Files, filepath.ToSlash(line))
			}
		}
		commits = append(commits, commit)
	}
	// git prints newest first; matching wants the first commit after a session.
	for i, j := 0, len(commits)-1; i < j; i, j = i+1, j-1 {
		commits[i], commits[j] = commits[j], commits[i]
	}
	return commits
}

// MatchCommit returns the short hash of the earliest commit after a session
// that touched one of the files the session touched. The window tolerates a
// commit made a little before the chat ended and up to six hours after.
func MatchCommit(start, end time.Time, files []string, commits []Commit) string {
	if commit := MatchCommitInfo(start, end, files, commits); commit != nil {
		return shortHash(commit.Hash)
	}
	return ""
}

// MatchCommitInfo is MatchCommit with the whole commit, including its subject.
func MatchCommitInfo(start, end time.Time, files []string, commits []Commit) *Commit {
	if len(files) == 0 || end.IsZero() {
		return nil
	}
	want := make(map[string]bool, len(files))
	for _, file := range files {
		want[filepath.ToSlash(strings.TrimSpace(file))] = true
	}
	from := start.Add(-30 * time.Minute)
	to := end.Add(6 * time.Hour)
	for i := range commits {
		commit := &commits[i]
		if commit.When.Before(from) || commit.When.After(to) {
			continue
		}
		for _, file := range commit.Files {
			if want[file] {
				return commit
			}
		}
	}
	return nil
}

// ShortHash is the seven-character form used in the memory files.
func ShortHash(hash string) string { return shortHash(hash) }

func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}
