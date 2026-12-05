package transcripts

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// aiderSource reads Aider's in-project history. Aider does not keep a global
// store with a project field, but it writes .aider.chat.history.md in the
// project it ran in, which is exactly the ownership Lore needs.
type aiderSource struct{}

func (aiderSource) Name() string { return "aider" }

func (aiderSource) Collect(c *collector) {
	path := filepath.Join(c.root, ".aider.chat.history.md")
	if _, err := os.Stat(path); err != nil {
		// Aider is optional; a missing history is not an error.
		return
	}
	c.visit(path, "aider", c.parseAider)
}

// parseAider reads Aider's Markdown history. User turns are `#### ...` lines
// and the assistant's reply is the text that follows. Aider also writes token
// and cost lines beginning with `>`; those are run metadata, not requests, and
// are ignored.
func (c *collector) parseAider(path, source string) (Session, bool) {
	f, err := os.Open(path)
	if err != nil {
		c.storeError(source, path, err)
		return Session{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		c.storeError(source, path, err)
		return Session{}, false
	}
	session := Session{Source: source, File: path, ID: "aider-history"}
	session.Started = info.ModTime()
	session.Ended = info.ModTime()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	inAssistant := false
	var reply strings.Builder
	flush := func() {
		text := clean(reply.String())
		if text != "" && !ignorable(text) {
			session.Did = clip(text, didLimit)
			session.Records++
		}
		reply.Reset()
	}
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#### ") {
			flush()
			prompt := clean(strings.TrimSpace(strings.TrimPrefix(trimmed, "#### ")))
			if prompt != "" && !ignorable(prompt) {
				addAsked(&session, prompt)
				session.Records++
			}
			inAssistant = true
			continue
		}
		if !inAssistant {
			continue
		}
		if strings.HasPrefix(trimmed, "> ") || strings.HasPrefix(trimmed, "# aider chat started") {
			continue
		}
		if trimmed == "" && reply.Len() == 0 {
			continue
		}
		reply.WriteString(line)
		reply.WriteString("\n")
	}
	flush()
	if err := scanner.Err(); err != nil {
		c.issue(fmt.Sprintf("%s transcript %s: %v", source, path, err))
		return Session{}, false
	}
	if session.Records == 0 {
		return Session{}, false
	}
	c.coverMatched(source)
	if session.Title == "" {
		session.Title = "Untitled session"
	}
	return session, true
}
