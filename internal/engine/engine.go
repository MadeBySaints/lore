// Package engine keeps a project's memory bank current.
package engine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"lore/internal/bank"
	"lore/internal/fsutil"
	"lore/internal/harness"
	"lore/internal/proc"
	"lore/internal/project"
	"lore/internal/render"
	"lore/internal/state"
	"lore/internal/transcripts"
)

// Result summarizes a sync.
type Result struct {
	Root     string    `json:"root"`
	Created  []string  `json:"created,omitempty"`
	Updated  []string  `json:"updated,omitempty"`
	Files    int       `json:"files"`
	Sessions int       `json:"sessions"`
	Notes    int       `json:"notes"`
	LastSync time.Time `json:"lastSync"`
	// CloudOnly counts chats that keep a thread but no local transcript.
	CloudOnly int `json:"cloudOnly,omitempty"`
	// Issues are stores that could not be read, so silence is never mistaken
	// for an empty project.
	Issues []string `json:"issues,omitempty"`
	// Coverage counts the transcripts read per source and how many belong to
	// this project.
	Coverage []transcripts.Coverage `json:"coverage,omitempty"`
	// Skipped is set when another Lore process held the write lock.
	Skipped bool `json:"skipped,omitempty"`
}

// InstallResult summarizes connect/init.
type InstallResult struct {
	Result
	ClaudeHooks bool `json:"claudeHooks"`
	ClaudeMCP   bool `json:"claudeMCP"`
	FreebuffMCP bool `json:"freebuffMCP"`
	Gitignore   bool `json:"gitignore"`
}

// Status describes a project's memory bank for the UI and `lore status`.
type Status struct {
	Root      string                 `json:"root"`
	Name      string                 `json:"name"`
	Agents    bool                   `json:"agents"`
	Wiki      bool                   `json:"wiki"`
	Index     bool                   `json:"index"`
	Sessions  int                    `json:"sessions"`
	Notes     int                    `json:"notes"`
	LastSync  time.Time              `json:"lastSync"`
	Claude    bool                   `json:"claude"`
	ClaudeMCP bool                   `json:"claudeMCP"`
	Freebuff  bool                   `json:"freebuff"`
	CloudOnly int                    `json:"cloudOnly,omitempty"`
	Issues    []string               `json:"issues,omitempty"`
	Coverage  []transcripts.Coverage `json:"coverage,omitempty"`
}

// Sync reads new transcripts, then rewrites the generated section of all three
// memory files. Text outside the lore markers is never touched. Only one Lore
// process writes a project at a time; a second one returns Skipped rather than
// racing the watcher, a hook or the MCP server.
func Sync(root string, now time.Time) (Result, error) {
	return syncProject(root, now, true)
}

func syncProject(root string, now time.Time, useLock bool) (Result, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return Result{}, err
	}
	root = resolved
	if useLock {
		lock, err := fsutil.Acquire(filepath.Join(root, ".lore", "sync.lock"))
		if errors.Is(err, fsutil.ErrLocked) {
			// Do not claim a sync time or zero counts: no work was done.
			return Result{Root: root, Skipped: true}, nil
		}
		if err != nil {
			return Result{}, err
		}
		defer lock.Release()
	}
	result := Result{Root: root, LastSync: now}

	created, err := bank.Ensure(root)
	if err != nil {
		return result, err
	}
	result.Created = created

	st, err := state.Load(root)
	if err != nil {
		return result, err
	}
	sessions, seen, diag := transcripts.Collect(root, st.Files)
	st.Files = seen
	// Coverage accumulates: a transcript is counted when it is read, and a
	// stamped one is not read again, so the totals stay a census of each
	// source instead of dropping to the few files this sync happened to touch.
	// A stamp-version change forces a full re-read, so the census restarts
	// instead of counting every transcript a second time. Issues are replaced
	// every run, so a repaired store stops being reported.
	previousCoverage := st.Diagnostics.Coverage
	if st.Diagnostics.CoverageVersion != transcripts.StampVersion {
		previousCoverage = nil
	}
	diag.CoverageVersion = transcripts.StampVersion
	diag.Coverage = transcripts.AddCoverage(previousCoverage, diag.Coverage)
	if !diag.DesktopRead {
		// The Desktop store was not parsed this run; its Cloud count still
		// describes the last successful read.
		diag.CloudOnly = st.Diagnostics.CloudOnly
	}
	st.Diagnostics = diag
	st.MergeSessions(sessions)
	annotateCommits(root, st, now)

	snap, snapErr := project.Scan(root)
	if snapErr != nil {
		return result, snapErr
	}
	exe, _ := os.Executable()
	docs, err := render.Bank(root, st, snap, now, exe)
	if err != nil {
		return result, err
	}

	blocks := []struct {
		name string
		body string
	}{
		{bank.AgentsFile, docs.Agent},
		{bank.WikiFile, docs.Wiki},
		{bank.IndexFile, docs.Index},
	}
	for _, block := range blocks {
		changed, err := bank.SetBlock(filepath.Join(root, block.name), block.body)
		if err != nil {
			return result, err
		}
		if changed {
			result.Updated = append(result.Updated, block.name)
		}
	}

	// The journal keeps every digest, including the ones wiki.md no longer
	// renders, and stays local: .lore is gitignored while wiki.md is committed.
	if err := fsutil.WriteString(bank.JournalPath(root), docs.Journal); err != nil {
		return result, err
	}

	st.LastSync = now
	if err := st.Save(root); err != nil {
		return result, err
	}
	result.Files = snap.TotalFiles
	result.Sessions = len(st.Sessions)
	result.Notes = len(st.Notes)
	result.CloudOnly = st.Diagnostics.CloudOnly
	result.Issues = st.Diagnostics.Issues
	result.Coverage = st.Diagnostics.Coverage
	return result, nil
}

// annotateCommits links recent sessions to the commit that landed their work.
// It runs at most every ten minutes, and only for sessions from the last seven
// days, so the watcher does not shell out to git on every tick.
func annotateCommits(root string, st *state.State, now time.Time) {
	if !st.CommitScan.IsZero() && now.Sub(st.CommitScan) < 10*time.Minute {
		return
	}
	st.CommitScan = now
	horizon := now.AddDate(0, 0, -7)
	var pending []int
	for i, session := range st.Sessions {
		if session.Commit != "" || session.Ended.IsZero() || session.Ended.Before(horizon) || len(session.Files) == 0 {
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 {
		return
	}
	since := st.Sessions[pending[0]].Started
	for _, i := range pending {
		if started := st.Sessions[i].Started; !started.IsZero() && (since.IsZero() || started.Before(since)) {
			since = started
		}
	}
	commits := project.RecentCommits(root, since.Add(-time.Hour))
	if len(commits) == 0 {
		return
	}
	for _, i := range pending {
		session := &st.Sessions[i]
		files := session.Files
		if len(session.Changed) > 0 {
			// Prefer what the session changed: a file it only read says nothing
			// about which commit landed its work.
			files = session.Changed
		}
		if hash := project.MatchCommit(session.Started, session.Ended, files, commits); hash != "" {
			session.Commit = hash
		}
	}
}

// Install prepares a project: memory files, Claude hooks, the Freebuff MCP
// registration, the gitignore guard, and a first sync.
func Install(root, exe string) (InstallResult, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return InstallResult{}, err
	}
	root = resolved
	created, err := bank.Ensure(root)
	if err != nil {
		return InstallResult{}, err
	}
	claudeChanged, err := harness.InstallClaude(root, exe)
	if err != nil {
		return InstallResult{}, err
	}
	claudeMCPChanged, err := harness.InstallClaudeMCP(root, exe)
	if err != nil {
		return InstallResult{}, err
	}
	freebuffChanged, err := harness.InstallFreebuff(root, exe)
	if err != nil {
		return InstallResult{}, err
	}
	gitChanged, err := harness.EnsureGitignore(root)
	if err != nil {
		return InstallResult{}, err
	}
	result, err := Sync(root, time.Now())
	if err != nil {
		return InstallResult{}, err
	}
	result.Created = created
	return InstallResult{
		Result:      result,
		ClaudeHooks: claudeChanged || harness.ClaudeInstalled(root),
		ClaudeMCP:   claudeMCPChanged || harness.ClaudeMCPInstalled(root),
		FreebuffMCP: freebuffChanged || harness.FreebuffInstalled(root),
		Gitignore:   gitChanged,
	}, nil
}

// Remember records a note and refreshes the memory files.
func Remember(root, text string, now time.Time) (Result, bool, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return Result{}, false, err
	}
	root = resolved
	if _, err := bank.Ensure(root); err != nil {
		return Result{}, false, err
	}
	lock, err := fsutil.AcquireWithin(filepath.Join(root, ".lore", "sync.lock"), 5*time.Second)
	if err != nil {
		return Result{Root: root}, false, err
	}
	defer lock.Release()
	st, err := state.Load(root)
	if err != nil {
		return Result{}, false, err
	}
	added := st.AddNote(text, now)
	if added {
		if err := st.Save(root); err != nil {
			return Result{}, false, err
		}
	}
	result, err := syncProject(root, now, false)
	return result, added, err
}

// Inspect reads the current memory bank without syncing.
func Inspect(root string) (Status, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return Status{}, err
	}
	root = resolved
	status := Status{
		Root:      root,
		Name:      bank.Name(root),
		Agents:    bank.Exists(root, bank.AgentsFile),
		Wiki:      bank.Exists(root, bank.WikiFile),
		Index:     bank.Exists(root, bank.IndexFile),
		Claude:    harness.ClaudeInstalled(root),
		ClaudeMCP: harness.ClaudeMCPInstalled(root),
		Freebuff:  harness.FreebuffInstalled(root),
	}
	st, err := state.Load(root)
	if err != nil {
		return status, err
	}
	status.Sessions = len(st.Sessions)
	status.Notes = len(st.Notes)
	status.LastSync = st.LastSync
	status.CloudOnly = st.Diagnostics.CloudOnly
	status.Issues = st.Diagnostics.Issues
	status.Coverage = st.Diagnostics.Coverage
	return status, nil
}

// HookInput is the payload Claude Code sends on stdin.
type HookInput struct {
	HookEventName  string `json:"hook_event_name"`
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	CWD            string `json:"cwd"`
	Source         string `json:"source"`
}

// HandleHook runs on a Claude Code lifecycle event. It refreshes in the
// background and, at session start, returns the small memory prompt.
func HandleHook(root string, in HookInput) (string, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return "", err
	}
	root = resolved
	if _, err := bank.Ensure(root); err != nil {
		return "", err
	}
	if os.Getenv("LORE_NO_SPAWN") == "" {
		_ = proc.Self("sync", "--project", root, "--quiet")
	}
	if in.HookEventName != "SessionStart" {
		return "", nil
	}
	exe, _ := os.Executable()
	payload := map[string]any{
		"suppressOutput": true,
		"hookSpecificOutput": map[string]any{
			"hookEventName":     "SessionStart",
			"additionalContext": render.Prompt(root, exe),
		},
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}
