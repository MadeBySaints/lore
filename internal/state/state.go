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
	"net/url"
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
const Version = 3

// HandoffLimit is the number of briefings kept in state. The limit belongs to
// state, not to an individual writer, so imports and normal handoffs cannot
// disagree about when history is full.
const HandoffLimit = 50

// Note is something the user or an agent asked Lore to keep.
type Note struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// Handoff is an agent-authored record of where work stopped. It is deliberately
// not tied to a session ID: an MCP server does not know which chat called it,
// and a handoff is more useful as its own durable record.
type Handoff struct {
	At      time.Time `json:"at"`
	Source  string    `json:"source,omitempty"`
	Author  string    `json:"author,omitempty"`
	Summary string    `json:"summary"`
	Next    []string  `json:"next,omitempty"`
	Avoid   []string  `json:"avoid,omitempty"`
	Open    []string  `json:"open,omitempty"`
	// Card is a read-only link to the board card this work advances. It is a
	// link, never imported board content: the card's text stays on the board
	// and is not treated as memory or as instructions.
	Card string `json:"card,omitempty"`
}

// Forgotten is a tombstone. A transcript stamp means a forgotten session would
// otherwise be parsed again after its file changes, so the tombstone is what
// keeps it forgotten.
type Forgotten struct {
	Source string    `json:"source"`
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
}

// Retention is a deliberate cap on the rendered journal. It never drops a
// stored digest: state stays complete and searchable, and only the journal
// view is shortened. Zero means unlimited.
type Retention struct {
	JournalSessions int `json:"journalSessions,omitempty"`
	JournalBytes    int `json:"journalBytes,omitempty"`
}

// Validate rejects a policy that cannot be rendered sensibly. A byte cap below
// 4 KiB would hide even the first digest, so it is refused rather than applied
// as a surprise empty journal.
func (r Retention) Validate() error {
	if r.JournalSessions < 0 {
		return fmt.Errorf("journal session cap cannot be negative")
	}
	if r.JournalBytes < 0 {
		return fmt.Errorf("journal byte cap cannot be negative")
	}
	if r.JournalBytes > 0 && r.JournalBytes < 4096 {
		return fmt.Errorf("journal byte cap must be 0 (unlimited) or at least 4096")
	}
	return nil
}

// State is persisted in <root>/.lore/state.json.
type State struct {
	Version     int                          `json:"version"`
	Notes       []Note                       `json:"notes"`
	Sessions    []transcripts.Session        `json:"sessions"`
	Files       map[string]transcripts.Stamp `json:"files"`
	LastSync    time.Time                    `json:"lastSync"`
	Diagnostics transcripts.Diagnostics      `json:"diagnostics,omitempty"`
	// Handoffs are agent-authored briefings, newest last. Only the latest is
	// rendered; the history stays searchable.
	Handoffs  []Handoff   `json:"handoffs,omitempty"`
	Forgotten []Forgotten `json:"forgotten,omitempty"`
	// Blocks records the hash of the managed block Lore last wrote per file, so
	// an edit made outside Lore can be preserved before it is replaced.
	Blocks map[string]string `json:"blocks,omitempty"`
	// CommitScan is when git was last asked to link sessions to commits, so a
	// busy watcher does not run git log on every tick.
	CommitScan time.Time `json:"commitScan,omitempty"`
	// Retention is the project's explicit journal policy.
	Retention Retention `json:"retention,omitempty"`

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
		return &State{Version: Version, Files: map[string]transcripts.Stamp{}, Blocks: map[string]string{}}, nil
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
	if s.Blocks == nil {
		s.Blocks = map[string]string{}
	}
	switch {
	case from < 1:
		// Nothing to convert: version 0 had the same field names for the
		// fields that existed.
	case from < 2:
		// Schema 2 adds handoffs, forget tombstones and managed-block hashes;
		// empty values are the correct defaults, and existing notes and
		// sessions carry over unchanged.
	case from < 3:
		// Schema 3 adds an optional journal retention policy. The zero value
		// is unlimited, which is what every older project had.
	}
}

// Save writes the state atomically, keeping one backup of a file it migrated.
func (s *State) Save(root string) error {
	s.Version = Version
	if s.Blocks == nil {
		s.Blocks = map[string]string{}
	}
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
		index[sessionKey(old.Source, old.ID)] = i
	}
	for _, fresh := range in {
		if fresh.ID == "" || s.ForgotSession(fresh.Source, fresh.ID) {
			continue
		}
		key := sessionKey(fresh.Source, fresh.ID)
		i, ok := index[key]
		if !ok {
			s.Sessions = append(s.Sessions, fresh)
			index[key] = len(s.Sessions) - 1
			continue
		}
		old := s.Sessions[i]
		// A later read can be a shorter transcript (a provider compaction or
		// a rewritten file). Keep the richer digest: its transcript stamp is
		// already advanced, so the dropped records cannot be recovered.
		if fresh.Records < old.Records {
			continue
		}
		if !old.Started.IsZero() && (fresh.Started.IsZero() || old.Started.Before(fresh.Started)) {
			fresh.Started = old.Started
		}
		// A re-read transcript does not know which commit landed its files;
		// keep the link the state already earned instead of dropping it.
		if fresh.Commit == "" {
			fresh.Commit = old.Commit
			fresh.CommitSubject = old.CommitSubject
		} else if fresh.CommitSubject == "" && fresh.Commit == old.Commit {
			fresh.CommitSubject = old.CommitSubject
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

// MergeSession augments an existing session digest instead of replacing it.
// Target fields are never blanked or shortened; the incoming digest fills gaps,
// adds unseen list entries and may raise the record count. The normal sync path
// uses MergeSessions; this helper is for an imported, independently sourced
// digest with the same provider/session identity.
func MergeSession(old, incoming transcripts.Session) transcripts.Session {
	out := old
	out.Records = max(out.Records, incoming.Records)
	if out.Started.IsZero() {
		out.Started = incoming.Started
	}
	if out.Ended.IsZero() {
		out.Ended = incoming.Ended
	}
	if out.File == "" {
		out.File = incoming.File
	}
	if out.Title == "" {
		out.Title = incoming.Title
	}
	if out.Did == "" {
		out.Did = incoming.Did
	}
	if out.Model == "" {
		out.Model = incoming.Model
	}
	if out.Execution == "" {
		out.Execution = incoming.Execution
	}
	if out.Commit == "" {
		out.Commit = incoming.Commit
	}
	if out.CommitSubject == "" {
		out.CommitSubject = incoming.CommitSubject
	}
	out.Asked = mergeStrings(out.Asked, incoming.Asked, 4)
	out.Files = mergeStrings(out.Files, incoming.Files, 50)
	out.Changed = mergeStrings(out.Changed, incoming.Changed, 50)
	out.Read = mergeStrings(out.Read, incoming.Read, 50)
	out.ChangedMore = max(out.ChangedMore, incoming.ChangedMore)
	out.ReadMore = max(out.ReadMore, incoming.ReadMore)
	return out
}

// SameSession reports whether two digests carry the same displayable fields.
// It is used to avoid counting an idempotent import as a merge.
func SameSession(a, b transcripts.Session) bool {
	return a.ID == b.ID && a.Source == b.Source && a.File == b.File &&
		a.Started.Equal(b.Started) && a.Ended.Equal(b.Ended) &&
		a.Title == b.Title && equalStrings(a.Asked, b.Asked) && a.Did == b.Did &&
		equalStrings(a.Files, b.Files) && equalStrings(a.Changed, b.Changed) &&
		equalStrings(a.Read, b.Read) && a.ChangedMore == b.ChangedMore &&
		a.ReadMore == b.ReadMore && a.Model == b.Model && a.Execution == b.Execution &&
		a.Commit == b.Commit && a.CommitSubject == b.CommitSubject && a.Records == b.Records
}

func mergeStrings(a, b []string, maxItems int) []string {
	out := append([]string(nil), a...)
	if len(out) >= maxItems {
		return out
	}
	seen := make(map[string]bool, len(out)+len(b))
	for _, value := range out {
		seen[value] = true
	}
	for _, value := range b {
		if value == "" || seen[value] {
			continue
		}
		out = append(out, value)
		seen[value] = true
		if len(out) == maxItems {
			break
		}
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// AddNote records a note once. It returns false for an empty or duplicate note.
// The text is redacted before it is stored: wiki.md is committed, and a note is
// the most likely place for a pasted credential to reach it.
func (s *State) AddNote(text string, at time.Time) bool {
	return s.AddNoteAt(Note{At: at, Text: text})
}

// AddNoteAt is AddNote for an imported note whose original timestamp should be
// preserved. The text is cleaned the same way, and an empty or duplicate note is
// still rejected.
func (s *State) AddNoteAt(note Note) bool {
	note = CleanNote(note)
	if note.Text == "" {
		return false
	}
	for _, n := range s.Notes {
		if strings.EqualFold(n.Text, note.Text) {
			return false
		}
	}
	s.Notes = append(s.Notes, note)
	return true
}

// CleanNote normalizes note text for state and for the portable archive. Keeping
// one normalizer avoids the exported copy and the stored copy drifting apart.
func CleanNote(note Note) Note {
	text := transcripts.Redact(strings.Join(strings.Fields(note.Text), " "))
	// Clip by runes, not bytes, so a multi-byte character is never split.
	if runes := []rune(text); len(runes) > 600 {
		text = strings.TrimSpace(string(runes[:597])) + "..."
	}
	return Note{At: note.At, Text: text}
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
		if session.Empty() || s.ForgotSession(session.Source, session.ID) {
			continue
		}
		haystack := []string{session.Title, session.Did, session.Source, session.Model, session.Commit, session.CommitSubject}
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
		if session.Empty() || s.ForgotSession(session.Source, session.ID) {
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
		if !session.Empty() && !s.ForgotSession(session.Source, session.ID) {
			count++
		}
	}
	return count
}

// AddHandoff records an agent-authored briefing. The content is redacted and
// capped here, because it is rendered into committed files. History is kept,
// but only the newest record is shown.
func (s *State) AddHandoff(h Handoff, at time.Time) bool {
	if h.At.IsZero() {
		h.At = at
	}
	h = CleanHandoff(h)
	if h.Summary == "" {
		return false
	}
	s.Handoffs = append(s.Handoffs, h)
	if len(s.Handoffs) > HandoffLimit {
		s.Handoffs = s.Handoffs[len(s.Handoffs)-HandoffLimit:]
	}
	return true
}

// CleanHandoff normalizes a briefing without adding it to state. Archives use
// the same caps as a live handoff so a round trip cannot grow or weaken fields.
func CleanHandoff(h Handoff) Handoff {
	h.Source = clipText(transcripts.Redact(strings.TrimSpace(h.Source)), 60)
	h.Author = clipText(transcripts.Redact(strings.TrimSpace(h.Author)), 60)
	h.Summary = clipText(transcripts.Redact(strings.Join(strings.Fields(h.Summary), " ")), 400)
	h.Next = cleanList(h.Next, 5, 220)
	h.Avoid = cleanList(h.Avoid, 5, 220)
	h.Open = cleanList(h.Open, 5, 220)
	if card, err := CleanCardURL(h.Card); err == nil {
		h.Card = card
	} else {
		// An archive or an old state may carry a URL this build will not put in
		// a committed file. Keep the briefing and drop only the bad link.
		h.Card = ""
	}
	return h
}

// CleanCardURL validates the optional board-card link. Only an https URL with
// a host and no credentials is accepted, and characters that would break a
// Markdown autolink or inject a line are refused. The link is stored and
// rendered, never followed or read.
func CleanCardURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if len(raw) > 500 {
		return "", fmt.Errorf("a card link is limited to 500 characters")
	}
	if strings.ContainsAny(raw, " \t\r\n<>\"'`") {
		return "", fmt.Errorf("a card link cannot contain spaces, quotes or angle brackets")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("card link is not a valid URL: %w", err)
	}
	if !strings.EqualFold(parsed.Scheme, "https") || parsed.Hostname() == "" {
		return "", fmt.Errorf("a card link must be an https URL")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("a card link cannot contain a username or password")
	}
	return parsed.String(), nil
}

// LatestHandoff returns the newest handoff, or nil when none was recorded.
func (s *State) LatestHandoff() *Handoff {
	if len(s.Handoffs) == 0 {
		return nil
	}
	return &s.Handoffs[len(s.Handoffs)-1]
}

// ForgotSession reports whether a session is tombstoned.
func (s *State) ForgotSession(source, id string) bool {
	for _, f := range s.Forgotten {
		if f.Source == source && f.ID == id {
			return true
		}
	}
	return false
}

// ForgetSession removes a session digest and records a tombstone, so a later
// transcript change cannot bring it back. It returns true when the tombstone is
// new or a session was removed.
func sessionKey(source, id string) string { return source + "\x00" + id }

func (s *State) ForgetSession(source, id string, at time.Time) bool {
	if source == "" || id == "" {
		return false
	}
	changed := false
	kept := s.Sessions[:0]
	for _, session := range s.Sessions {
		if session.Source == source && session.ID == id {
			changed = true
			continue
		}
		kept = append(kept, session)
	}
	s.Sessions = kept
	if !s.ForgotSession(source, id) {
		s.Forgotten = append(s.Forgotten, Forgotten{Source: source, ID: id, At: at})
		changed = true
	}
	return changed
}

// ForgetNote removes notes whose text matches exactly, ignoring case. It
// returns how many were removed.
func (s *State) ForgetNote(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	kept := s.Notes[:0]
	removed := 0
	for _, note := range s.Notes {
		if strings.EqualFold(strings.TrimSpace(note.Text), text) {
			removed++
			continue
		}
		kept = append(kept, note)
	}
	s.Notes = kept
	return removed
}

func cleanList(values []string, maxItems, maxChars int) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = clipText(transcripts.Redact(strings.Join(strings.Fields(value), " ")), maxChars)
		if value != "" {
			out = append(out, value)
		}
		if len(out) == maxItems {
			break
		}
	}
	return out
}

func clipText(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
