// Package state stores Lore's bookkeeping: which transcripts were read, the
// recorded notes, and the session digests rendered into the memory bank.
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
}

// Path is the bookkeeping file for a project.
func Path(root string) string {
	return filepath.Join(root, ".lore", "state.json")
}

// Load reads a project's state, returning an empty one when it is missing. A
// corrupt file is an error: overwriting it would silently delete the notes it
// still holds.
func Load(root string) (*State, error) {
	s := &State{Version: Version}
	raw, err := os.ReadFile(Path(root))
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, s); err != nil {
		return s, fmt.Errorf("%s is unreadable (%v); leaving it untouched", Path(root), err)
	}
	if s.Files == nil {
		s.Files = map[string]transcripts.Stamp{}
	}
	s.Version = Version
	return s, nil
}

// Save writes the state atomically.
func (s *State) Save(root string) error {
	s.Version = Version
	out, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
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
func (s *State) AddNote(text string, at time.Time) bool {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return false
	}
	if len(text) > 600 {
		text = strings.TrimSpace(text[:597]) + "..."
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
		haystack := []string{session.Title, session.Did, session.Source, session.Model, session.Commit}
		haystack = append(haystack, session.Asked...)
		haystack = append(haystack, session.Files...)
		if strings.Contains(strings.ToLower(strings.Join(haystack, "\n")), needle) {
			out = append(out, session)
		}
	}
	return out
}

// RecentSessions returns up to limit sessions, newest first.
func (s *State) RecentSessions(limit int) []transcripts.Session {
	if len(s.Sessions) < limit {
		limit = len(s.Sessions)
	}
	out := make([]transcripts.Session, limit)
	copy(out, s.Sessions[:limit])
	return out
}
