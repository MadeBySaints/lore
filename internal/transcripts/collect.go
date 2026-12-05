package transcripts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// source is one provider's transcript store. Each implementation lives in its
// own file behind this seam, so adding an agent does not touch the others.
type source interface {
	Name() string
	Collect(*collector)
}

// allSources is also the order `lore status` reports coverage in.
var allSources = []source{claudeSource{}, codexSource{}, freebuffSource{}, desktopSource{}, aiderSource{}, geminiSource{}}

// StampVersion namespaces the cached stamps and the coverage census. Bumping it
// makes every transcript be read once more, which is how existing projects pick
// up a change to the digest rules (redaction, command wrappers, the rolling
// asked slot, Cloud diagnostics, the changed/read split, worktree ownership).
// Old keys fall out of the state because Sync replaces the map with what it
// visited, and the coverage totals restart instead of double-counting the
// full re-read.
const StampVersion = "d5:"

type collector struct {
	root      string
	matchRoot string
	known     map[string]Stamp
	seen      map[string]Stamp
	failed    map[string]struct{}
	out       []Session
	diag      Diagnostics

	// cover counts transcripts by ownership; worktrees are looked up only when
	// a working directory falls outside the project folder.
	cover           map[string]*Coverage
	coverOrder      []string
	worktrees       []string
	worktreesLoaded bool
}

// storeError records a store that could not be read. A missing store is normal
// (the agent may not be installed), so only a real read failure is an issue.
func (c *collector) storeError(source, path string, err error) {
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return
	}
	c.fail(path)
	c.issue(fmt.Sprintf("%s store %s: %v", source, path, err))
}

// fail marks a transcript whose content could not be read. Its stamp is not
// kept, so the next sync retries it and the diagnostic stays visible.
func (c *collector) fail(path string) {
	if c.failed == nil {
		c.failed = map[string]struct{}{}
	}
	c.failed[path] = struct{}{}
}

// readDir lists a store directory. It stats first because on Windows reading a
// path that is a file can look like a missing directory, which would turn a
// broken store back into a silent empty one.
func (c *collector) readDir(source, path string) []os.DirEntry {
	info, err := os.Stat(path)
	if err != nil {
		c.storeError(source, path, err)
		return nil
	}
	if !info.IsDir() {
		c.issue(fmt.Sprintf("%s store %s is not a directory", source, path))
		return nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		c.storeError(source, path, err)
		return nil
	}
	return entries
}

// issue records one unreadable store, keeping the list short and deduplicated
// because it is rendered in the dashboard and in status output.
func (c *collector) issue(text string) {
	for _, existing := range c.diag.Issues {
		if existing == text {
			return
		}
	}
	if len(c.diag.Issues) < 5 {
		c.diag.Issues = append(c.diag.Issues, text)
	}
}

// Collect parses transcripts that changed since the last run. Files whose
// size and modification time match a known stamp are skipped; their digests
// are already in the state.
func Collect(root string, known map[string]Stamp) ([]Session, map[string]Stamp, Diagnostics) {
	c := &collector{root: filepath.Clean(root), matchRoot: canonicalPath(root), known: known, seen: map[string]Stamp{}, failed: map[string]struct{}{}}
	if c.known == nil {
		c.known = map[string]Stamp{}
	}
	for _, src := range allSources {
		src.Collect(c)
	}
	c.diag.Coverage = c.coverage()
	return c.out, c.seen, c.diag
}

// coverFor returns a source's counter, creating it in first-seen order so status
// output stays stable between syncs.
func (c *collector) coverFor(source string) *Coverage {
	if c.cover == nil {
		c.cover = map[string]*Coverage{}
	}
	if cov, ok := c.cover[source]; ok {
		return cov
	}
	cov := &Coverage{Source: source}
	c.cover[source] = cov
	c.coverOrder = append(c.coverOrder, source)
	return cov
}

func (c *collector) coverSeen(source string) { c.coverFor(source).Seen++ }

// coverMatched records a transcript that belongs to this project. It is called
// once per transcript, when ownership is decided.
func (c *collector) coverMatched(source string) { c.coverFor(source).Matched++ }

// coverOther records a transcript that belongs to a different folder, which is
// what makes a skipped transcript visible instead of silent.
func (c *collector) coverOther(source string) { c.coverFor(source).Other++ }

func (c *collector) coverage() []Coverage {
	var out []Coverage
	for _, source := range c.coverOrder {
		out = append(out, *c.cover[source])
	}
	return out
}

func (c *collector) visit(path, source string, parse func(string, string) (Session, bool)) {
	info, err := os.Stat(path)
	if err != nil {
		c.storeError(source, path, err)
		return
	}
	if info.IsDir() {
		c.issue(fmt.Sprintf("%s transcript %s is not a file", source, path))
		return
	}
	stamp := Stamp{Size: info.Size(), Mod: info.ModTime().UnixNano()}
	key := StampVersion + path
	c.seen[key] = stamp
	if prev, ok := c.known[key]; ok && prev == stamp {
		return
	}
	session, ok := parse(path, source)
	if _, failed := c.failed[path]; failed {
		delete(c.seen, key)
		return
	}
	c.coverSeen(source)
	if ok && session.ID != "" {
		c.coverMatched(source)
		c.out = append(c.out, session)
	}
}

// countFiles stops a runaway transcript directory from making a sync walk
// forever. It is shared by the JSONL sources.
func countFiles(paths []string, limit int) []string {
	if len(paths) > limit {
		return paths[:limit]
	}
	return paths
}
