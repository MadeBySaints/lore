package transcripts

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// geminiSource reads Gemini CLI's project-scoped sessions. The store has
// changed from one JSON object per session to JSONL, so the parser accepts
// both. A project is identified by .project_root or ~/.gemini/projects.json,
// never by a folder name guess.
type geminiSource struct{}

func (geminiSource) Name() string { return "gemini" }

func geminiRoot() string {
	if dir := os.Getenv("LORE_GEMINI_DIR"); dir != "" {
		return dir
	}
	if dir := os.Getenv("GEMINI_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini")
}

func (geminiSource) Collect(c *collector) {
	root := geminiRoot()
	tmp := filepath.Join(root, "tmp")
	projects := geminiProjects(filepath.Join(root, "projects.json"))
	dirs := c.readDir("Gemini", tmp)
	if dirs == nil {
		return
	}
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		projectDir := filepath.Join(tmp, dir.Name())
		if !geminiOwns(c, projectDir, dir.Name(), projects) {
			continue
		}
		chats := filepath.Join(projectDir, "chats")
		var files []string
		walkErr := filepath.WalkDir(chats, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				c.storeError("Gemini", path, err)
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			if strings.HasSuffix(entry.Name(), ".json") || strings.HasSuffix(entry.Name(), ".jsonl") {
				files = append(files, path)
				if len(files) >= 1500 {
					return filepath.SkipAll
				}
			}
			return nil
		})
		if walkErr != nil {
			c.storeError("Gemini", chats, walkErr)
		}
		sort.Strings(files)
		for _, path := range files {
			c.visit(path, "gemini", c.parseGemini)
		}
	}
}

func geminiProjects(path string) map[string]string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var config struct {
		Projects map[string]string `json:"projects"`
	}
	if json.Unmarshal(raw, &config) != nil {
		return nil
	}
	return config.Projects
}

func geminiOwns(c *collector, projectDir, slug string, projects map[string]string) bool {
	if raw, err := os.ReadFile(filepath.Join(projectDir, ".project_root")); err == nil {
		if path := strings.TrimSpace(string(raw)); path != "" {
			return c.owns(path)
		}
	}
	for path, projectSlug := range projects {
		if projectSlug == slug {
			return c.owns(path)
		}
	}
	return false
}

type geminiMessage struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Content   json.RawMessage `json:"content"`
	Model     string          `json:"model"`
	ToolCalls []struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCalls"`
}

type geminiDocument struct {
	SessionID   string          `json:"sessionId"`
	ProjectHash string          `json:"projectHash"`
	StartTime   string          `json:"startTime"`
	LastUpdated string          `json:"lastUpdated"`
	Type        string          `json:"type"`
	Timestamp   string          `json:"timestamp"`
	Content     json.RawMessage `json:"content"`
	Model       string          `json:"model"`
	Messages    []geminiMessage `json:"messages"`
}

func (c *collector) parseGemini(path, source string) (Session, bool) {
	f, err := os.Open(path)
	if err != nil {
		c.storeError(source, path, err)
		return Session{}, false
	}
	defer f.Close()
	session := Session{Source: source, File: path}
	decoder := json.NewDecoder(bufio.NewReader(f))
	for {
		var doc geminiDocument
		if err := decoder.Decode(&doc); err != nil {
			if err != io.EOF {
				c.issue(fmt.Sprintf("%s transcript %s: %v", source, path, err))
			}
			break
		}
		if doc.SessionID != "" {
			session.ID = doc.SessionID
		}
		if at := parseTime(doc.StartTime); !at.IsZero() && (session.Started.IsZero() || at.Before(session.Started)) {
			session.Started = at
		}
		if at := parseTime(doc.LastUpdated); !at.IsZero() && at.After(session.Ended) {
			session.Ended = at
		}
		for _, message := range doc.Messages {
			c.addGeminiMessage(&session, message)
		}
		if doc.Type != "" {
			c.addGeminiMessage(&session, geminiMessage{
				ID: doc.SessionID, Type: doc.Type, Timestamp: doc.Timestamp,
				Content: doc.Content, Model: doc.Model,
			})
		}
	}
	if session.ID == "" {
		session.ID = strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".jsonl"), ".json")
	}
	if session.Records == 0 {
		return Session{}, false
	}
	c.coverMatched(source)
	if session.Title == "" {
		session.Title = "Untitled session"
	}
	if session.Ended.IsZero() {
		session.Ended = session.Started
	}
	return session, true
}

func (c *collector) addGeminiMessage(session *Session, message geminiMessage) {
	at := parseTime(message.Timestamp)
	if !at.IsZero() {
		if session.Started.IsZero() || at.Before(session.Started) {
			session.Started = at
		}
		if at.After(session.Ended) {
			session.Ended = at
		}
	}
	if message.Model != "" {
		session.Model = message.Model
	}
	kind := strings.ToLower(message.Type)
	switch kind {
	case "user":
		text := clean(geminiText(message.Content))
		if text != "" && !ignorable(text) {
			addAsked(session, text)
			session.Records++
		}
	case "gemini", "assistant", "model":
		text := clean(geminiText(message.Content))
		if text != "" && !ignorable(text) {
			session.Did = clip(text, didLimit)
			session.Records++
		}
		for _, call := range message.ToolCalls {
			writes := writeTool(call.Name) || strings.Contains(strings.ToLower(call.Name), "edit")
			for _, file := range geminiFiles(call.Args) {
				if writes {
					addChanged(session, c.root, file)
				} else {
					addRead(session, c.root, file)
				}
			}
		}
	}
}

func geminiText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, part := range parts {
			b.WriteString(part.Text)
			b.WriteString("\n")
		}
		return b.String()
	}
	var object struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &object) == nil {
		return object.Text
	}
	return ""
}

func geminiFiles(args map[string]any) []string {
	var files []string
	for _, key := range []string{"file_path", "filePath", "path", "absolute_path"} {
		if value, ok := args[key].(string); ok && value != "" {
			files = append(files, value)
		}
	}
	return files
}
