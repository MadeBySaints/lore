package transcripts

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// freebuffSource reads Freebuff CLI chats. They are stored under the project's
// folder name, so reaching a chat already establishes that it belongs here.
type freebuffSource struct{}

func (freebuffSource) Name() string { return "freebuff" }

func (freebuffSource) Collect(c *collector) {
	base := freebuffRoot()
	dirs := c.readDir("Freebuff CLI", base)
	project := filepath.Base(c.root)
	for _, dir := range dirs {
		if !dir.IsDir() || !strings.EqualFold(dir.Name(), project) {
			continue
		}
		chatsDir := filepath.Join(base, dir.Name(), "chats")
		chats := c.readDir("Freebuff CLI", chatsDir)
		for _, chat := range chats {
			if !chat.IsDir() {
				continue
			}
			path := filepath.Join(base, dir.Name(), "chats", chat.Name(), "chat-messages.json")
			c.visit(path, "freebuff", c.parseFreebuff)
		}
	}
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

func (c *collector) parseFreebuff(path, source string) (Session, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		c.storeError(source, path, err)
		return Session{}, false
	}
	var messages []map[string]any
	if json.Unmarshal(raw, &messages) != nil {
		var wrapper struct {
			Messages []map[string]any `json:"messages"`
		}
		if json.Unmarshal(raw, &wrapper) != nil {
			c.storeError(source, path, errors.New("invalid chat JSON"))
			return Session{}, false
		}
		messages = wrapper.Messages
	}
	if len(messages) == 0 {
		return Session{}, false
	}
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
