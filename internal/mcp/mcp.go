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
	"lore/internal/brief"
	"lore/internal/engine"
	"lore/internal/render"
	"lore/internal/state"
	"lore/internal/version"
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
			"serverInfo":      map[string]any{"name": "lore", "version": version.Version},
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
	list := func(description string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": description}
	}
	return []tool{
		{
			Name:        "lore_context",
			Description: "Read the project's Lore memory. Call once at the start of a session, before planning. The latest agent handoff and decisions come first; mode=recent returns only the resuming view. maxBytes keeps the result inside a context budget.",
			InputSchema: schema(map[string]any{
				"query":    map[string]any{"type": "string", "description": "Optional topic to rank matching sessions and notes"},
				"mode":     map[string]any{"type": "string", "enum": []string{"full", "recent"}, "description": "full (default) or recent for an in-flight handoff"},
				"maxBytes": map[string]any{"type": "integer", "description": "Optional context ceiling in bytes (default 24000, minimum 4000)"},
			}),
		},
		{
			Name:        "lore_handoff",
			Description: "Record where this session stopped: a short summary, what is next, what to avoid, and open questions. Use it when you stop before the work is finished; the next agent sees it first.",
			InputSchema: schema(map[string]any{
				"summary": map[string]any{"type": "string", "description": "What was done, in one or two sentences"},
				"next":    list("Concrete next steps"),
				"avoid":   list("Approaches that failed or should not be repeated"),
				"open":    list("Questions that still need a decision"),
				"author":  map[string]any{"type": "string", "description": "Optional agent or person name"},
				"source":  map[string]any{"type": "string", "description": "Optional provider, such as claude-code or codex"},
				"card":    map[string]any{"type": "string", "description": "Optional read-only https link to the board card this work advances"},
			}, "summary"),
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
			Description: "Search the ranked session history, notes and memory files. Supports source:, file: and after: filters. Session hits include their result and landed commit.",
			InputSchema: schema(map[string]any{
				"query": map[string]any{"type": "string", "description": "Terms, optionally in quotes, plus source:, file: or after:YYYY-MM"},
				"limit": map[string]any{"type": "integer", "description": "Maximum session hits (default 8)"},
			}, "query"),
		},
		{
			Name:        "lore_forget",
			Description: "Remove a note or forget a session digest. A forgotten session is tombstoned, so a later transcript change cannot bring it back. Identify the source as well as the session ID.",
			InputSchema: schema(map[string]any{
				"note":    map[string]any{"type": "string", "description": "Exact note text to remove"},
				"session": map[string]any{"type": "string", "description": "Session ID to forget"},
				"source":  map[string]any{"type": "string", "description": "Provider of the session, such as codex"},
			}),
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
	stringArg := func(key string) string {
		value, _ := params.Arguments[key].(string)
		return strings.TrimSpace(value)
	}
	switch params.Name {
	case "lore_context":
		mode := stringArg("mode")
		maxBytes := 0
		if value, ok := params.Arguments["maxBytes"].(float64); ok {
			maxBytes = int(value)
		}
		if mode == "recent" {
			return text(brief.Recent(root, maxBytes)), nil
		}
		return text(brief.Context(root, stringArg("query"), maxBytes)), nil
	case "lore_handoff":
		summary := stringArg("summary")
		if summary == "" {
			return nil, &rpcError{Code: -32602, Message: "summary is required"}
		}
		_, err := engine.Handoff(root, state.Handoff{
			Summary: summary,
			Next:    stringList(params.Arguments["next"]),
			Avoid:   stringList(params.Arguments["avoid"]),
			Open:    stringList(params.Arguments["open"]),
			Author:  stringArg("author"),
			Source:  stringArg("source"),
			Card:    stringArg("card"),
		}, time.Now())
		if err != nil {
			return text("Lore could not record the handoff: " + err.Error()), nil
		}
		return text("Handoff recorded. It is now the first thing the next agent reads."), nil
	case "lore_remember":
		note := stringArg("note")
		if note == "" {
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
		query := stringArg("query")
		if query == "" {
			return nil, &rpcError{Code: -32602, Message: "query is required"}
		}
		limit := 0
		if value, ok := params.Arguments["limit"].(float64); ok {
			limit = int(value)
		}
		return text(brief.Search(root, query, limit)), nil
	case "lore_forget":
		result, removed, err := engine.Forget(root, stringArg("source"), stringArg("session"), stringArg("note"), time.Now())
		if err != nil {
			return text("Lore could not forget that: " + err.Error()), nil
		}
		return text(fmt.Sprintf("Forgot %d record(s); %d sessions and %d notes remain.", removed, result.Sessions, result.Notes)), nil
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

func stringList(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
