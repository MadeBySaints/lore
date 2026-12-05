package transcripts

import (
	"encoding/json"
	"strings"
)

// contentBlocks reads a Claude message's content, which is either a list of
// blocks or a plain string.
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

// messageText reads a Freebuff CLI message body, which is a string or a list of
// content blocks.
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
