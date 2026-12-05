package transcripts

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// codexSource reads Codex rollout JSONL. The session_meta record carries the
// working directory and the session id.
type codexSource struct{}

func (codexSource) Name() string { return "codex" }

func (codexSource) Collect(c *collector) {
	root := codexRoot()
	info, err := os.Stat(root)
	if err != nil {
		c.storeError("Codex", root, err)
		return
	}
	if !info.IsDir() {
		c.storeError("Codex", root, fmt.Errorf("not a directory"))
		return
	}
	var files []string
	walkErr := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			c.storeError("Codex", path, err)
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		files = append(files, path)
		if len(files) > 1500 {
			return filepath.SkipAll
		}
		return nil
	})
	if walkErr != nil {
		c.storeError("Codex", root, walkErr)
	}
	for _, path := range files {
		c.visit(path, "codex", c.parseCodex)
	}
}

func codexRoot() string {
	if dir := os.Getenv("LORE_CODEX_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "sessions")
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
		c.storeError(source, path, err)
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
	if err := scanner.Err(); err != nil {
		c.storeError(source, path, err)
		return Session{}, false
	}
	if session.ID == "" || session.Records == 0 {
		return Session{}, false
	}
	if session.Title == "" {
		session.Title = "Untitled session"
	}
	return session, true
}
