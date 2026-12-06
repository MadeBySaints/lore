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

// Skipped is the number of records that were already present or could not fit.
func (c Counts) Skipped() int {
	return c.NotesSkipped + c.HandoffsSkipped + c.SessionsSkipped
}

// New builds a redacted archive from a loaded state. The project is only a
// display name; no absolute path is written.
func New(project string, st *state.State, now time.Time) Archive {
	out := newArchive(project, now)
	if st == nil {
		return out
	}
	for _, note := range st.Notes {
		if clean := state.CleanNote(note); clean.Text != "" {
			out.Notes = append(out.Notes, clean)
		}
	}
	for _, h := range st.Handoffs {
		if clean := state.CleanHandoff(h); clean.Summary != "" {
			out.Handoffs = append(out.Handoffs, clean)
		}
	}
	appendSessions(&out, st.Sessions, st.ForgotSession)
	return out
}

// NewSessions builds an archive containing only the supplied session digests.
// It is used by a deliberate prune, which exports the records it is about to
// remove from state first.
func NewSessions(project string, sessions []transcripts.Session, now time.Time) Archive {
	out := newArchive(project, now)
	appendSessions(&out, sessions, nil)
	return out
}

func newArchive(project string, now time.Time) Archive {
	return Archive{
		Format:     Format,
		Version:    Version,
		ExportedAt: now,
		Project:    cleanProject(project),
	}
}

// appendSessions redacts and adds non-empty digests. forgotten is optional;
// New uses it to leave a tombstoned session out, while a deliberate prune
// passes nil because it selected the sessions already.
func appendSessions(out *Archive, sessions []transcripts.Session, forgotten func(source, id string) bool) {
	for _, session := range sessions {
		if session.Empty() || (forgotten != nil && forgotten(session.Source, session.ID)) {
			continue
		}
		out.Sessions = append(out.Sessions, transcripts.CleanSession(session))
	}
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
// handoffs are deduplicated; a target handoff history is never evicted; a
// matching session digest is augmented and never weakened. A target forget
// tombstone always wins. The caller owns the file lock and Save.
func Merge(st *state.State, in Archive, now time.Time) Counts {
	var counts Counts
	if st == nil {
		return counts
	}

	seenNotes := make(map[string]bool, len(st.Notes)+len(in.Notes))
	for _, note := range st.Notes {
		seenNotes[noteKey(note.Text)] = true
	}
	addedNotes := false
	for _, raw := range in.Notes {
		note := state.CleanNote(raw)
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
			addedNotes = true
			counts.NotesAdded++
		} else {
			counts.NotesSkipped++
		}
	}
	if addedNotes {
		// Notes are rendered newest first. Inserting an old archive note at the
		// end would make it look newer than target notes that came after it.
		sort.SliceStable(st.Notes, func(i, j int) bool {
			return st.Notes[i].At.Before(st.Notes[j].At)
		})
	}

	before := make(map[string]transcripts.Session, len(st.Sessions))
	for _, session := range st.Sessions {
		before[sessionKey(session)] = session
	}
	var fresh []transcripts.Session
	seenSessions := make(map[string]bool, len(in.Sessions))
	for _, raw := range in.Sessions {
		session := transcripts.CleanSession(raw)
		key := sessionKey(session)
		if key == "" || session.Empty() || seenSessions[key] {
			counts.SessionsSkipped++
			continue
		}
		seenSessions[key] = true
		if old, ok := before[key]; ok {
			// A shorter archive copy is a weaker transcript, even if it carries
			// more fields. Skip it rather than losing the target digest. An empty
			// target digest is the exception: there is no memory to lose, and its
			// high record count may only describe parsed records that had no
			// displayable content.
			if session.Records < old.Records && !old.Empty() {
				counts.SessionsSkipped++
				continue
			}
			// Equal record counts do not prove equal information. Keep every
			// non-empty target field and add only what the archive can supply.
			session = state.MergeSession(old, session)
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
		if state.SameSession(old, session) {
			counts.SessionsSkipped++
			continue
		}
		counts.SessionsMerged++
	}

	seenHandoffs := make(map[string]bool, len(st.Handoffs)+len(in.Handoffs))
	for _, h := range st.Handoffs {
		seenHandoffs[handoffKey(h)] = true
	}
	var candidates []state.Handoff
	for _, raw := range in.Handoffs {
		h := state.CleanHandoff(raw)
		if h.At.IsZero() {
			h.At = now
		}
		key := handoffKey(h)
		if h.Summary == "" || seenHandoffs[key] {
			counts.HandoffsSkipped++
			continue
		}
		seenHandoffs[key] = true
		candidates = append(candidates, h)
	}
	// The normal history cap must never evict a target handoff. Imported
	// records fill only free capacity, newest first; the rest are reported as
	// skipped. This keeps the import additive even when both sides are full.
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].At.After(candidates[j].At)
	})
	capacity := state.HandoffLimit - len(st.Handoffs)
	if capacity < 0 {
		capacity = 0
	}
	addedHandoffs := 0
	for _, h := range candidates {
		if capacity == 0 {
			counts.HandoffsSkipped++
			continue
		}
		if st.AddHandoff(h, now) {
			capacity--
			addedHandoffs++
			counts.HandoffsAdded++
		} else {
			counts.HandoffsSkipped++
		}
	}
	if addedHandoffs > 0 {
		// AddHandoff appends. Sort so an older archived handoff can never become
		// the latest briefing merely because it was imported after a newer one.
		sort.SliceStable(st.Handoffs, func(i, j int) bool {
			return st.Handoffs[i].At.Before(st.Handoffs[j].At)
		})
	}
	return counts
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

func cleanProject(project string) string {
	project = transcripts.Redact(strings.TrimSpace(project))
	if runes := []rune(project); len(runes) > 80 {
		project = strings.TrimSpace(string(runes[:79])) + "…"
	}
	return project
}
