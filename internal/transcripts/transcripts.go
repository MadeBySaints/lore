// Package transcripts reads saved coding-agent conversations into short,
// citable session digests for the memory bank.
//
// Each provider is a source in collect.go: Claude Code JSONL, Codex rollouts,
// Freebuff CLI chats and the Freebuff Desktop SQLite store. Desktop chats that
// ran in Cloud keep a thread row but no messages locally, so they are counted
// rather than read.
package transcripts

import (
	"fmt"
	"strings"
	"time"
)

// Stamp identifies a transcript version.
type Stamp struct {
	Size int64 `json:"size"`
	Mod  int64 `json:"mod"`
}

// Session is one conversation's digest.
type Session struct {
	ID      string    `json:"id"`
	Source  string    `json:"source"`
	File    string    `json:"file"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
	Title   string    `json:"title"`
	Asked   []string  `json:"asked,omitempty"`
	Did     string    `json:"did,omitempty"`
	// Files is the union of Changed and Read, kept for search and commit
	// matching. Changed are files an edit tool wrote; Read are files a digest
	// only inspected. Digests recorded before the split fill only Files.
	Files   []string `json:"files,omitempty"`
	Changed []string `json:"changed,omitempty"`
	Read    []string `json:"read,omitempty"`
	// ChangedMore and ReadMore count the distinct paths beyond the display
	// caps, so a session that touched thirty files does not look like it
	// touched twelve.
	ChangedMore int    `json:"changedMore,omitempty"`
	ReadMore    int    `json:"readMore,omitempty"`
	Model       string `json:"model,omitempty"`
	// Execution is the provider's own hint, such as "local" or "cloud".
	Execution string `json:"execution,omitempty"`
	// Commit is the short hash of the first commit after the session that
	// touched one of its files; CommitSubject is that commit's subject, so the
	// wiki can say what landed instead of only showing a hash.
	Commit        string `json:"commit,omitempty"`
	CommitSubject string `json:"commitSubject,omitempty"`
	Records       int    `json:"records"`

	// changedExtra and readExtra hold the distinct paths beyond maxPaths while a
	// digest is being built, so the counts survive a long session. They are not
	// persisted: the counts are.
	changedExtra map[string]struct{}
	readExtra    map[string]struct{}
}

// Empty reports whether a digest holds nothing worth showing: no request, no
// result and no files. A slash-command-only session can end up like this.
func (s Session) Empty() bool {
	return len(s.Asked) == 0 && s.Did == "" && len(s.Files) == 0
}

// MeaningfulSessions drops empty digests while preserving order. They stay in
// the state, because a digest is never deleted, but they are not memory.
func MeaningfulSessions(in []Session) []Session {
	out := make([]Session, 0, len(in))
	for _, session := range in {
		if !session.Empty() {
			out = append(out, session)
		}
	}
	return out
}

// Diagnostics describes what a collection could not turn into sessions, so an
// empty session list is never mistaken for a healthy one. Issues is rebuilt on
// every sync, so a store that becomes readable stops being reported.
type Diagnostics struct {
	CloudOnly int      `json:"cloudOnly,omitempty"`
	Issues    []string `json:"issues,omitempty"`
	// Conflicts are managed blocks a person edited outside Lore. They are
	// warnings with a preserved copy, not unreadable stores.
	Conflicts []string `json:"conflicts,omitempty"`
	// DesktopRead records whether the Desktop store was parsed this run. When it
	// was not, the engine keeps the last known Cloud count instead of resetting
	// it to zero.
	DesktopRead bool `json:"-"`
	// Coverage counts read events per source and how many of those reads belong
	// to this project, so a source that is being skipped is visible in `lore
	// status` instead of looking empty. A transcript is read when it is new or
	// changes, so this is a read count, not a count of distinct conversations;
	// a Desktop store that changes every sync can read the same threads again.
	// CoverageVersion is the stamp generation the census was built from; a
	// change resets the totals rather than counting the full re-read twice.
	CoverageVersion string     `json:"coverageVersion,omitempty"`
	Coverage        []Coverage `json:"coverage,omitempty"`
}

// Coverage is one source's transcript census.
type Coverage struct {
	Source  string `json:"source"`
	Seen    int    `json:"seen"`
	Matched int    `json:"matched"`
	Other   int    `json:"other,omitempty"`
}

// AddCoverage sums reads per source. A transcript is read when it is new or
// has changed, so the totals describe read activity, not distinct sessions. A
// source that read nothing keeps its previous numbers. Callers must label this
// as reads rather than imply it is a session count.
func AddCoverage(prev, fresh []Coverage) []Coverage {
	out := append([]Coverage{}, prev...)
	index := make(map[string]int, len(out))
	for i, cov := range out {
		index[cov.Source] = i
	}
	for _, cov := range fresh {
		if cov.Seen == 0 && cov.Matched == 0 && cov.Other == 0 {
			continue
		}
		if i, ok := index[cov.Source]; ok {
			out[i].Seen += cov.Seen
			out[i].Matched += cov.Matched
			out[i].Other += cov.Other
			continue
		}
		index[cov.Source] = len(out)
		out = append(out, cov)
	}
	return out
}

// didLimit is how much of the assistant's final text a digest keeps.
const didLimit = 600

// maxPaths caps each rendered file list. Extra paths are counted, not stored,
// so a digest reports "(+3 more)" instead of silently losing them.
const maxPaths = 12

// addAsked keeps the first three requests and then rolls the fourth slot, so a
// long chat shows what it set out to do and what it was asked last instead of
// four early prompts.
func addAsked(session *Session, text string) {
	if session.Title == "" {
		session.Title = clip(text, 90)
	}
	short := clip(text, 220)
	if len(session.Asked) < 4 {
		session.Asked = append(session.Asked, short)
		return
	}
	session.Asked[3] = short
}

// addChanged records a path an edit tool wrote.
func addChanged(session *Session, root, file string) {
	rel, ok := relPath(root, file)
	if !ok {
		return
	}
	if !contains(session.Changed, rel) {
		if len(session.Changed) >= maxPaths {
			session.changedExtra = addExtra(session.changedExtra, rel)
		} else {
			session.Changed = append(session.Changed, rel)
		}
	}
	// A file that was read and then changed is a change, not a read.
	session.Read = without(session.Read, rel)
	delete(session.readExtra, rel)
	session.ChangedMore = len(session.changedExtra)
	session.ReadMore = len(session.readExtra)
	session.noteFile(rel)
}

// addRead records a path a digest only inspected.
func addRead(session *Session, root, file string) {
	rel, ok := relPath(root, file)
	if !ok {
		return
	}
	if contains(session.Changed, rel) || contains(session.Read, rel) {
		return
	}
	if _, extra := session.readExtra[rel]; extra {
		return
	}
	if len(session.Read) >= maxPaths {
		session.readExtra = addExtra(session.readExtra, rel)
	} else {
		session.Read = append(session.Read, rel)
	}
	session.ReadMore = len(session.readExtra)
	session.noteFile(rel)
}

// noteFile keeps the union once, capped: search and commit matching do not need
// every path of a huge session.
func (s *Session) noteFile(rel string) {
	if contains(s.Files, rel) || len(s.Files) >= maxPaths {
		return
	}
	s.Files = append(s.Files, rel)
}

func contains(list []string, path string) bool {
	for _, item := range list {
		if item == path {
			return true
		}
	}
	return false
}

func without(list []string, path string) []string {
	var out []string
	for _, item := range list {
		if item != path {
			out = append(out, item)
		}
	}
	return out
}

func addExtra(set map[string]struct{}, path string) map[string]struct{} {
	if set == nil {
		set = map[string]struct{}{}
	}
	set[path] = struct{}{}
	return set
}

func clip(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return fmt.Sprintf("%s…", strings.TrimSpace(string(runes[:max-1])))
}
