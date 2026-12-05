package transcripts

import (
	"os"
	"path/filepath"
	"strings"
)

// source is one provider's transcript store. Each implementation lives in its
// own file behind this seam, so adding an agent does not touch the others.
type source interface {
	Name() string
	Collect(*collector)
}

// allSources is also the order `lore status` reports coverage in.
var allSources = []source{claudeSource{}, codexSource{}, freebuffSource{}, desktopSource{}}

// stampVersion namespaces the cached stamps. Bumping it makes every transcript
// be read once more, which is how existing projects pick up a change to the
// digest rules (redaction, the rolling asked slot, Cloud diagnostics, the
// changed/read split, worktree ownership). Old keys fall out of the state
// because Sync replaces the map with what it visited.
const stampVersion = "d3:"

type collector struct {
	root  string
	known map[string]Stamp
	seen  map[string]Stamp
	out   []Session
	diag  Diagnostics

	// cover counts transcripts by ownership; worktrees are looked up only when
	// a working directory falls outside the project folder.
	cover           map[string]*Coverage
	coverOrder      []string
	worktrees       []string
	worktreesLoaded bool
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
	c := &collector{root: filepath.Clean(root), known: known, seen: map[string]Stamp{}}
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
	if err != nil || info.IsDir() {
		return
	}
	stamp := Stamp{Size: info.Size(), Mod: info.ModTime().UnixNano()}
	key := stampVersion + path
	c.seen[key] = stamp
	if prev, ok := c.known[key]; ok && prev == stamp {
		return
	}
	c.coverSeen(source)
	if session, ok := parse(path, source); ok && session.ID != "" {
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

// jsonlFiles lists the .jsonl files directly inside dir.
func jsonlFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		files = append(files, filepath.Join(dir, entry.Name()))
	}
	return files
}
