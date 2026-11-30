// Package transcripts reads saved coding-agent conversations into short,
// citable session digests for the memory bank.
//
// Sources:
//   - Claude Code JSONL under ~/.claude/projects
//   - Codex rollouts under ~/.codex/sessions
//   - Freebuff CLI chats under ~/.config/manicode/projects
//   - Freebuff Desktop threads in .freebuff/desktop-v2.db (and the legacy
//     ~/.config/freebuff-desktop/projects/<slug>/desktop-v2.db)
//
// Desktop chats that ran in Cloud keep a thread row but no messages locally:
// their transcript is server-side, so only locally executed threads can be
// captured. Freebuff projects still get the AGENTS.md prompt and lore MCP tools.
package transcripts

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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
	// touched one of its files; empty when nothing matched or git is absent.
	Commit  string `json:"commit,omitempty"`
	Records int    `json:"records"`

	// changedExtra and readExtra hold the distinct paths beyond maxPaths while a
	// digest is being built, so the counts survive a long session. They are not
	// persisted: the counts are.
	changedExtra map[string]struct{}
	readExtra    map[string]struct{}
}

// Diagnostics describes what a collection could not turn into sessions, so an
// empty session list is never mistaken for a healthy one.
//
// Scanned counts the stores parsed this run; when it is zero the previous
// diagnostics still describe the last successful read.
type Diagnostics struct {
	CloudOnly int      `json:"cloudOnly,omitempty"`
	Issues    []string `json:"issues,omitempty"`
	Scanned   int      `json:"scanned,omitempty"`
	// Coverage counts the transcripts read per source and how many of them
	// belong to this project, so a source that is being skipped is visible in
	// `lore status` instead of looking empty.
	Coverage []Coverage `json:"coverage,omitempty"`
}

// Coverage is one source's transcript census.
type Coverage struct {
	Source  string `json:"source"`
	Seen    int    `json:"seen"`
	Matched int    `json:"matched"`
	Other   int    `json:"other,omitempty"`
}

// AddCoverage sums the transcripts read per source. A transcript is read when
// it is new or has changed, so the totals describe how much history sits in
// each source instead of dropping to the handful of files this sync touched. A
// source that read nothing keeps its previous numbers.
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
	c.claude()
	c.codex()
	c.freebuff()
	c.desktop()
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

func claudeRoot() string {
	if dir := os.Getenv("LORE_CLAUDE_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

func codexRoot() string {
	if dir := os.Getenv("LORE_CODEX_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "sessions")
}

func freebuffRoot() string {
	if dir := os.Getenv("LORE_FREEBUFF_DIR"); dir != "" {
		return dir
	}
	if dir := os.Getenv("FREEBUFF_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "projects")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "manicode", "projects")
}

func (c *collector) claude() {
	dirs, err := os.ReadDir(claudeRoot())
	if err != nil {
		return
	}
	count := 0
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(claudeRoot(), dir.Name()))
		if err != nil {
			continue
		}
		for _, file := range files {
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".jsonl") {
				continue
			}
			count++
			if count > 1500 {
				return
			}
			c.visit(filepath.Join(claudeRoot(), dir.Name(), file.Name()), "claude-code", c.parseClaude)
		}
	}
}

func (c *collector) codex() {
	count := 0
	filepath.WalkDir(codexRoot(), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		count++
		if count > 1500 {
			return filepath.SkipAll
		}
		c.visit(path, "codex", c.parseCodex)
		return nil
	})
}

func (c *collector) freebuff() {
	base := freebuffRoot()
	dirs, err := os.ReadDir(base)
	if err != nil {
		return
	}
	project := filepath.Base(c.root)
	for _, dir := range dirs {
		if !dir.IsDir() || !strings.EqualFold(dir.Name(), project) {
			continue
		}
		chats, err := os.ReadDir(filepath.Join(base, dir.Name(), "chats"))
		if err != nil {
			continue
		}
		for _, chat := range chats {
			if !chat.IsDir() {
				continue
			}
			path := filepath.Join(base, dir.Name(), "chats", chat.Name(), "chat-messages.json")
			c.visit(path, "freebuff", c.parseFreebuff)
		}
	}
}

type claudeLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Timestamp string `json:"timestamp"`
	CWD       string `json:"cwd"`
	IsMeta    bool   `json:"isMeta"`
	Message   *struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func (c *collector) parseClaude(path, source string) (Session, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Session{}, false
	}
	defer f.Close()
	session := Session{Source: source, File: path}
	matched := false
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var line claudeLine
		if json.Unmarshal(scanner.Bytes(), &line) != nil {
			continue
		}
		// A transcript's working directory decides ownership once: the project
		// folder, a folder below it, or a worktree. Deciding at the first
		// record also stops Lore reading another project's chat further.
		if line.CWD != "" && !matched {
			if !c.owns(line.CWD) {
				c.coverOther(source)
				return Session{}, false
			}
			matched = true
			c.coverMatched(source)
		}
		if !matched || line.Message == nil {
			continue
		}
		if session.ID == "" {
			session.ID = line.SessionID
		}
		at := parseTime(line.Timestamp)
		if !at.IsZero() {
			if session.Started.IsZero() || at.Before(session.Started) {
				session.Started = at
			}
			if at.After(session.Ended) {
				session.Ended = at
			}
		}
		blocks := contentBlocks(line.Message.Content)
		text := clean(contentText(blocks))
		session.Records++
		switch line.Message.Role {
		case "user":
			if !line.IsMeta && text != "" && !ignorable(text) {
				addAsked(&session, text)
			}
		case "assistant":
			writes, reads := blockFiles(blocks)
			for _, file := range writes {
				addChanged(&session, c.root, file)
			}
			for _, file := range reads {
				addRead(&session, c.root, file)
			}
			if text != "" && !ignorable(text) {
				session.Did = clip(text, didLimit)
			}
		}
	}
	if session.ID == "" {
		session.ID = strings.TrimSuffix(filepath.Base(path), ".jsonl")
	}
	if !matched || session.Records == 0 {
		return Session{}, false
	}
	if session.Title == "" {
		session.Title = "Untitled session"
	}
	if session.Ended.IsZero() {
		session.Ended = session.Started
	}
	return session, true
}

type codexLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Payload   struct {
		ID        string `json:"id"`
		CWD       string `json:"cwd"`
		Timestamp string `json:"timestamp"`
		Type      string `json:"type"`
		Role      string `json:"role"`
		Message   string `json:"message"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
		Content   []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"payload"`
}

func (c *collector) parseCodex(path, source string) (Session, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Session{}, false
	}
	defer f.Close()
	session := Session{Source: source, File: path}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var line codexLine
		if json.Unmarshal(scanner.Bytes(), &line) != nil {
			continue
		}
		if line.Type == "session_meta" {
			if !c.owns(line.Payload.CWD) {
				c.coverOther(source)
				return Session{}, false
			}
			c.coverMatched(source)
			session.ID = line.Payload.ID
			at := parseTime(line.Payload.Timestamp)
			if !at.IsZero() {
				session.Started = at
				session.Ended = at
			}
			continue
		}
		if session.ID == "" {
			continue
		}
		at := parseTime(line.Timestamp)
		if !at.IsZero() && at.After(session.Ended) {
			session.Ended = at
		}
		switch line.Type {
		case "response_item":
			switch line.Payload.Type {
			case "message":
				var parts []string
				for _, block := range line.Payload.Content {
					parts = append(parts, block.Text)
				}
				text := clean(strings.Join(parts, " "))
				session.Records++
				if line.Payload.Role == "user" {
					if text != "" && !ignorable(text) {
						addAsked(&session, text)
					}
				} else if line.Payload.Role == "assistant" && text != "" && !ignorable(text) {
					session.Did = clip(text, didLimit)
				}
			case "function_call":
				// A patch always edits. Any other call is a read unless its tool
				// name says it writes, so a lookup is not credited as a change.
				edits := writeTool(line.Payload.Name) || strings.Contains(line.Payload.Arguments, `"patch"`)
				for _, file := range patchFiles(line.Payload.Arguments) {
					if edits {
						addChanged(&session, c.root, file)
					} else {
						addRead(&session, c.root, file)
					}
				}
			}
		case "event_msg":
			if line.Payload.Type == "agent_message" {
				text := clean(line.Payload.Message)
				if text != "" && !ignorable(text) {
					session.Did = clip(text, didLimit)
					session.Records++
				}
			}
		}
	}
	if session.ID == "" || session.Records == 0 {
		return Session{}, false
	}
	if session.Title == "" {
		session.Title = "Untitled session"
	}
	return session, true
}

func (c *collector) parseFreebuff(path, source string) (Session, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Session{}, false
	}
	var messages []map[string]any
	if json.Unmarshal(raw, &messages) != nil {
		var wrapper struct {
			Messages []map[string]any `json:"messages"`
		}
		if json.Unmarshal(raw, &wrapper) != nil {
			return Session{}, false
		}
		messages = wrapper.Messages
	}
	if len(messages) == 0 {
		return Session{}, false
	}
	// Freebuff stores chats under the project's folder name, so reaching a chat
	// already established that it belongs here.
	c.coverMatched(source)
	session := Session{ID: filepath.Base(filepath.Dir(path)), Source: source, File: path}
	if info, err := os.Stat(path); err == nil {
		session.Ended = info.ModTime()
		session.Started = info.ModTime()
	}
	for _, message := range messages {
		role, _ := message["role"].(string)
		if role != "user" && role != "assistant" {
			continue
		}
		text := clean(messageText(message["content"]))
		if text == "" || ignorable(text) {
			continue
		}
		session.Records++
		if role == "user" {
			addAsked(&session, text)
		} else {
			session.Did = clip(text, didLimit)
		}
	}
	if session.Records == 0 {
		return Session{}, false
	}
	if session.Title == "" {
		session.Title = "Untitled session"
	}
	return session, true
}

func messageText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			if block, ok := item.(map[string]any); ok {
				if text, ok := block["text"].(string); ok {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func contentBlocks(raw json.RawMessage) []map[string]any {
	var blocks []map[string]any
	if json.Unmarshal(raw, &blocks) == nil {
		return blocks
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []map[string]any{{"type": "text", "text": text}}
	}
	return nil
}

func contentText(blocks []map[string]any) string {
	var parts []string
	for _, block := range blocks {
		if block["type"] == "text" {
			if text, ok := block["text"].(string); ok {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, " ")
}

// blockFiles splits a message's tool calls into the paths it changed and the
// paths it only looked at.
func blockFiles(blocks []map[string]any) (writes, reads []string) {
	for _, block := range blocks {
		if block["type"] != "tool_use" {
			continue
		}
		input, ok := block["input"].(map[string]any)
		if !ok {
			continue
		}
		edits := writeTool(toolName(block))
		for _, key := range []string{"file_path", "notebook_path", "path"} {
			value, ok := input[key].(string)
			if !ok || value == "" {
				continue
			}
			if edits {
				writes = append(writes, value)
			} else {
				reads = append(reads, value)
			}
		}
	}
	return writes, reads
}

func patchFiles(arguments string) []string {
	var files []string
	var args map[string]any
	if json.Unmarshal([]byte(arguments), &args) == nil {
		for _, key := range []string{"file_path", "path"} {
			if value, ok := args[key].(string); ok && value != "" {
				files = append(files, value)
			}
		}
		if patch, ok := args["patch"].(string); ok {
			for _, line := range strings.Split(patch, "\n") {
				for _, prefix := range []string{"*** Update File: ", "*** Add File: ", "*** Delete File: "} {
					if strings.HasPrefix(line, prefix) {
						files = append(files, strings.TrimSpace(strings.TrimPrefix(line, prefix)))
					}
				}
			}
		}
	}
	return files
}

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

// maxPaths caps each rendered file list. Extra paths are counted, not stored,
// so a digest reports "(+3 more)" instead of silently losing them.
const maxPaths = 12

// addFile records a path in the union used for search and commit matching.
func addFile(session *Session, root, file string) {
	if rel, ok := relPath(root, file); ok {
		session.noteFile(rel)
	}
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

func clean(text string) string {
	for _, tag := range []string{"system-reminder", "local-command-caveat", "command-name", "command-message", "local-command-stdout", "environment_context", "user_instructions"} {
		text = stripTag(text, tag)
	}
	lines := strings.Split(text, "\n")
	var kept []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Caveat:") {
			continue
		}
		kept = append(kept, line)
	}
	return redact(strings.Join(strings.Fields(strings.Join(kept, " ")), " "))
}

// Redaction is applied to every digest that reaches wiki.md and index.md. Those
// files are committed and read by every agent, while the provider's transcript
// is not, so a credential pasted into a chat must not be copied into them.
var (
	secretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`sk-[A-Za-z0-9_-]{16,}`),
		regexp.MustCompile(`sk_(?:live|test)_[A-Za-z0-9]{10,}`),
		regexp.MustCompile(`(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`AIza[0-9A-Za-z_-]{30,}`),
		regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]{16,}`),
		regexp.MustCompile(`(?is)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`),
		regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|api[_-]?key|apikey|client[_-]?secret|access[_-]?key)\b\s*[:=]\s*("[^"]{6,}"|'[^']{6,}'|[^\s,;]{12,})`),
	}
	redacted = "[redacted]"
)

func redact(text string) string {
	for _, pattern := range secretPatterns {
		text = pattern.ReplaceAllString(text, redacted)
	}
	return text
}

func stripTag(text, tag string) string {
	for {
		start := strings.Index(text, "<"+tag+">")
		if start < 0 {
			return text
		}
		end := strings.Index(text[start:], "</"+tag+">")
		if end < 0 {
			return text[:start]
		}
		text = text[:start] + " " + text[start+end+len(tag)+3:]
	}
}

func ignorable(text string) bool {
	if text == "" {
		return true
	}
	if strings.Contains(text, "<!-- lore:start -->") {
		return true
	}
	lower := strings.ToLower(text)
	for _, prefix := range []string{
		"lore keeps this project's memory",
		"<user_instructions>",
		"<environment_context>",
		"# agents.md instructions",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func parseTime(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z"} {
		if at, err := time.Parse(layout, value); err == nil {
			return at
		}
	}
	return time.Time{}
}

func clip(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
