// Package mcp serves Lore's memory bank over MCP stdio, which is how Freebuff
// and other MCP-capable agents reach it.
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lore/internal/bank"
	"lore/internal/engine"
	"lore/internal/render"
	"lore/internal/state"
)

const protocolVersion = "2025-06-18"

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Serve runs the MCP server until stdin closes.
func Serve(root string, in io.Reader, out io.Writer) error {
	resolved, err := bank.Resolve(root)
	if err != nil {
		return err
	}
	root = resolved
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	writer := bufio.NewWriter(out)
	defer writer.Flush()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if len(req.ID) == 0 {
			continue // notification
		}
		result, rpcErr := handle(root, req)
		reply := response{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}
		if rpcErr != nil {
			reply.Result = nil
		}
		encoded, err := json.Marshal(reply)
		if err != nil {
			continue
		}
		writer.Write(encoded)
		writer.WriteByte('\n')
		writer.Flush()
	}
	return scanner.Err()
}

func handle(root string, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		exe, _ := os.Executable()
		return map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "lore", "version": "1.0.0"},
			"instructions":    render.Prompt(root, exe),
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": tools()}, nil
	case "tools/call":
		return call(root, req.Params)
	default:
		return nil, &rpcError{Code: -32601, Message: "unknown method " + req.Method}
	}
}

func tools() []tool {
	schema := func(props map[string]any, required ...string) map[string]any {
		out := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			out["required"] = required
		}
		return out
	}
	return []tool{
		{
			Name:        "lore_context",
			Description: "Read the project's Lore memory (wiki.md and index.md). Call once at the start of a session, before planning. Use mode=recent when resuming work: it returns only where the last sessions left off.",
			InputSchema: schema(map[string]any{
				"query": map[string]any{"type": "string", "description": "Optional topic to pull matching lines for"},
				"mode":  map[string]any{"type": "string", "enum": []string{"full", "recent"}, "description": "full (default) or recent for an in-flight handoff"},
			}),
		},
		{
			Name:        "lore_remember",
			Description: "Record a durable decision, fact or gotcha in wiki.md. Use one sentence.",
			InputSchema: schema(map[string]any{
				"note": map[string]any{"type": "string", "description": "The decision or fact to keep"},
			}, "note"),
		},
		{
			Name:        "lore_search",
			Description: "Search the memory bank and the full session history for a word or phrase and return matching lines.",
			InputSchema: schema(map[string]any{
				"query": map[string]any{"type": "string", "description": "Text to find"},
			}, "query"),
		},
		{
			Name:        "lore_sync",
			Description: "Read new saved sessions and refresh wiki.md, index.md and AGENTS.md now.",
			InputSchema: schema(map[string]any{}),
		},
	}
}

func call(root string, raw json.RawMessage) (any, *rpcError) {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid params"}
	}
	text := func(parts ...string) any {
		return map[string]any{"content": []map[string]any{{"type": "text", "text": strings.Join(parts, "\n")}}}
	}
	switch params.Name {
	case "lore_context":
		query, _ := params.Arguments["query"].(string)
		mode, _ := params.Arguments["mode"].(string)
		if mode == "recent" {
			return text(recent(root)), nil
		}
		return text(context(root, query)), nil
	case "lore_remember":
		note, _ := params.Arguments["note"].(string)
		if strings.TrimSpace(note) == "" {
			return nil, &rpcError{Code: -32602, Message: "note is required"}
		}
		result, added, err := engine.Remember(root, note, time.Now())
		if err != nil {
			return text("Lore could not record that: " + err.Error()), nil
		}
		if !added {
			return text("That note is already in wiki.md."), nil
		}
		return text(fmt.Sprintf("Recorded in %s (%d sessions, %d notes).", filepath.Join(root, bank.WikiFile), result.Sessions, result.Notes)), nil
	case "lore_search":
		query, _ := params.Arguments["query"].(string)
		if strings.TrimSpace(query) == "" {
			return nil, &rpcError{Code: -32602, Message: "query is required"}
		}
		return text(search(root, query)), nil
	case "lore_sync":
		result, err := engine.Sync(root, time.Now())
		if err != nil {
			return text("Lore could not sync: " + err.Error()), nil
		}
		if result.Skipped {
			return text("Lore is already syncing this project; try again in a moment."), nil
		}
		return text(fmt.Sprintf("Synced %s: %d sessions, %d notes, %d files.", root, result.Sessions, result.Notes, result.Files)), nil
	default:
		return nil, &rpcError{Code: -32602, Message: "unknown tool " + params.Name}
	}
}

func context(root, query string) string {
	var b strings.Builder
	b.WriteString(render.Prompt(root))
	b.WriteString("\n\n--- wiki.md ---\n")
	b.WriteString(trimmed(filepath.Join(root, bank.WikiFile), 14000))
	b.WriteString("\n\n--- index.md ---\n")
	b.WriteString(trimmed(filepath.Join(root, bank.IndexFile), 8000))
	if strings.TrimSpace(query) != "" {
		b.WriteString("\n\n--- matches for " + query + " ---\n")
		b.WriteString(search(root, query))
	}
	return b.String()
}

func trimmed(path string, limit int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "(missing)"
	}
	text := string(raw)
	if len(text) > limit {
		text = text[:limit] + "\n… (truncated; read the file for the rest)"
	}
	return text
}

// search reads the memory files, the local journal and the stored notes, so a
// digest that wiki.md stopped rendering (or a note past its cap) stays findable.
func search(root, query string) string {
	var hits []string
	needle := strings.ToLower(query)
	add := func(label, text string) bool {
		for i, line := range strings.Split(text, "\n") {
			if !strings.Contains(strings.ToLower(line), needle) {
				continue
			}
			hits = append(hits, fmt.Sprintf("%s:%d: %s", label, i+1, strings.TrimSpace(line)))
			if len(hits) == 40 {
				return true
			}
		}
		return false
	}
	for _, name := range bank.Files {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		if add(name, string(raw)) {
			return strings.Join(hits, "\n")
		}
	}
	journal, journalErr := os.ReadFile(bank.JournalPath(root))
	if journalErr == nil && add(bank.JournalRel, string(journal)) {
		return strings.Join(hits, "\n")
	}
	if st, err := state.Load(root); err == nil {
		for i := len(st.Notes) - 1; i >= 0 && len(hits) < 40; i-- {
			if strings.Contains(strings.ToLower(st.Notes[i].Text), needle) {
				hits = append(hits, fmt.Sprintf("note %s: %s", st.Notes[i].At.Format("2 Jan 2006"), st.Notes[i].Text))
			}
		}
		// A project synced before the journal existed still has its digests.
		if journalErr != nil {
			for _, session := range st.SearchSessions(query, 10) {
				if len(hits) == 40 {
					break
				}
				when := session.Ended
				if when.IsZero() {
					when = session.Started
				}
				label := "unknown date"
				if !when.IsZero() {
					label = when.Format("2 Jan 2006 15:04")
				}
				title := session.Title
				if title == "" {
					title = "Untitled session"
				}
				line := fmt.Sprintf("session %s · %s · %s", label, session.Source, title)
				if session.Did != "" {
					line += " — " + clipRunes(session.Did, 160)
				}
				hits = append(hits, line)
			}
		}
	}
	if len(hits) == 0 {
		return "No matches in the memory files, the journal or the stored notes."
	}
	return strings.Join(hits, "\n")
}

// recent is the resuming-a-session view: where the last chats left off, not the
// whole memory bank. It deliberately says what Lore cannot know (whether the
// work finished) instead of implying a session is complete.
func recent(root string) string {
	st, err := state.Load(root)
	if err != nil {
		return "Lore could not read its state: " + err.Error()
	}
	var b strings.Builder
	b.WriteString("Where the last sessions left off in " + root + ":\n")
	if len(st.Sessions) == 0 {
		b.WriteString("- No captured sessions yet.\n")
	}
	limit := 3
	if len(st.Sessions) < limit {
		limit = len(st.Sessions)
	}
	for _, session := range st.Sessions[:limit] {
		when := session.Ended
		if when.IsZero() {
			when = session.Started
		}
		label := "unknown date"
		if !when.IsZero() {
			label = when.Format("2 Jan 2006 15:04")
		}
		title := session.Title
		if title == "" {
			title = "Untitled session"
		}
		fmt.Fprintf(&b, "\n- %s · %s · %s\n", label, session.Source, title)
		if len(session.Asked) > 0 {
			fmt.Fprintf(&b, "  Last request: %s\n", session.Asked[len(session.Asked)-1])
		}
		if session.Did != "" {
			fmt.Fprintf(&b, "  Result: %s\n", clipRunes(session.Did, 300))
		}
		if len(session.Changed) > 0 {
			fmt.Fprintf(&b, "  Changed: %s%s\n", strings.Join(session.Changed, ", "), moreFiles(session.ChangedMore))
		}
		if len(session.Read) > 0 {
			fmt.Fprintf(&b, "  Read: %s%s\n", strings.Join(session.Read, ", "), moreFiles(session.ReadMore))
		}
		if len(session.Changed) == 0 && len(session.Read) == 0 && len(session.Files) > 0 {
			fmt.Fprintf(&b, "  Touched: %s\n", strings.Join(session.Files, ", "))
		}
		if session.Commit != "" {
			fmt.Fprintf(&b, "  Landed in: %s\n", session.Commit)
		}
	}
	if len(st.Diagnostics.Issues) > 0 {
		b.WriteString("\nCould not read:\n")
		for _, issue := range st.Diagnostics.Issues {
			b.WriteString("- " + issue + "\n")
		}
	}
	if st.Diagnostics.CloudOnly > 0 {
		fmt.Fprintf(&b, "\n%d chat(s) ran in Freebuff Cloud and have no local transcript.\n", st.Diagnostics.CloudOnly)
	}
	if len(st.Notes) > 0 {
		b.WriteString("\nRecent decisions:\n")
		start := len(st.Notes) - 5
		if start < 0 {
			start = 0
		}
		for i := len(st.Notes) - 1; i >= start; i-- {
			fmt.Fprintf(&b, "- %s — %s\n", st.Notes[i].At.Format("2 Jan 2006"), st.Notes[i].Text)
		}
	}
	b.WriteString("\nLore records what was asked and which files were touched, not whether the work finished. Check those files before continuing.\n")
	return b.String()
}

func moreFiles(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf(" (+%d more)", n)
}

func clipRunes(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
