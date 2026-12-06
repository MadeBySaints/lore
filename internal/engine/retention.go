package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lore/internal/archive"
	"lore/internal/bank"
	"lore/internal/fsutil"
	"lore/internal/state"
	"lore/internal/transcripts"
)

// PruneResult reports a deliberate archive-and-remove of old session digests.
type PruneResult struct {
	Root      string    `json:"root"`
	Before    time.Time `json:"before"`
	Archived  int       `json:"archived"`
	Remaining int       `json:"remaining"`
	Archive   string    `json:"archive,omitempty"`
	DryRun    bool      `json:"dryRun,omitempty"`
	Result    *Result   `json:"result,omitempty"`
}

// ReadRetention returns the journal policy without changing anything.
func ReadRetention(root string) (state.Retention, error) {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return state.Retention{}, err
	}
	st, err := state.Load(resolved)
	if err != nil {
		return state.Retention{}, err
	}
	return st.Retention, nil
}

// SetRetention stores a journal policy and re-renders the bank. The cap only
// shortens the journal view; stored digests are never dropped.
func SetRetention(root string, retention state.Retention, now time.Time) (state.Retention, Result, error) {
	if err := retention.Validate(); err != nil {
		return retention, Result{}, err
	}
	resolved, err := bank.Resolve(root)
	if err != nil {
		return retention, Result{}, err
	}
	if _, err := bank.Ensure(resolved); err != nil {
		return retention, Result{}, err
	}
	lock, err := fsutil.AcquireWithin(filepath.Join(resolved, ".lore", "sync.lock"), 5*time.Second)
	if err != nil {
		return retention, Result{Root: resolved}, err
	}
	defer lock.Release()
	st, err := state.Load(resolved)
	if err != nil {
		return retention, Result{}, err
	}
	st.Retention = retention
	if err := st.Save(resolved); err != nil {
		return retention, Result{}, err
	}
	result, err := syncProject(resolved, now, false, true)
	return retention, result, err
}

// Prune archives sessions older than before, then removes exactly those
// digests from state. It refuses to write over an existing archive and keeps a
// pre-prune state copy, so the removal is deliberate and reversible. File
// stamps stay in place, so an unchanged transcript is not read again; a
// transcript that changes later can still produce a fresh digest.
func Prune(root string, before time.Time, archivePath string, dryRun bool, now time.Time) (PruneResult, error) {
	if before.IsZero() {
		return PruneResult{}, fmt.Errorf("prune needs a cutoff date")
	}
	archivePath = strings.TrimSpace(archivePath)
	if !dryRun && archivePath == "" {
		return PruneResult{}, fmt.Errorf("prune needs --archive FILE so no digest is dropped without a copy")
	}
	resolved, err := bank.Resolve(root)
	if err != nil {
		return PruneResult{}, err
	}
	lock, err := fsutil.AcquireWithin(filepath.Join(resolved, ".lore", "sync.lock"), 5*time.Second)
	if err != nil {
		return PruneResult{Root: resolved}, err
	}
	defer lock.Release()
	st, err := state.Load(resolved)
	if err != nil {
		return PruneResult{}, err
	}
	result := PruneResult{Root: resolved, Before: before, DryRun: dryRun}
	var selected []transcripts.Session
	keys := map[string]bool{}
	for _, session := range st.Sessions {
		if session.Empty() || st.ForgotSession(session.Source, session.ID) {
			continue
		}
		when := session.Ended
		if when.IsZero() {
			when = session.Started
		}
		if when.IsZero() || !when.Before(before) {
			continue
		}
		selected = append(selected, session)
		keys[session.Source+"\x00"+session.ID] = true
	}
	result.Archived = len(selected)
	result.Remaining = st.SessionCount() - len(selected)
	if result.Remaining < 0 {
		result.Remaining = 0
	}
	if dryRun || len(selected) == 0 {
		return result, nil
	}
	if _, err := os.Stat(archivePath); err == nil {
		return result, fmt.Errorf("archive already exists: %s; choose a new file", archivePath)
	} else if !os.IsNotExist(err) {
		return result, err
	}
	archived := archive.NewSessions(bank.Name(resolved), selected, now)
	encoded, err := archive.Encode(archived)
	if err != nil {
		return result, err
	}
	if err := fsutil.WritePrivate(archivePath, encoded); err != nil {
		return result, err
	}
	result.Archive = archivePath
	// Keep the pre-prune state even though the archive exists: the state also
	// has notes, handoffs and stamps the archive does not carry.
	if raw, readErr := os.ReadFile(state.Path(resolved)); readErr == nil {
		if err := fsutil.WritePrivate(state.Path(resolved)+".pre-prune", raw); err != nil {
			return result, err
		}
	}
	kept := st.Sessions[:0]
	for _, session := range st.Sessions {
		if keys[session.Source+"\x00"+session.ID] {
			continue
		}
		kept = append(kept, session)
	}
	st.Sessions = kept
	if err := st.Save(resolved); err != nil {
		return result, err
	}
	synced, err := syncProject(resolved, now, false, true)
	if err != nil {
		return result, err
	}
	result.Result = &synced
	result.Remaining = synced.Sessions
	return result, nil
}
