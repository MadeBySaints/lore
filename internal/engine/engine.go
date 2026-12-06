// Package engine keeps a project's memory bank current.
package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"lore/internal/archive"
	"lore/internal/bank"
	"lore/internal/fsutil"
	"lore/internal/harness"
	"lore/internal/notify"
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
	// Conflicts are preserved managed blocks that need a person's review.
	Conflicts []string `json:"conflicts,omitempty"`
	// Coverage counts the transcripts read per source and how many belong to
	// this project.
	Coverage []transcripts.Coverage `json:"coverage,omitempty"`
	// Skipped is set when another Lore process held the write lock.
	Skipped bool `json:"skipped,omitempty"`
	// WebhookError reports a failed optional delivery. The memory write is
	// still successful; callers print this instead of failing the command.
	WebhookError string `json:"webhookError,omitempty"`
}

// ExportResult is a portable memory snapshot. The archive bytes are omitted
// from JSON mode so a caller cannot accidentally mix the envelope with a
// summary.
type ExportResult struct {
	Notes    int    `json:"notes"`
	Handoffs int    `json:"handoffs"`
	Sessions int    `json:"sessions"`
	Data     []byte `json:"-"`
}

// ImportResult reports the additive merge and the sync that rendered it.
type ImportResult struct {
	Root   string         `json:"root"`
	Counts archive.Counts `json:"counts"`
	Result Result         `json:"result"`
}

// Export reads the current memory into a portable archive. It does not create
// or modify project files; a missing state simply produces an empty archive.
func Export(root string, now time.Time) (ExportResult, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return ExportResult{}, err
	}
	st, err := state.Load(resolved)
	if err != nil {
		return ExportResult{}, err
	}
	a := archive.New(bank.Name(resolved), st, now)
	data, err := archive.Encode(a)
	if err != nil {
		return ExportResult{}, err
	}
	return ExportResult{
		Notes:    len(a.Notes),
		Handoffs: len(a.Handoffs),
		Sessions: len(a.Sessions),
		Data:     data,
	}, nil
}

// Import validates an archive, merges it additively under the project lock and
// refreshes the memory bank. It never removes a target note, handoff or digest.
func Import(root string, raw []byte, now time.Time) (ImportResult, error) {
	in, err := archive.Decode(raw)
	if err != nil {
		return ImportResult{}, err
	}
	resolved, err := bank.Resolve(root)
	if err != nil {
		return ImportResult{}, err
	}
	if _, err := bank.Ensure(resolved); err != nil {
		return ImportResult{}, err
	}
	lock, err := fsutil.AcquireWithin(filepath.Join(resolved, ".lore", "sync.lock"), 5*time.Second)
	if err != nil {
		return ImportResult{Root: resolved}, err
	}
	defer lock.Release()
	st, err := state.Load(resolved)
	if err != nil {
		return ImportResult{}, err
	}
	counts := archive.Merge(st, in, now)
	result := ImportResult{Root: resolved, Counts: counts}
	if counts.Total() == 0 {
		return result, nil
	}
	// Keep the pre-import state so a failed bank refresh does not leave the
	// target with no way back. This is separate from the schema migration .bak.
	if raw, err := os.ReadFile(state.Path(resolved)); err == nil {
		if err := fsutil.Write(state.Path(resolved)+".pre-import", raw); err != nil {
			return ImportResult{}, err
		}
	}
	if err := st.Save(resolved); err != nil {
		return ImportResult{}, err
	}
	synced, err := syncProject(resolved, now, false, true)
	if err != nil {
		return result, err
	}
	result.Result = synced
	return result, nil
}

// InstallResult summarizes connect/init.
type InstallResult struct {
	Result
	ClaudeHooks bool     `json:"claudeHooks"`
	ClaudeMCP   bool     `json:"claudeMCP"`
	FreebuffMCP bool     `json:"freebuffMCP"`
	Gitignore   bool     `json:"gitignore"`
	Targets     []string `json:"targets,omitempty"`
	// Removed names legacy instruction targets cleaned up by this install.
	Removed []string `json:"removed,omitempty"`
}

// Status describes a project's memory bank for the UI and `lore status`.
type Status struct {
	Root      string    `json:"root"`
	Name      string    `json:"name"`
	Agents    bool      `json:"agents"`
	Wiki      bool      `json:"wiki"`
	Index     bool      `json:"index"`
	Sessions  int       `json:"sessions"`
	Notes     int       `json:"notes"`
	LastSync  time.Time `json:"lastSync"`
	Claude    bool      `json:"claude"`
	ClaudeMCP bool      `json:"claudeMCP"`
	Freebuff  bool      `json:"freebuff"`
	CloudOnly int       `json:"cloudOnly,omitempty"`
	Issues    []string  `json:"issues,omitempty"`
	Conflicts []string  `json:"conflicts,omitempty"`
	// ConflictCount counts preserved block files on disk, including ones from
	// earlier syncs whose detail strings are no longer in diagnostics.
	ConflictCount int                    `json:"conflictCount,omitempty"`
	Coverage      []transcripts.Coverage `json:"coverage,omitempty"`
	// Handoff is the newest agent-authored briefing, when there is one.
	Handoff     string    `json:"handoff,omitempty"`
	HandoffAt   time.Time `json:"handoffAt,omitempty"`
	HandoffCard string    `json:"handoffCard,omitempty"`
}

// Sync reads new transcripts, then rewrites the generated section of all three
// memory files. Text outside the lore markers is never touched. Only one Lore
// process writes a project at a time; a second one returns Skipped rather than
// racing the watcher, a hook or the MCP server.
func Sync(root string, now time.Time) (Result, error) {
	return syncProject(root, now, true, true)
}

// syncProject refreshes the bank. notifySync is false for commands that emit a
// more specific note, handoff or forget event after the refresh, so one action
// does not produce two webhooks.
func syncProject(root string, now time.Time, useLock, notifySync bool) (Result, error) {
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
	if err := ensureShim(root); err != nil {
		return result, err
	}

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
	docs, err := render.BankWithOptions(root, st, snap, now, render.Options{
		SuppressCloudWarnings: SuppressCloudWarnings(),
	})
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
		changed, err := setManagedBlock(root, st, block.name, block.body, now, &result)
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
	result.Sessions = st.SessionCount()
	result.Notes = len(st.Notes)
	result.CloudOnly = st.Diagnostics.CloudOnly
	result.Issues = st.Diagnostics.Issues
	result.Conflicts = st.Diagnostics.Conflicts
	result.Coverage = st.Diagnostics.Coverage
	if notifySync && (len(result.Created) > 0 || len(result.Updated) > 0 || len(sessions) > 0) {
		emit(root, &result, notify.Event{
			Event:    "sync",
			Sessions: result.Sessions,
			Notes:    result.Notes,
			Created:  result.Created,
			Updated:  result.Updated,
		})
	}
	return result, nil
}

// emit sends an optional event without turning a receiver failure into a failed
// memory write. The first error is kept because it is the actionable one.
func emit(root string, result *Result, event notify.Event) {
	if result.WebhookError != "" {
		return
	}
	if err := notify.Send(root, event); err != nil {
		result.WebhookError = err.Error()
	}
}

// annotateCommits links recent sessions to the commit that landed their work.
// It runs at most every ten minutes, and only for sessions from the last seven
// days, so the watcher does not shell out to git on every tick.
func annotateCommits(root string, st *state.State, now time.Time) {
	horizon := now.AddDate(0, 0, -7)
	var pending []int
	needBackfill := false
	for i, session := range st.Sessions {
		if session.Commit != "" && session.CommitSubject == "" {
			needBackfill = true
		}
		if session.Commit != "" || session.Ended.IsZero() || session.Ended.Before(horizon) || len(session.Files) == 0 {
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 && !needBackfill {
		return
	}
	if !st.CommitScan.IsZero() && len(pending) == 0 && now.Sub(st.CommitScan) < 10*time.Minute {
		return
	}
	st.CommitScan = now
	since := time.Time{}
	for _, i := range pending {
		if started := st.Sessions[i].Started; !started.IsZero() && (since.IsZero() || started.Before(since)) {
			since = started
		}
	}
	if len(pending) > 0 {
		since = since.Add(-time.Hour)
	}
	commits := project.RecentCommits(root, since)
	if len(commits) == 0 {
		return
	}
	byHash := make(map[string]project.Commit, len(commits))
	for _, commit := range commits {
		byHash[project.ShortHash(commit.Hash)] = commit
	}
	// Backfill subjects for sessions linked before the subject was stored.
	for i := range st.Sessions {
		session := &st.Sessions[i]
		if session.Commit != "" && session.CommitSubject == "" {
			if commit, ok := byHash[session.Commit]; ok {
				session.CommitSubject = transcripts.Redact(commit.Subject)
			}
		}
	}
	for _, i := range pending {
		session := &st.Sessions[i]
		files := session.Files
		if len(session.Changed) > 0 {
			files = session.Changed
		}
		if commit := project.MatchCommitInfo(session.Started, session.Ended, files, commits); commit != nil {
			session.Commit = project.ShortHash(commit.Hash)
			session.CommitSubject = transcripts.Redact(commit.Subject)
		}
	}
}

// ensureShim writes a project-local launcher. The committed prompt can then use
// one relative command that works without Lore on PATH.
func ensureShim(root string) error {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return nil
	}
	path := render.ShimPath(root)
	var content string
	if runtime.GOOS == "windows" {
		content = "@echo off\r\n\"" + exe + "\" %*\r\n"
	} else {
		content = "#!/bin/sh\nexec \"" + exe + "\" \"$@\"\n"
	}
	if raw, err := os.ReadFile(path); err == nil && string(raw) == content {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := fsutil.Write(path, []byte(content)); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(path, 0o755)
	}
	return nil
}

// setManagedBlock replaces one generated section, but first preserves a block a
// person edited outside Lore. The copy is local and the sync reports it, so a
// hand edit is never silently lost.
func setManagedBlock(root string, st *state.State, name, body string, now time.Time, result *Result) (bool, error) {
	path := filepath.Join(root, name)
	replaceAny := false
	if raw, err := os.ReadFile(path); err == nil {
		current, _, _, ok := bank.SelectBlock(string(raw), st.Blocks[name])
		if !ok && st.Blocks[name] != "" {
			// A hand edit can replace the generated body with a bare marker
			// pair, which has no generated heading left to recognize. A single
			// pair is the only safe fallback; preserve it as a conflict and
			// replace it rather than appending a duplicate block.
			if candidate, _, _, anyOK := bank.SelectBlockAny(string(raw), st.Blocks[name]); anyOK {
				current, ok, replaceAny = candidate, true, true
			}
		}
		if ok {
			previous := st.Blocks[name]
			if previous != "" && previous != bank.Hash(current) {
				conflictRel := filepath.ToSlash(filepath.Join(".lore", "conflicts", fmt.Sprintf("%s.%s.md", name, now.Format("20060102-150405"))))
				if err := fsutil.WriteString(filepath.Join(root, filepath.FromSlash(conflictRel)), current+"\n"); err != nil {
					return false, err
				}
				conflict := fmt.Sprintf("%s was edited outside Lore; the previous block was saved to %s", name, conflictRel)
				st.Diagnostics.Conflicts = append(st.Diagnostics.Conflicts, conflict)
				result.Conflicts = append(result.Conflicts, conflict)
			}
		}
	}
	body = bank.MarkManaged(body)
	var changed bool
	var err error
	if replaceAny {
		changed, err = bank.SetBlockExpectedAny(path, body, st.Blocks[name])
	} else {
		changed, err = bank.SetBlockExpected(path, body, st.Blocks[name])
	}
	if err != nil {
		return false, err
	}
	if st.Blocks == nil {
		st.Blocks = map[string]string{}
	}
	st.Blocks[name] = bank.Hash(body)
	return changed, nil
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
	targets, err := harness.InstallInstructionTargets(root, render.PortablePrompt())
	if err != nil {
		return InstallResult{}, err
	}
	removed, err := harness.RemoveLegacyInstructionTargets(root)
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
		Targets:     targets,
		Removed:     removed,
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
	result, err := syncProject(root, now, false, false)
	if err == nil && added {
		text := ""
		if len(st.Notes) > 0 {
			text = st.Notes[len(st.Notes)-1].Text
		}
		emit(root, &result, notify.Event{Event: "note", Notes: result.Notes, Text: text})
	}
	return result, added, err
}

// Handoff records an agent-authored briefing and refreshes the memory files.
// The record is standalone: an MCP server does not know which chat called it.
func Handoff(root string, h state.Handoff, now time.Time) (Result, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return Result{}, err
	}
	root = resolved
	if _, err := bank.Ensure(root); err != nil {
		return Result{}, err
	}
	lock, err := fsutil.AcquireWithin(filepath.Join(root, ".lore", "sync.lock"), 5*time.Second)
	if err != nil {
		return Result{Root: root}, err
	}
	defer lock.Release()
	card, err := state.CleanCardURL(h.Card)
	if err != nil {
		return Result{}, err
	}
	h.Card = card
	st, err := state.Load(root)
	if err != nil {
		return Result{}, err
	}
	h = state.CleanHandoff(h)
	if !st.AddHandoff(h, now) {
		return Result{}, fmt.Errorf("handoff needs a summary")
	}
	if err := st.Save(root); err != nil {
		return Result{}, err
	}
	result, err := syncProject(root, now, false, false)
	if err == nil {
		emit(root, &result, notify.Event{Event: "handoff", Text: h.Summary, Next: h.Next, Avoid: h.Avoid})
	}
	return result, err
}

// Forget removes a note or tombstones a session, then refreshes the memory
// files. Forgetting a session keeps a tombstone so a later transcript change
// cannot bring it back. It returns how many records were removed.
func Forget(root, source, id, note string, now time.Time) (Result, int, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return Result{}, 0, err
	}
	root = resolved
	if _, err := bank.Ensure(root); err != nil {
		return Result{}, 0, err
	}
	lock, err := fsutil.AcquireWithin(filepath.Join(root, ".lore", "sync.lock"), 5*time.Second)
	if err != nil {
		return Result{Root: root}, 0, err
	}
	defer lock.Release()
	st, err := state.Load(root)
	if err != nil {
		return Result{}, 0, err
	}
	removed := 0
	switch {
	case strings.TrimSpace(note) != "":
		removed = st.ForgetNote(note)
	case strings.TrimSpace(id) != "" && strings.TrimSpace(source) != "":
		if st.ForgetSession(source, id, now) {
			removed = 1
		}
	default:
		return Result{}, 0, fmt.Errorf("give --note, or both --session and --source")
	}
	if removed == 0 {
		return Result{Root: root}, 0, fmt.Errorf("nothing matched")
	}
	if err := st.Save(root); err != nil {
		return Result{}, 0, err
	}
	result, err := syncProject(root, now, false, false)
	if err == nil && removed > 0 {
		emit(root, &result, notify.Event{Event: "forget", Sessions: result.Sessions, Notes: result.Notes, Removed: removed})
	}
	return result, removed, err
}

// suppressCloudWarnings is the process-wide copy of the user's setting. main
// and the dashboard set it from config once; tests keep the zero value.
var suppressCloudWarnings atomic.Bool

// SetSuppressCloudWarnings applies the user's Cloud-notice preference to every
// document this process generates.
func SetSuppressCloudWarnings(value bool) { suppressCloudWarnings.Store(value) }

// SuppressCloudWarnings reports the current preference.
func SuppressCloudWarnings() bool { return suppressCloudWarnings.Load() }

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
	status.Sessions = st.SessionCount()
	status.Notes = len(st.Notes)
	status.LastSync = st.LastSync
	status.CloudOnly = st.Diagnostics.CloudOnly
	for _, conflict := range st.Diagnostics.Conflicts {
		// A preserved block that was already reviewed and dismissed must stop
		// being reported even before the next sync rewrites diagnostics.
		if preservedBlockExists(root, conflict) {
			status.Conflicts = append(status.Conflicts, conflict)
		}
	}
	for _, issue := range st.Diagnostics.Issues {
		// States written before the split put preserved blocks in Issues. A
		// conflict is not an unreadable store, so classify it once here for
		// every reader instead of asking each output to filter the text.
		if strings.Contains(issue, "was edited outside Lore") {
			if preservedBlockExists(root, issue) {
				status.Conflicts = append(status.Conflicts, issue)
			}
			continue
		}
		status.Issues = append(status.Issues, issue)
	}
	if matches, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "*.md")); len(matches) > 0 {
		status.ConflictCount = len(matches)
	}
	status.Coverage = st.Diagnostics.Coverage
	if h := st.LatestHandoff(); h != nil {
		status.Handoff = h.Summary
		status.HandoffAt = h.At
		status.HandoffCard = h.Card
	}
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
	context := render.Prompt(root, exe)
	if st, err := state.Load(root); err == nil {
		if block := render.HandoffBlock(st.LatestHandoff()); block != "" {
			context += "\n\n" + block
		}
	}
	payload := map[string]any{
		"suppressOutput": true,
		"hookSpecificOutput": map[string]any{
			"hookEventName":     "SessionStart",
			"additionalContext": context,
		},
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}
