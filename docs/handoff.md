# Development handoff

## Lore 1.0 rebuild and briefing layer (December 5, 2026)

Lore has one job: keep three Markdown files current in the folder the user
selects, and tell each agent where they are at session start. The Go engine in
`cmd/lore` and `internal/` is the whole implementation; the Qt sources and their
tests were removed in this rebuild.

### Memory bank

`AGENTS.md` holds the user's instructions plus a managed `<!-- lore:start -->`
block with the session prompt (Freebuff and Codex read this file when a session
starts). The committed prompt is portable: it names the three files relatively
and points at `.lore/bin/lore` (`.lore/bin/lore.cmd` on Windows), while the
runtime hook/MCP prompt keeps the absolute executable. `wiki.md` holds the
newest agent handoff, `lore remember` notes, the last five outcome headlines and
a pointer to the journal; it is capped so the file every session reads stays
short. Digests live in `.lore/state.json`; `.lore/journal.md` is a gitignored
rendering that retention can cap, and `lore_search` reads state, falling back to
the journal only for projects that predate digests. `index.md` holds package purposes, commands, test
locations, git context, layout, recent files and recent sessions. Only text
between the markers is rewritten; missing files are created and a file without
markers gets the block appended.

### Render

`internal/render` owns every generated document. `templates/prompt.tmpl`,
`portable.tmpl`, `agent.tmpl`, `wiki.tmpl`, `index.tmpl` and `journal.tmpl` hold
the document structure and prose; Go builds the data (handoff, notes, outcome
headlines, package purposes, commands, tests, git context, digests) and formats
the list and digest lines, and `render.Bank` assembles the four documents.
`testdata/*.golden` locks the exact bytes,
including blank lines, because agents read these files and a stray heading
change should be a test failure rather than a surprise diff. Regenerate with
`go test ./internal/render -update`, then read the diff: anything that is not
intentional does not belong in the change.

### Engine

`Sync` takes `.lore/sync.lock`, reads changed transcripts, merges digests into
`.lore/state.json`, scans the project, renders, and rewrites the three blocks
plus the journal atomically. The watcher, Claude hooks, the MCP server and the
dashboard all sync, so the lock is what stops one of them overwriting a note
another just saved; a process that loses the race returns `Skipped` instead of
an error, and every caller must present that as "already syncing" rather than
as a successful zero. The lock file carries a random token and a heartbeat, so a
long first sync cannot be mistaken for a crashed process and an old holder can
never delete the replacement owner's file. Transcript sizes and modification
times are cached, so unchanged files are not read. Diagnostics are rebuilt every
run, so a repaired store stops being reported. Digests are never truncated:
rendering caps how many are shown, not how many are kept, because their file
stamps stay cached and a dropped digest could never be parsed again. Recent
sessions are linked to the first commit after them that touched one of their
files (at most once every ten minutes, for sessions from the last seven days),
and the commit subject is kept with the hash. Index output is day-stable, so a
no-op sync writes nothing. `Remember` adds a note, `Handoff` adds a standalone
briefing, and `Forget` removes a note or tombstones a session; all three sync
under the same lock. `Install` creates the files and shim, merges Claude hooks,
registers both MCP servers, writes the instruction targets, guards
`.gitignore`, and syncs. `Doctor` reports before it fixes; `--fix` repairs only
Lore's integrations. A managed block edited outside Lore is copied to
`.lore/conflicts/` before the next sync replaces it.

### State

`state.json` carries `version` (currently 3). `Load` refuses a newer schema
instead of overwriting it, fills defaults for an older one, and records that a
migration happened; `Save` then copies the original to `state.json.bak` before
the first rewrite. Changing the shape of `State` means bumping `Version` and
adding the conversion to `migrate`. Notes and handoffs are redacted before they
are stored, because `wiki.md` is committed while the transcript they came from
is not. Schema 2 adds `handoffs`, `forgotten` (source+session tombstones) and
`blocks` (managed-block hashes for conflict detection). Schema 3 adds the
optional journal retention policy used by `lore retain`; every digest stays in
state, so the cap changes only the rendered journal. `lore prune` writes an
archive and a `.lore/state.json.pre-prune` copy before removing old digests.

### Portable archive

`internal/archive` is the format seam for `lore export` and `lore import`: a
versioned `lore-memory` JSON envelope containing notes, handoffs and session
digests, with provider paths, stamps and block hashes deliberately excluded.
Notes and handoffs are normalized by `state`, and matching sessions are augmented
field-by-field so an import cannot blank or shorten a target digest. Target
handoffs are never evicted at the 50-record cap; imported records fill only free
capacity. Import validates the envelope before touching a project, runs under
`sync.lock`, writes `.lore/state.json.pre-import`, saves the merged state and
refreshes the bank. A target forget tombstone wins. `docs/archive.md` is the
operator contract; `internal/archive` and `internal/engine` cover round trips,
redaction, cap pressure, empty and richer digests, and lock rejection.

### Transcripts

`collect.go` defines the `source` seam and the shared cursor: a transcript is
visited once per size and modification time, and a visit records whether it
belongs to this project.

- `claude.go`: Claude Code JSONL (`~/.claude/projects`), filtered by each
  record's `cwd`.
- `codex.go`: Codex rollouts (`~/.codex/sessions`), filtered by
  `session_meta.cwd`.
- `freebuff.go`: Freebuff CLI chats (`manicode/projects/<folder>/chats`), keyed
  by the project folder.
- `desktop.go`: Freebuff Desktop threads by `threads.project_path` in
  `<project>/.freebuff/desktop-v2.db` or the legacy
  `~/.config/freebuff-desktop/projects/<slug>/desktop-v2.db`.
- `aider.go`: `.aider.chat.history.md` in the project root.
- `gemini.go`: Gemini CLI JSONL and legacy JSON sessions under
  `~/.gemini/tmp/<slug>/chats`, filtered by `.project_root` or
  `~/.gemini/projects.json`.

Cursor is not supported. Its desktop chat database records no working
directory, so project ownership would be a guess; support and the old rule
target were removed in December 2026.

A working directory belongs to the project when it is the project folder, a
folder below it, or a linked git worktree (`git worktree list`, fetched only
when a path falls outside the folder). The Desktop store is copied (with `-wal`
and `-shm`) and queried read-only, so a running app is never locked; its
`messages.parts_json` has no text column, and only `text` parts become prose
while `tool`/`changes` parts contribute paths. Cloud threads keep a row but no
messages, so they are counted in the diagnostics (`cloudOnly`) and shown as
uncapturable instead of the project looking empty; a store that fails to read is
reported as an issue and is not stamped, so the next sync retries it.
`LORE_CLAUDE_DIR`, `LORE_CODEX_DIR`, `LORE_FREEBUFF_DIR`,
`LORE_FREEBUFF_DESKTOP_DIR` and `LORE_GEMINI_DIR` point the roots at temporary
folders in tests.

An unreadable Claude Code, Codex or Freebuff CLI root is reported as an issue
instead of looking like an empty store; a missing root is normal and stays
quiet. Tool-only and injected records are skipped; digests keep the first three prompts
plus the latest, the last assistant text (up to 600 characters), the thread's
model, the files an edit tool changed separately from the files the session only
read (12 of each, with a count of the rest), and the union of both for search
and commit matching. Every digest passes a credential scrub before it reaches
`wiki.md`, which is committed while the provider's transcript is not. Each
source reports coverage — transcripts read, how many belong to this project, how
many to other folders — which `lore status` prints, so a source that is being
skipped is visible instead of looking empty.

### Agents

Claude Code gets SessionStart, UserPromptSubmit, Stop, PreCompact and SessionEnd
hooks in `.claude/settings.local.json`, in exec form with the absolute
executable. SessionStart returns `additionalContext`; every event starts a
detached sync. Claude Code also gets Lore's MCP server in the project
`.mcp.json`, so the tools named by the prompt are callable; like the hooks file,
it is gitignored because it names this machine's executable and project path.
Freebuff exposes no lifecycle hook, so its prompt is the AGENTS.md block it reads
at chat start, and its tools come from `.agents/mcp.json` (`lore_context`,
`lore_handoff`, `lore_remember`, `lore_search`, `lore_forget`, `lore_sync`).
The same MCP server is registered for Claude Code. `lore_context` accepts
`mode: "recent"` and `maxBytes`; the latest handoff comes first, then decisions,
then recent outcomes and the code map. `lore_search` ranks session digests,
notes and memory lines, supports `source:`, `file:` and `after:`, and falls back
to journal lines for projects whose state predates digests. `lore_handoff`
records a standalone summary/next/avoid/open briefing and an optional https board
card link; forgetting a session leaves a tombstone so a later transcript change
cannot resurrect it.

### Dashboard

`lore desktop` serves the embedded dashboard on `127.0.0.1`, browses folders
server-side, attaches projects, previews the three files, records notes and
handoffs, and runs one 30-second silent watcher per attached project. A project
switch does not stop the other watchers, and the portfolio view shows every
attached project's freshness, counts, latest handoff and preserved conflicts.
The project header's health chip opens the actionable checks: missing memory
files, preserved conflicts, a stale sync or handoff, unreadable stores and
Cloud-only chats. **All projects** in the sidebar returns to the portfolio, and
**Settings** hides the expected Cloud-chat notice for this user. A
preserved-block banner lists each copy, generates an agent prompt to resolve it
with **Resolve…**, and dismisses it after review. The handoff
form captures the summary, next step, avoid note and optional board card without
opening a terminal. It is five embedded files under
`internal/server/web`: markup, the stylesheet and the script. Keep the styling
as it is unless the task asks for a visual change; the layout is deliberate.
Cross-origin writes are refused. The page opens in an Edge app window; `--tray`
adds a notification-area icon (Open/Quit) so the window can be closed without
stopping the watcher, and a second launch focuses the window that is already
open; `--project` switches that running dashboard instead of starting another
server or tray icon. `/mobile` is a read-only phone-sized view of the latest handoff, health and
counts on the same loopback origin; it exposes no transcript or project path and
has no write action or sync protocol.

### Validation

```sh
gofmt -l cmd internal
go vet ./...
go test ./...
go build -o build/lore ./cmd/lore
```

`internal/render` owns the golden documents, the handoff position, the outcome
lines and the wiki caps; `internal/transcripts` covers each provider with
temporary fixtures, including ownership, redaction, the changed/read split,
Aider and Gemini; `internal/brief` covers ranking, filters, the context budget
and the handoff-first recent view; `internal/engine` covers the end-to-end sync,
hooks, shim, handoff, forget, conflict preservation, doctor and a corrupt state
file; `internal/project` covers package purposes, commands, tests and git-aware
discovery; `internal/harness` covers instruction targets; `internal/server`
covers attach, file serving, notes, the embedded assets, a locked sync and
cross-origin refusal.

### Remaining platform work

Freebuff Cloud chats cannot be captured: their transcript is server-side and
there is no export API, so Lore counts them. Freebuff CLI keys its store by the
project folder name, so two projects with the same folder name share a store and
Lore cannot tell those chats apart; verify a real store before changing that
reader. Gemini's JSONL and legacy JSON forms are covered by fixtures, but the
slash-command and subagent variants should be checked against a real store
before changing that reader. Cursor support was removed (its transcript has no
working directory). The installed
Windows app has to be rebuilt with `bin/package-go-windows.ps1` (Inno Setup 6)
and reopened for a human check after a change that affects it.
