# Integration documentation

- [Claude Code hook reference](https://code.claude.com/docs/en/hooks):
  `transcript_path`, `cwd`, `hook_event_name`, lifecycle events, and
  `additionalContext`. Command hooks use exec form (`command` plus `args`) to
  preserve native Windows paths and avoid shell quoting on every platform.
- [Codex project instructions](https://learn.chatgpt.com/docs/agent-configuration/agents-md):
  `AGENTS.md` is the entry route; existing overrides and higher-priority
  instructions still apply.
- [Model Context Protocol](https://modelcontextprotocol.io/specification):
  the stdio transport and tool schemas used by `lore mcp`.
- [SQLite WAL](https://sqlite.org/wal.html): why Freebuff Desktop's store is
  copied with `-wal` and `-shm` before it is queried read-only.

Saved transcript formats can change across CLI versions. Fixtures in
`internal/transcripts` cover Claude Code message records, Codex
session_meta/response_item JSONL, Freebuff CLI chat JSON and the Desktop
`threads`/`messages` schema. Unknown record types are skipped rather than
guessed at.
