package transcripts

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// claudeSource reads Claude Code's JSONL transcripts. Each record carries the
// session's working directory, so ownership is decided at the first record.
type claudeSource struct{}

func (claudeSource) Name() string { return "claude-code" }

func (claudeSource) Collect(c *collector) {
	root := claudeRoot()
	dirs := c.readDir("Claude Code", root)
	var files []string
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		dirPath := filepath.Join(root, dir.Name())
		entries := c.readDir("Claude Code", dirPath)
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
				continue
			}
			files = append(files, filepath.Join(dirPath, entry.Name()))
		}
		if len(files) > 1500 {
			break
		}
	}
	for _, path := range countFiles(files, 1500) {
		c.visit(path, "claude-code", c.parseClaude)
	}
}

func claudeRoot() string {
	if dir := os.Getenv("LORE_CLAUDE_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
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
		c.storeError(source, path, err)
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
	if err := scanner.Err(); err != nil {
		c.storeError(source, path, err)
		return Session{}, false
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
