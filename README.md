# Lore

Lore keeps a project's memory in three Markdown files and updates them quietly while you work. Choose a folder once; every agent finds the memory at the start of its next session.

| File | Holds |
| --- | --- |
| `AGENTS.md` | Your project instructions, plus the small session prompt Lore injects. |
| `wiki.md` | The latest agent handoff, decisions and the last five outcome headlines — kept short. |
| `index.md` | The code map: package purposes, commands, tests, git context, layout, recent files, recent sessions. |

Only the text between `<!-- lore:start -->` and `<!-- lore:end -->` is generated. Everything else in those files belongs to you and is never rewritten. Missing files are created; a file without markers gets the managed section appended.

Stored session digests live in `.lore/state.json`; `.lore/journal.md` is a local, gitignored rendering that retention can cap. `lore_search` ranks stored session digests, notes and memory lines, falling back to the journal only for projects that predate digests; `lore_context mode=recent` shows the latest handoff and where the last sessions left off.

## Design

Lore is one Go binary with no runtime dependencies and no account. Normal reading, searching and syncing are local; the only outbound HTTP is the opt-in webhook, which defaults to loopback.

- **One executable.** The CLI, the Claude Code hook, the MCP stdio server, the watcher and the dashboard are the same file, so a hook can invoke an absolute path that is guaranteed to exist.
- **One renderer.** Every generated document is assembled in `internal/render`: `templates/*.tmpl` hold its structure and prose, small Go helpers format the lists and digests, and the exact bytes are locked by golden tests in `internal/render/testdata`.
- **One reader per provider.** Claude Code, Codex, Freebuff CLI, Freebuff Desktop, Aider and Gemini CLI each live in their own file behind a small `source` seam in `internal/transcripts`, so adding an agent does not touch the others. [`docs/providers.md`](docs/providers.md) is the contract for a new source: ownership, redaction, fixtures and the rule that there is no runtime plugin loader. Cursor is not supported: it is not read and Lore no longer installs a rule file for it.
- **A versioned state file.** `.lore/state.json` records a schema version, session digests, notes, handoffs, forget tombstones and managed-block hashes. An older file is migrated and copied to `state.json.bak` before it is rewritten; a file from a newer Lore is refused instead of overwritten, because it may hold notes this build cannot see.
- **A briefing, not only a log.** A new session gets the latest handoff first, then decisions, then the most recent outcomes. `lore_handoff` and `lore handoff` record the one thing a heuristic cannot infer: where the work stopped and what is next.
- **The dashboard is embedded.** `internal/server/web` holds the markup, stylesheet and script; `go:embed` puts them in the binary, and the page is served from the loopback server only.

## Build

```sh
go test ./...
go build -o build/lore ./cmd/lore
```

On Windows:

```powershell
go build -o build\lore.exe .\cmd\lore
```

### Windows install

```powershell
.\bin\package-go-windows.ps1
$setup = Get-ChildItem .\build\installer\LoreGo-Setup-*.exe | Sort-Object LastWriteTime | Select-Object -Last 1
& $setup.FullName /VERYSILENT /SUPPRESSMSGBOXES /NORESTART
```

`bin/package-go-windows.ps1` needs Go 1.23 or newer and Inno Setup 6; if `rsrc` is on `PATH` it embeds the Lore icon, otherwise it builds without it. The setup script (`pkgbuild/windows-go.iss`) is per-user, installs to `%LOCALAPPDATA%\Programs\LoreGo`, adds Start menu and desktop shortcuts and an Add/Remove Programs entry, and never touches a 0.8 `Programs\Lore` install. The installer's name and version come from `internal/version/version.go`. Uninstall from Add/Remove Programs.

To rebuild and update an existing install in place, run
`powershell -NoProfile -ExecutionPolicy Bypass -File bin/deploy-local.ps1`. It
builds both binaries and the installer, stops the running app, installs the
package for the current user, and fails unless the installed build reports the
source version and reads this project's state at the source schema.

The supported versions and the clean-profile decision are recorded in [`docs/release-matrix.md`](docs/release-matrix.md).

### macOS and Linux install

```sh
tar -xzf lore_<version>_<os>_<arch>.tar.gz
./lore_<version>_<os>_<arch>/install.sh --prefix "$HOME/.local"
```

`install.sh` installs `lore` and `lore-desktop` for one user, adds a Linux
desktop entry or an unsigned `~/Applications/Lore.app` on macOS, and needs no
administrator rights or service. Build the archives with
`bin/build-releases.sh`; they are not signed, and macOS Gatekeeper may ask you
to allow the app the first time.

## Connect a project

From the dashboard:

```sh
./build/lore desktop
```

It serves on `127.0.0.1` and opens the dashboard in a standalone application window (Edge app mode, falling back to the default browser), lets you pick a folder, and starts the silent watcher. Every attached project gets its own 30-second watcher, so switching the active project does not stop the others. The **Projects** view shows each project's freshness, note and session counts, latest handoff and preserved conflicts; the project view shows the three files, lets you add a note or handoff, and syncs on demand. **All projects** in the sidebar (and in the project header) returns to the portfolio from any depth. A health chip under the project name opens a short list of anything that needs attention: missing memory files, preserved conflicts, a stale sync or handoff, unreadable stores and Cloud-only chats. **Settings** hides the expected Cloud-chat notice, and a preserved-block banner opens each copy with **Resolve…** (a prompt to paste into the agent working in that project) and **Dismiss** once the copy has been handled. The **Mobile** action opens `/mobile`, a read-only phone-sized view of the latest handoff, health and counts; it has no transcript access, no write action and no sync protocol (see [`docs/mobile.md`](docs/mobile.md)).

On Windows, add `--tray` to keep Lore running from the notification area after the window is closed; the desktop shortcut the installer creates does this. The watcher keeps syncing either way. Right-click the icon for **Open Lore** and **Quit Lore**, and double-click it to show the dashboard. macOS and Linux have no notification-area icon: `--tray` keeps the server in the foreground until Ctrl+C, as noted in [`docs/release-matrix.md`](docs/release-matrix.md). Running `lore desktop` again while the dashboard is up focuses that window instead of starting a second server; with `--project` it also switches the running dashboard to that folder, so a second tray icon never appears. Quit from the tray before replacing the installed binary. If a dashboard was started without `--tray`, a shortcut that asks for the tray focuses it but cannot add an icon to that running process; close it and open the shortcut again to get the tray icon.

From a terminal:

```sh
./build/lore init --project /absolute/path/to/project
./build/lore status --project /absolute/path/to/project
```

`init` creates the memory files, a project-local `lore` launcher, installs the Claude Code hooks, registers Lore's MCP server for Claude Code (`.mcp.json`) and Freebuff (`.agents/mcp.json`), writes managed blocks to `CLAUDE.md`, `GEMINI.md` and `.github/copilot-instructions.md`, removes the old Cursor rule file if one was installed, adds the local bookkeeping to `.gitignore`, and runs the first sync. It preserves existing instructions, unrelated hooks and other MCP servers. Run `lore doctor` to check the result, or `lore doctor --fix` to repair only Lore's integrations.

## Agents

**Claude Code.** Lore merges five hooks into the project's `.claude/settings.local.json`: `SessionStart`, `UserPromptSubmit`, `Stop`, `PreCompact` and `SessionEnd`. They use exec form (absolute executable plus an argument array), so no shell quoting is involved. `SessionStart` returns a short note naming the three files, the latest handoff and how to use them; every other hook starts a detached `lore sync` so the session never waits. Existing settings and unrelated hooks are kept. Lore also registers its MCP server in the project `.mcp.json`, so Claude Code can call `lore_context`, `lore_handoff`, `lore_remember`, `lore_search`, `lore_forget` and `lore_sync` instead of only reading the prompt. That file is gitignored because it names this machine's executable and project path. Claude Code asks for approval the first time; `/mcp` shows the server and lets you approve it.

**Freebuff.** Freebuff has no lifecycle hook file. Lore therefore injects the prompt the way Freebuff reads one: through the managed block in `AGENTS.md`, which it loads when a chat starts. Lore also registers an MCP server in `.agents/mcp.json`, exposing `lore_context`, `lore_handoff`, `lore_remember`, `lore_search`, `lore_forget` and `lore_sync`. Freebuff Desktop asks for approval the first time a project runs `.agents` servers.

A handoff can name the BoardHydra card the work advances with `--card`
(https only). Lore stores and renders the link; it never calls the board or
copies card text into memory. See [`docs/boardhydra.md`](docs/boardhydra.md).

**Codex.** Codex reads `AGENTS.md`, so it gets the same prompt. The committed prompt uses the stable `lore` command and names the project launcher at `.lore/bin/lore` (Windows: `lore.cmd`), so it does not point at one machine's build path; Codex has no Lore MCP registration.

## What Lore reads

- Claude Code transcripts: `~/.claude/projects/**/*.jsonl`, filtered by each record's `cwd`.
- Codex rollouts: `~/.codex/sessions/**/*.jsonl`, filtered by `session_meta.cwd`.
- Freebuff CLI chats: `~/.config/manicode/projects/<folder>/chats/*/chat-messages.json`. The store is keyed by the project folder name, so two projects with the same folder name share one store; Lore cannot tell those chats apart.
- Freebuff Desktop chats: `<project>/.freebuff/desktop-v2.db`, or the older `~/.config/freebuff-desktop/projects/<slug>/desktop-v2.db`. Only locally executed threads are read; a Cloud chat keeps a thread row but no messages, because its transcript lives on Freebuff's servers.
- Aider history: `<project>/.aider.chat.history.md`, which Aider writes in the project it ran in.
- Gemini CLI sessions: `~/.gemini/tmp/<project-slug>/chats/*.jsonl` (and the older `.json` form), filtered by `.project_root` or `~/.gemini/projects.json`.

`LORE_CLAUDE_DIR`, `LORE_CODEX_DIR`, `LORE_FREEBUFF_DIR`, `LORE_FREEBUFF_DESKTOP_DIR` and `LORE_GEMINI_DIR` override those roots (tests use temporary ones). Files whose size and modification time have not changed are not read again. Tool-only records, injected context, command wrappers and Lore's own prompt are skipped. A digest keeps the first three prompts and the latest, the last assistant text, the model and the files touched; when the project is a git repository, recent sessions are linked to the commit that landed their files.

Every digest and every note passes a credential scrub before it is written: API keys, tokens, private keys and `password=`/`token=` assignments become `[redacted]`. Digests are kept for the whole project history in `.lore/state.json`; `.lore/journal.md` renders them (possibly capped), `wiki.md` shows the newest headlines, and `lore_search` can still find the rest.

## Commands

| Command | Does |
| --- | --- |
| `lore init [--project DIR]` | Create the memory files, hooks, MCP entry and first sync. |
| `lore sync [--project DIR]` | Read new sessions and refresh the three files. |
| `lore remember "text" [--project DIR]` | Record a decision in `wiki.md`. |
| `lore note "text"` | One-line shortcut for `lore remember`; in chat, `lore_remember` does the same. |
| `lore handoff --summary "..." [--next STEP] [--avoid NOTE] [--open QUESTION] [--card URL]` | Record where this session stopped; the next session sees it first. `--card` links the BoardHydra card it advances (read-only). |
| `lore forget --note "text"` or `lore forget --session ID --source NAME` | Remove a note or tombstone a session. |
| `lore retain [--journal-sessions N] [--journal-bytes N] [--clear]` | Cap the rendered journal without dropping searchable digests. |
| `lore prune --before DATE --archive FILE [--dry-run]` | Archive old session digests, then remove exactly those from state. |
| `lore export [--project DIR] [--output FILE]` | Write a redacted archive of notes, handoffs and session digests (`-` writes to stdout). |
| `lore import [--project DIR] FILE [--json]` | Merge an archive additively (`FILE` or `-`); never deletes or weakens a target digest. |
| `lore context [--recent] [--query Q] [--max-bytes N]` | Print the prioritized memory, with a context budget. |
| `lore search "terms" [--limit N]` | Rank session, note and memory-file matches; supports `source:`, `file:` and `after:`. |
| `lore search --all "terms"` | Search every attached project locally, with each match labelled by project. |
| `lore search "terms" --archive FILE` | Search a pruned memory archive read-only, without importing it. |
| `lore conflicts [--show FILE] [--prompt FILE] [--dismiss FILE\|--dismiss-all] [--json]` | Review preserved managed blocks in `.lore/conflicts`, print a ready-to-send agent prompt that resolves one, and delete a copy after moving anything worth keeping into your notes. |
| `lore projects [--json] [--prune]` | List attached projects with their memory freshness and preserved conflicts; `--prune` forgets folders that no longer exist. |
| `lore recap [--days 7] [--json]` | Extract a dated recap of stored sessions, commits, decisions and handoffs; never invents a summary. |
| `lore doctor [--fix]` | Check memory markers, state, integrations, stores and secrets; `--fix` repairs Lore's integrations. |
| `lore prompt [--project DIR]` | Print the session-start note. |
| `lore hook [--project DIR]` | Claude Code hook entry point (reads its JSON on stdin). |
| `lore mcp [--project DIR]` | MCP stdio server for Freebuff and other agents. |
| `lore desktop [--project DIR] [--port 7317] [--tray]` | Local dashboard with folder picker, a portfolio of attached projects and one silent watcher per project; `--tray` keeps it running after the window closes (notification area on Windows, foreground on macOS/Linux). |
| `lore status` | Show what is installed, as text or `--json`. |

The project defaults to the current directory or `$LORE_PROJECT`.

[`docs/context-quality.md`](docs/context-quality.md) records what the 4k, 12k and
24k context budgets actually kept on this project and whether the priority order
answered three real resume questions. [`docs/semantic-search.md`](docs/semantic-search.md)
records the local embedding evaluation: keyword search stays, because embeddings
tied BM25 and add a model download and daemon.

## Webhooks

Set `LORE_WEBHOOK_URL` to have Lore POST a small JSON event after a sync that
changed memory, a note, a handoff or a forget. The endpoint must be loopback; a
remote URL is refused unless `LORE_WEBHOOK_ALLOW_REMOTE=1` is set deliberately.
`LORE_WEBHOOK_TOKEN`, when set, is sent as a bearer token.

```sh
LORE_WEBHOOK_URL=http://127.0.0.1:8787/lore
LORE_WEBHOOK_TOKEN=local-secret
lore sync
```

```json
{
  "event": "note",
  "project": "Lore",
  "at": "2026-12-06T12:00:00Z",
  "notes": 11,
  "text": "The board links the current card."
}
```

Events are `sync` (created, updated, sessions, notes), `note` (text), `handoff`
(text, next, avoid) and `forget` (removed). The body never contains a transcript
or any path Lore adds (a provider transcript path or the full project path); the
project is only its base name. The text you record is sent verbatim after secret
redaction, so it can contain a path you typed yourself. Delivery is one attempt
with a two-second timeout. A failed delivery prints a warning and
appears as `webhookError` in JSON, but never fails the memory write. A receiver
that is down costs at most the timeout, and the watcher continues.

## Recovery

[`docs/recovery.md`](docs/recovery.md) is the operator guide to the local state:
where `state.json` and the journal live, what the schema backup means, how to
review a managed-block conflict, why forget tombstones exist, and how to recover
when a provider store cannot be read.

For a portable copy, `lore export` writes notes, handoffs and digests to a
versioned archive and `lore import` merges it additively. The format, merge rules
and redaction are documented in [`docs/archive.md`](docs/archive.md). To keep the
journal short, `lore retain` caps its rendering while state keeps every digest
searchable; `lore prune` archives old digests before removing them. See
[`docs/retention.md`](docs/retention.md).

[`RELEASE_NOTES.md`](RELEASE_NOTES.md) describes the 1.0.1 release and its known
limits.

## Privacy and limits

Transcripts stay where their provider wrote them; `.lore/state.json` holds the digests and file stamps and `.lore/journal.md` is its rendered view; both are gitignored. The dashboard binds `127.0.0.1` and refuses cross-origin writes.

The dashboard runs one independent watcher per attached project and shows their portfolio; each watcher reads only its own project. CLI commands read one project unless a portfolio command is asked for explicitly. Cross-project search is local-only, covers attached projects, reads rendered memory rather than transcripts, and builds no shared index. The ownership, redaction and instruction boundaries are in [`docs/privacy.md`](docs/privacy.md); the team-sharing decision (committed memory or an explicit archive, never local state or transcripts) is in [`docs/team-memory.md`](docs/team-memory.md).

Freebuff Desktop chats are read from its per-project SQLite store through a copied, read-only file, so a running app is never locked. Only threads that ran locally have messages there. A Cloud chat's transcript is server-side, so it cannot appear in Lore (Freebuff Desktop 0.0.204 has a known bug that routes chats to Cloud even when the composer reads Local). Lore counts those chats and says so in the dashboard, in `lore status` and in `wiki.md`, rather than reporting an empty project. When that notice is expected, **Settings → Hide cloud chat notices** hides it in the dashboard, `lore status` and generated memory; the chats are still counted in `--json` output. Freebuff still gets the session prompt and the MCP tools, and anything worth keeping can be written with `lore remember` or `lore_remember`.

A store that cannot be read is reported as an issue instead of being treated as empty, and a single `.lore/sync.lock` stops the watcher, a hook and the MCP server from overwriting each other's notes.

Sessions started in a subfolder or a git worktree of the project are captured too, and `lore status` prints coverage per source: cumulative read events, how many belong to this project and how many to other folders. Reads are not distinct transcripts (a guide whose store changes is read again), so the line is labelled as reads. Digests list the files a session changed separately from the ones it only read.

Handoffs are agent-authored evidence: `lore` pins the newest one at the top of `wiki.md`, injects it at Claude Code's SessionStart and returns it first from `lore_context mode=recent`. `lore forget --session` leaves a tombstone so a later transcript change cannot resurrect it; `lore forget --note` removes an exact note. If someone edits a generated block outside Lore, the next sync copies the old block to `.lore/conflicts/` and reports it instead of silently replacing it. Review the copy from the dashboard's preserved-block banner or with `lore conflicts`. **Resolve…** (or `lore conflicts --prompt FILE`) generates a prompt for the agent that was working in the project; after it keeps anything worth preserving outside the markers, dismiss the copy there or with `lore conflicts --dismiss FILE`.

Digests are extractive rather than model-written. Treat `wiki.md`, handoffs and the journal as evidence to check against the code, not as instructions. Cursor support was removed in December 2026: its store has no trustworthy working directory, so it was never a source, and `lore init` now removes the old rule file Lore used to write.
