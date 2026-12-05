// Package state stores Lore's bookkeeping: which transcripts were read, the
// recorded notes, and the session digests rendered into the memory bank.
//
// The file is versioned. A newer Lore may write a schema this build does not
// understand, so Load refuses it instead of silently overwriting notes; an
// older file is migrated and copied to state.json.bak before it is rewritten.
package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lore/internal/fsutil"
	"lore/internal/transcripts"
)

// Version is the schema this build writes. Changing the shape of State means
// bumping it and adding the conversion to migrate.
const Version = 1

// Note is something the user or an agent asked Lore to keep.
type Note struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// State is persisted in <root>/.lore/state.json.
type State struct {
	Version     int                          `json:"version"`
	Notes       []Note                       `json:"notes"`
	Sessions    []transcripts.Session        `json:"sessions"`
	Files       map[string]transcripts.Stamp `json:"files"`
	LastSync    time.Time                    `json:"lastSync"`
	Diagnostics transcripts.Diagnostics      `json:"diagnostics,omitempty"`
	// CommitScan is when git was last asked to link sessions to commits, so a
	// busy watcher does not run git log on every tick.
	CommitScan time.Time `json:"commitScan,omitempty"`

	// needsBackup is set when Load had to migrate an older file, so Save keeps
	// the original once before replacing it. It is not persisted.
	needsBackup bool
}

// Path is the bookkeeping file for a project.
func Path(root string) string {
	return filepath.Join(root, ".lore", "state.json")
}

// Load reads a project's state, returning an empty one when it is missing. A
// corrupt file is an error: overwriting it would silently delete the notes it
// still holds.
func Load(root string) (*State, error) {
	path := Path(root)
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &State{Version: Version, Files: map[string]transcripts.Stamp{}}, nil
	}
	if err != nil {
		return &State{Version: Version}, err
	}
	var header struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(raw, &header) // an unversioned file is schema 0
	if header.Version > Version {
		return &State{Version: Version}, fmt.Errorf(
			"%s was written by a newer Lore (schema %d, this build reads %d); upgrade Lore or move the file aside",
			path, header.Version, Version)
	}
	s := &State{}
	if err := json.Unmarshal(raw, s); err != nil {
		return s, fmt.Errorf("%s is unreadable (%v); leaving it untouched", path, err)
	}
	s.migrate(header.Version)
	s.needsBackup = header.Version < Version
	s.Version = Version
	return s, nil
}

// migrate brings an older schema forward. Schema 0 is a file written before the
// version field existed; its keys are the same, so only the defaults are needed.
func (s *State) migrate(from int) {
	if s.Files == nil {
		s.Files = map[string]transcripts.Stamp{}
	}
	switch {
	case from < 1:
		// Nothing to convert: version 0 had the same field names.
	}
}

// Save writes the state atomically, keeping one backup of a file it migrated.
func (s *State) Save(root string) error {
	s.Version = Version
	out, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	if s.needsBackup {
		if raw, readErr := os.ReadFile(Path(root)); readErr == nil {
			if err := fsutil.Write(Path(root)+".bak", raw); err != nil {
				return err
			}
		}
		s.needsBackup = false
	}
	return fsutil.Write(Path(root), append(out, '\n'))
}

// MergeSessions folds freshly parsed sessions into the stored ones. A session
// is replaced when the new parse saw at least as many records, so a re-read
// after a reset never loses the richer digest.
func (s *State) MergeSessions(in []transcripts.Session) {
	index := make(map[string]int, len(s.Sessions))
	for i, old := range s.Sessions {
		index[old.ID] = i
	}
	for _, fresh := range in {
		if fresh.ID == "" {
			continue
		}
		i, ok := index[fresh.ID]
		if !ok {
			s.Sessions = append(s.Sessions, fresh)
			index[fresh.ID] = len(s.Sessions) - 1
			continue
		}
		old := s.Sessions[i]
		if fresh.Records < old.Records && !fresh.Ended.After(old.Ended) {
			continue
		}
		if !old.Started.IsZero() && (fresh.Started.IsZero() || old.Started.Before(fresh.Started)) {
			fresh.Started = old.Started
		}
		s.Sessions[i] = fresh
	}
	sort.SliceStable(s.Sessions, func(a, b int) bool {
		return s.Sessions[a].Ended.After(s.Sessions[b].Ended)
	})
	// Sessions are never truncated. Their file stamps stay in Files, so a
	// dropped session would never be parsed again: the digest would be lost
	// for good. Rendering limits how many are shown, not how many are kept.
}

// AddNote records a note once. It returns false for an empty or duplicate note.
// The text is redacted before it is stored: wiki.md is committed, and a note is
// the most likely place for a pasted credential to reach it.
func (s *State) AddNote(text string, at time.Time) bool {
	text = transcripts.Redact(strings.Join(strings.Fields(text), " "))
	if text == "" {
		return false
	}
	// Clip by runes, not bytes, so a multi-byte character is never split.
	if runes := []rune(text); len(runes) > 600 {
		text = strings.TrimSpace(string(runes[:597])) + "..."
	}
	for _, n := range s.Notes {
		if strings.EqualFold(n.Text, text) {
			return false
		}
	}
	s.Notes = append(s.Notes, Note{At: at, Text: text})
	return true
}

// SearchSessions returns sessions whose digest mentions needle, newest first.
func (s *State) SearchSessions(needle string, limit int) []transcripts.Session {
	needle = strings.ToLower(strings.TrimSpace(needle))
	if needle == "" {
		return nil
	}
	var out []transcripts.Session
	for _, session := range s.Sessions {
		if limit > 0 && len(out) >= limit {
			break
		}
		if session.Empty() {
			continue
		}
		haystack := []string{session.Title, session.Did, session.Source, session.Model, session.Commit}
		haystack = append(haystack, session.Asked...)
		haystack = append(haystack, session.Files...)
		if strings.Contains(strings.ToLower(strings.Join(haystack, "\n")), needle) {
			out = append(out, session)
		}
	}
	return out
}

// RecentSessions returns up to limit non-empty sessions, newest first.
func (s *State) RecentSessions(limit int) []transcripts.Session {
	if limit <= 0 {
		return nil
	}
	out := make([]transcripts.Session, 0, limit)
	for _, session := range s.Sessions {
		if session.Empty() {
			continue
		}
		out = append(out, session)
		if len(out) == limit {
			break
		}
	}
	return out
}

// SessionCount is the number of digests with something to show. Empty digests
// remain stored so their transcripts are never re-read, but they are not memory.
func (s *State) SessionCount() int {
	count := 0
	for _, session := range s.Sessions {
		if !session.Empty() {
			count++
		}
	}
	return count
}
