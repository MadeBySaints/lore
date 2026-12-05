// Package archive moves a project's portable memory between Lore projects.
//
// The archive intentionally holds only notes, handoffs and session digests. It
// does not hold provider stamps, local transcript paths, managed-block hashes or
// forget tombstones: those describe one machine's files, not the memory itself.
// Import is additive and never deletes a target note, handoff or digest.
package archive

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"lore/internal/state"
	"lore/internal/transcripts"
)

const (
	// Format identifies the JSON envelope. It is deliberately not a provider
	// transcript format, so importing the wrong file fails before any write.
	Format = "lore-memory"
	// Version is the archive schema this build writes and reads.
	Version = 1

	handoffLimit = 50
)

// Archive is a portable snapshot of the memory that is not tied to transcript
// files or local paths.
type Archive struct {
	Format     string                `json:"format"`
	Version    int                   `json:"version"`
	ExportedAt time.Time             `json:"exportedAt"`
	Project    string                `json:"project,omitempty"`
	Notes      []state.Note          `json:"notes,omitempty"`
	Handoffs   []state.Handoff       `json:"handoffs,omitempty"`
	Sessions   []transcripts.Session `json:"sessions,omitempty"`
}

// Counts reports what an import changed. Total counts records that were added
// or merged; skipped records already existed or could not be imported.
type Counts struct {
	NotesAdded      int `json:"notesAdded"`
	NotesSkipped    int `json:"notesSkipped"`
	HandoffsAdded   int `json:"handoffsAdded"`
	HandoffsSkipped int `json:"handoffsSkipped"`
	SessionsAdded   int `json:"sessionsAdded"`
	SessionsMerged  int `json:"sessionsMerged"`
	SessionsSkipped int `json:"sessionsSkipped"`
}

// Total is the number of records the import added or merged.
func (c Counts) Total() int {
	return c.NotesAdded + c.HandoffsAdded + c.SessionsAdded + c.SessionsMerged
}

// New builds a redacted archive from a loaded state. The project is only a
// display name; no absolute path is written.
func New(project string, st *state.State, now time.Time) Archive {
	out := Archive{
		Format:     Format,
		Version:    Version,
		ExportedAt: now,
		Project:    cleanText(strings.TrimSpace(project), 80),
	}
	if st == nil {
		return out
	}
	for _, note := range st.Notes {
		if clean := cleanNote(note); clean.Text != "" {
			out.Notes = append(out.Notes, clean)
		}
	}
	for _, h := range st.Handoffs {
		if clean := cleanHandoff(h); clean.Summary != "" {
			out.Handoffs = append(out.Handoffs, clean)
		}
	}
	for _, session := range st.Sessions {
		if session.Empty() || st.ForgotSession(session.Source, session.ID) {
			continue
		}
		out.Sessions = append(out.Sessions, cleanSession(session))
	}
	return out
}

// Encode serializes an archive with a trailing newline.
func Encode(a Archive) ([]byte, error) {
	a.Format = Format
	a.Version = Version
	out, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// Decode validates the envelope before any state is touched.
func Decode(raw []byte) (Archive, error) {
	var a Archive
	if err := json.Unmarshal(raw, &a); err != nil {
		return a, fmt.Errorf("archive is not valid JSON: %w", err)
	}
	if a.Format != Format {
		return a, fmt.Errorf("not a Lore memory archive (format %q)", a.Format)
	}
	if a.Version > Version {
		return a, fmt.Errorf("archive uses schema %d, this build reads %d; upgrade Lore", a.Version, Version)
	}
	if a.Version != Version {
		return a, fmt.Errorf("archive schema %d is not supported; this build reads %d", a.Version, Version)
	}
	return a, nil
}

// Merge folds an archive into state without removing anything. Notes and
// handoffs are deduplicated; a session digest is replaced only when the archive
// copy saw at least as many transcript records as the target copy. A target
// forget tombstone always wins. The caller owns the file lock and Save.
func Merge(st *state.State, in Archive, now time.Time) Counts {
	var counts Counts
	if st == nil {
		return counts
	}

	seenNotes := make(map[string]bool, len(st.Notes)+len(in.Notes))
	for _, note := range st.Notes {
		seenNotes[noteKey(note.Text)] = true
	}
	for _, raw := range in.Notes {
		note := cleanNote(raw)
		if note.At.IsZero() {
			note.At = now
		}
		key := noteKey(note.Text)
		if note.Text == "" || seenNotes[key] {
			counts.NotesSkipped++
			continue
		}
		if st.AddNoteAt(note) {
			seenNotes[key] = true
			counts.NotesAdded++
		} else {
			counts.NotesSkipped++
		}
	}

	before := make(map[string]transcripts.Session, len(st.Sessions))
	for _, session := range st.Sessions {
		before[sessionKey(session)] = session
	}
	var fresh []transcripts.Session
	seenSessions := make(map[string]bool, len(in.Sessions))
	for _, raw := range in.Sessions {
		session := cleanSession(raw)
		key := sessionKey(session)
		if key == "" || session.Empty() || seenSessions[key] {
			counts.SessionsSkipped++
			continue
		}
		seenSessions[key] = true
		if old, ok := before[key]; ok && session.File == "" {
			// The archive strips the local transcript path. Keep the path the
			// target already knows rather than blanking it during a re-import.
			session.File = old.File
		}
		fresh = append(fresh, session)
	}
	st.MergeSessions(fresh)
	for _, session := range fresh {
		key := sessionKey(session)
		if st.ForgotSession(session.Source, session.ID) {
			counts.SessionsSkipped++
			continue
		}
		old, ok := before[key]
		if !ok {
			counts.SessionsAdded++
			continue
		}
		if session.Records < old.Records {
			counts.SessionsSkipped++
			continue
		}
		if sameSession(old, session) {
			counts.SessionsSkipped++
			continue
		}
		counts.SessionsMerged++
	}

	seenHandoffs := make(map[string]bool, len(st.Handoffs)+len(in.Handoffs))
	for _, h := range st.Handoffs {
		seenHandoffs[handoffKey(h)] = true
	}
	addedHandoffs := 0
	for _, raw := range in.Handoffs {
		h := cleanHandoff(raw)
		if h.At.IsZero() {
			h.At = now
		}
		key := handoffKey(h)
		if h.Summary == "" || seenHandoffs[key] {
			counts.HandoffsSkipped++
			continue
		}
		if st.AddHandoff(h, now) {
			seenHandoffs[key] = true
			addedHandoffs++
			counts.HandoffsAdded++
		} else {
			counts.HandoffsSkipped++
		}
	}
	if addedHandoffs > 0 {
		// AddHandoff appends. Sort before the cap so an older archived handoff
		// can never become the latest briefing merely because it was imported
		// after a newer target one.
		sort.SliceStable(st.Handoffs, func(i, j int) bool {
			return st.Handoffs[i].At.Before(st.Handoffs[j].At)
		})
		if len(st.Handoffs) > handoffLimit {
			st.Handoffs = st.Handoffs[len(st.Handoffs)-handoffLimit:]
		}
	}
	return counts
}

func sameSession(a, b transcripts.Session) bool {
	return a.ID == b.ID && a.Source == b.Source && a.File == b.File &&
		a.Started.Equal(b.Started) && a.Ended.Equal(b.Ended) &&
		a.Title == b.Title && equalStrings(a.Asked, b.Asked) && a.Did == b.Did &&
		equalStrings(a.Files, b.Files) && equalStrings(a.Changed, b.Changed) &&
		equalStrings(a.Read, b.Read) && a.ChangedMore == b.ChangedMore &&
		a.ReadMore == b.ReadMore && a.Model == b.Model && a.Execution == b.Execution &&
		a.Commit == b.Commit && a.CommitSubject == b.CommitSubject && a.Records == b.Records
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

func noteKey(text string) string {
	return strings.ToLower(strings.TrimSpace(text))
}

func sessionKey(session transcripts.Session) string {
	source := strings.TrimSpace(session.Source)
	id := strings.TrimSpace(session.ID)
	if source == "" || id == "" {
		return ""
	}
	return source + "\x00" + id
}

func handoffKey(h state.Handoff) string {
	return h.At.UTC().Format(time.RFC3339Nano) + "\x00" + strings.ToLower(strings.TrimSpace(h.Summary))
}

func cleanNote(note state.Note) state.Note {
	return state.Note{At: note.At, Text: cleanText(strings.Join(strings.Fields(note.Text), " "), 600)}
}

func cleanHandoff(h state.Handoff) state.Handoff {
	return state.Handoff{
		At:      h.At,
		Source:  cleanText(strings.TrimSpace(h.Source), 60),
		Author:  cleanText(strings.TrimSpace(h.Author), 60),
		Summary: cleanText(strings.Join(strings.Fields(h.Summary), " "), 400),
		Next:    cleanList(h.Next, 5, 220),
		Avoid:   cleanList(h.Avoid, 5, 220),
		Open:    cleanList(h.Open, 5, 220),
	}
}

// cleanSession keeps the digest but drops the local provider path. Every free
// text field is redacted again so an archive written by an older build, or by
// hand, cannot carry a credential into a new project.
func cleanSession(session transcripts.Session) transcripts.Session {
	clean := session
	clean.ID = cleanText(strings.TrimSpace(session.ID), 200)
	clean.Source = cleanText(strings.TrimSpace(session.Source), 80)
	clean.File = ""
	clean.Title = cleanText(session.Title, 90)
	// Prompts and paths are not prose lists: preserve internal whitespace so a
	// path such as `C:\Program Files\...` survives a round trip.
	clean.Asked = cleanValues(session.Asked, 4, 220)
	clean.Did = cleanText(session.Did, 600)
	clean.Files = cleanValues(session.Files, 50, 300)
	clean.Changed = cleanValues(session.Changed, 50, 300)
	clean.Read = cleanValues(session.Read, 50, 300)
	if clean.ChangedMore < 0 {
		clean.ChangedMore = 0
	}
	if clean.ReadMore < 0 {
		clean.ReadMore = 0
	}
	clean.Model = cleanText(session.Model, 100)
	clean.Execution = cleanText(session.Execution, 40)
	clean.Commit = cleanText(session.Commit, 40)
	clean.CommitSubject = cleanText(session.CommitSubject, 200)
	clean.Records = max(clean.Records, 0)
	return clean
}

func cleanList(values []string, maxItems, maxChars int) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = cleanText(strings.Join(strings.Fields(value), " "), maxChars)
		if value == "" {
			continue
		}
		out = append(out, value)
		if len(out) == maxItems {
			break
		}
	}
	return out
}

func cleanValues(values []string, maxItems, maxChars int) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = cleanText(strings.TrimSpace(value), maxChars)
		if value == "" {
			continue
		}
		out = append(out, value)
		if len(out) == maxItems {
			break
		}
	}
	return out
}

func cleanText(text string, maxChars int) string {
	text = transcripts.Redact(text)
	if maxChars <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}
	return strings.TrimSpace(string(runes[:maxChars-1])) + "…"
}
