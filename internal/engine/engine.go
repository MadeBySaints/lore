// Package engine keeps a project's memory bank current.
package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lore/internal/bank"
	"lore/internal/fsutil"
	"lore/internal/harness"
	"lore/internal/proc"
	"lore/internal/project"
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
			return Result{Root: root, LastSync: now, Skipped: true}, nil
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
	coverage := transcripts.AddCoverage(st.Diagnostics.Coverage, diag.Coverage)
	if diag.Scanned > 0 || len(diag.Issues) > 0 {
		diag.Coverage = coverage
		st.Diagnostics = diag
	} else {
		st.Diagnostics.Coverage = coverage
	}
	st.MergeSessions(sessions)
	annotateCommits(root, st, now)

	snap, snapErr := project.Scan(root)
	if snapErr != nil {
		return result, snapErr
	}

	blocks := []struct {
		name string
		body string
	}{
		{bank.AgentsFile, bank.AgentBlock(root)},
		{bank.WikiFile, wikiMarkdown(st)},
		{bank.IndexFile, indexMarkdown(snap, st, now)},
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
	if err := fsutil.WriteString(bank.JournalPath(root), journalMarkdown(root, st)); err != nil {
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
		Root:     root,
		Name:     bank.Name(root),
		Agents:   bank.Exists(root, bank.AgentsFile),
		Wiki:     bank.Exists(root, bank.WikiFile),
		Index:    bank.Exists(root, bank.IndexFile),
		Claude:   harness.ClaudeInstalled(root),
		Freebuff: harness.FreebuffInstalled(root),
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
	payload := map[string]any{
		"suppressOutput": true,
		"hookSpecificOutput": map[string]any{
			"hookEventName":     "SessionStart",
			"additionalContext": bank.Prompt(root),
		},
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}

// maxWikiNotes and maxWikiSessions keep wiki.md short. It is the file every
// session reads first, so it holds the curated state and a pointer to the
// journal instead of the digest stream.
const (
	maxWikiNotes    = 60
	maxWikiSessions = 5
)

func wikiMarkdown(st *state.State) string {
	var b strings.Builder
	b.WriteString(bank.StartMarker + "\n")
	b.WriteString("_Lore maintains this section. Anything outside the lore markers is left alone._\n\n")

	b.WriteString("## Decisions and notes\n\n")
	if len(st.Notes) == 0 {
		b.WriteString("- Nothing recorded yet. Add one with `lore remember \"<decision>\"`, or let an agent call `lore_remember`.\n")
	}
	oldest := len(st.Notes) - maxWikiNotes
	if oldest < 0 {
		oldest = 0
	}
	for i := len(st.Notes) - 1; i >= oldest; i-- {
		note := st.Notes[i]
		fmt.Fprintf(&b, "- **%s** — %s\n", note.At.Format("2 Jan 2006"), note.Text)
	}
	if oldest > 0 {
		fmt.Fprintf(&b, "- _%d older note(s) are kept and stay searchable with `lore_search`._\n", oldest)
	}

	b.WriteString("\n## Recent sessions\n\n")
	sessions := st.RecentSessions(maxWikiSessions)
	if len(sessions) == 0 {
		b.WriteString("- No captured sessions yet. Lore reads Claude Code, Codex, Freebuff CLI and local Freebuff Desktop transcripts for this folder.\n")
	}
	for _, session := range sessions {
		when := session.Ended
		if when.IsZero() {
			when = session.Started
		}
		label := "unknown date"
		if !when.IsZero() {
			label = when.Format("2 Jan 2006 15:04")
		}
		title := session.Title
		if title == "" {
			title = "Untitled session"
		}
		fmt.Fprintf(&b, "- %s · %s · %s", label, session.Source, title)
		if session.Commit != "" {
			fmt.Fprintf(&b, " · `%s`", session.Commit)
		}
		b.WriteString("\n")
	}
	if st.Diagnostics.CloudOnly > 0 {
		fmt.Fprintf(&b, "\n_%d chat(s) ran in Freebuff Cloud and have no local transcript, so they cannot be captured here. Use a local/BYOK model for chats Lore should keep._\n", st.Diagnostics.CloudOnly)
	}
	b.WriteString("\n_")
	fmt.Fprintf(&b, "%d sessions · %d notes · full digests in `%s`", len(st.Sessions), len(st.Notes), bank.JournalRel)
	b.WriteString("_\n")
	b.WriteString(bank.EndMarker)
	return b.String()
}

// journalMarkdown holds every digest, including the ones wiki.md no longer
// renders. It lives in .lore/, which is gitignored, and lore_search reads it,
// so the full history is available without costing every session.
func journalMarkdown(root string, st *state.State) string {
	var b strings.Builder
	b.WriteString("# Lore journal\n\n")
	fmt.Fprintf(&b, "_Every captured session digest for %s, newest first. This file is local to the project and is not committed; `wiki.md` keeps the curated state._\n\n", bank.Name(root))
	if len(st.Sessions) == 0 {
		b.WriteString("_No sessions captured yet._\n")
		return b.String()
	}
	for _, session := range st.Sessions {
		writeDigest(&b, session)
	}
	fmt.Fprintf(&b, "_%d sessions_\n", len(st.Sessions))
	return b.String()
}

// writeDigest renders one session's full digest for the journal.
func writeDigest(b *strings.Builder, session transcripts.Session) {
	day := session.Ended
	if day.IsZero() {
		day = session.Started
	}
	when := "unknown date"
	if !day.IsZero() {
		when = day.Format("2 Jan 2006 15:04")
	}
	title := session.Title
	if title == "" {
		title = "Untitled session"
	}
	fmt.Fprintf(b, "## %s · %s · %s\n\n", when, session.Source, title)
	if len(session.Asked) > 0 {
		fmt.Fprintf(b, "- Asked: %s\n", strings.Join(session.Asked, " / "))
	}
	if session.Did != "" {
		fmt.Fprintf(b, "- Result: %s\n", session.Did)
	}
	if session.Model != "" {
		fmt.Fprintf(b, "- Model: %s\n", session.Model)
	}
	if len(session.Changed) > 0 {
		fmt.Fprintf(b, "- Changed: %s%s\n", codeList(session.Changed), moreFiles(session.ChangedMore))
	}
	if len(session.Read) > 0 {
		fmt.Fprintf(b, "- Read: %s%s\n", codeList(session.Read), moreFiles(session.ReadMore))
	}
	if len(session.Changed) == 0 && len(session.Read) == 0 && len(session.Files) > 0 {
		// Digests recorded before the split hold only the union.
		fmt.Fprintf(b, "- Touched: %s\n", codeList(session.Files))
	}
	if session.Commit != "" {
		fmt.Fprintf(b, "- Landed in: `%s`\n", session.Commit)
	}
	if session.File != "" {
		fmt.Fprintf(b, "- Source: `%s` · %d records\n", filepath.Base(session.File), session.Records)
	}
	b.WriteString("\n")
}

func indexMarkdown(snap project.Snapshot, st *state.State, now time.Time) string {
	var b strings.Builder
	b.WriteString(bank.StartMarker + "\n")
	fmt.Fprintf(&b, "_Generated by Lore on %s · %d files · %d lines_\n\n",
		now.Format("2 Jan 2006"), snap.TotalFiles, snap.TotalLines)

	b.WriteString("## Start here\n\n")
	if snap.Manifest != "" {
		fmt.Fprintf(&b, "- %s\n", snap.Manifest)
	}
	if len(snap.Entries) == 0 {
		b.WriteString("- No entry files detected.\n")
	}
	for _, entry := range snap.Entries {
		fmt.Fprintf(&b, "- `%s`\n", entry)
	}

	if len(snap.Languages) > 0 {
		b.WriteString("\n## Languages\n\n")
		for _, language := range snap.Languages {
			fmt.Fprintf(&b, "- %s — %d files\n", language.Name, language.Files)
		}
	}

	b.WriteString("\n## Layout\n\n")
	for _, folder := range snap.Folders {
		label := folder.Name
		if label != "root files" {
			label += "/"
		}
		if folder.Lines > 0 {
			fmt.Fprintf(&b, "- `%s` — %d files, %d lines\n", label, folder.Files, folder.Lines)
		} else {
			fmt.Fprintf(&b, "- `%s` — %d files\n", label, folder.Files)
		}
	}
	if snap.Truncated {
		b.WriteString("- The walk stopped at the file cap; deep folders may be missing.\n")
	}

	if len(snap.Changed) > 0 {
		b.WriteString("\n## Recently changed\n\n")
		for _, file := range snap.Changed {
			fmt.Fprintf(&b, "- `%s` — %s\n", file.Rel, fileDay(now, file.Mod))
		}
	}

	b.WriteString("\n## Sessions\n\n")
	sessions := st.RecentSessions(10)
	if len(sessions) == 0 {
		b.WriteString("- No captured sessions yet.\n")
	}
	for _, session := range sessions {
		when := session.Ended
		if when.IsZero() {
			when = session.Started
		}
		label := "unknown date"
		if !when.IsZero() {
			label = when.Format("2 Jan 2006")
		}
		title := session.Title
		if title == "" {
			title = "Untitled session"
		}
		fmt.Fprintf(&b, "- %s · %s · %s\n", label, session.Source, title)
	}
	if st.Diagnostics.CloudOnly > 0 {
		fmt.Fprintf(&b, "- %d chat(s) ran in Freebuff Cloud and have no local transcript.\n", st.Diagnostics.CloudOnly)
	}
	b.WriteString("\n" + bank.EndMarker)
	return b.String()
}

func moreFiles(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf(" (+%d more)", n)
}

func codeList(files []string) string {
	parts := make([]string, 0, len(files))
	for _, file := range files {
		parts = append(parts, "`"+file+"`")
	}
	return strings.Join(parts, ", ")
}

// fileDay keeps the index stable between syncs: it only changes when the
// calendar day of the file's modification does.
func fileDay(now, mod time.Time) string {
	if mod.IsZero() {
		return "unknown"
	}
	y1, m1, d1 := now.Date()
	y2, m2, d2 := mod.Date()
	today := time.Date(y1, m1, d1, 0, 0, 0, 0, time.UTC)
	day := time.Date(y2, m2, d2, 0, 0, 0, 0, time.UTC)
	switch {
	case today.Equal(day):
		return "today"
	case today.AddDate(0, 0, -1).Equal(day):
		return "yesterday"
	default:
		return mod.Format("2 Jan 2006")
	}
}
