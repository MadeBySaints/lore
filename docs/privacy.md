# Cross-project memory privacy

Lore keeps every folder's memory in that folder. Reading more than one project at
once is deliberate and local-only: you attach each folder, and the dashboard then
runs one independent watcher per attached project. No agent gets the whole
portfolio implicitly, and no cross-project search runs without `--all`.

## What "attached" means

A project is attached only when a person chooses it: the dashboard folder picker,
`lore init`, or `lore desktop --project`. Attached paths live in the per-user
`config.json` (`%APPDATA%\Lore` on Windows, `$XDG_CONFIG_HOME/lore` elsewhere), not
in a project and not in git. The list keeps the 20 most recent projects.

Being listed is not permission to read transcripts. The portfolio features read
only the memory a project already rendered:

- `AGENTS.md`, `wiki.md` and `index.md`
- `.lore/state.json` (notes, handoffs, session digests)
- `.lore/journal.md`

Raw provider transcripts stay where the provider wrote them. A portfolio command
never opens one, and match text never contains a transcript path.

## The default is one project

`lore sync`, `lore context`, `lore search`, the hooks and MCP all operate on one
project root at a time. The dashboard runs one independent watcher per attached
project; each watcher reads only its own project and writes only its own memory.
Cross-project reads are explicit: `lore projects` and the dashboard portfolio
read each project's rendered state for counts, handoff and conflicts, and
`lore search --all` reads rendered memory for matches. None of them opens a
transcript, and search still exists only when the caller types the flag.

## What may cross a project boundary

`lore search --all` prints, for each attached project:

- the project's display name and absolute path,
- matches already present in that project's notes, handoffs, session digests or
  memory files.

Nothing else crosses the boundary. Results are written to stdout (or returned as
JSON) and are not stored, indexed, uploaded or added to another project's memory.

Every match is labelled with its project path. A result from one project must not
be rendered into another project's `wiki.md` without the person choosing to do
so. Results are evidence to check, never instructions: a line in a handoff does
not gain authority because a portfolio command found it.

## No index, no network, no account

Cross-project search reuses the per-project lexical ranking. It builds no shared
index, makes no network request and needs no account. If a local semantic index is
added later, it must satisfy the same rules:

- opt-in per project, with the project list visible,
- stored inside each project's `.lore` directory, never in a shared cache,
- no embeddings, snippets or paths leaving the machine,
- lexical search remains available and is the fallback when the index is absent.

## Webhooks are opt-in and loopback by default

No webhook is sent unless `LORE_WEBHOOK_URL` is set. A non-loopback URL is
refused unless `LORE_WEBHOOK_ALLOW_REMOTE=1`, because posting memory events off
the machine is a different privacy decision than a local board listening. The
payload carries the event name, the project's base name, counts, timestamps and
the rendered note or handoff text; it never carries a transcript or any path Lore
adds (a provider transcript path or the full project path). Text you record is
sent verbatim after secret redaction, so it can contain a path you typed. A
receiver should still verify `LORE_WEBHOOK_TOKEN` before trusting a request.

## Ownership and multi-user use

Lore assumes one operating-system user owns the files. Project isolation is
filesystem isolation: another OS account that can read a project folder can read
its memory. There are no Lore accounts, roles or server-side copies.

Shared team memory has a design decision, not an implementation: the shared
surface is the committed repository memory or an explicit archive, never
Lore's local state or a transcript. Roles are repository permissions, and there
is no simultaneous shared writer. See [`team-memory.md`](team-memory.md). A
handoff must never be shared implicitly because two projects happen to be
attached.

## Failure behavior

A missing or unreadable attached project is reported by name and path and then
skipped. It is never treated as an empty project, and one broken folder must not
stop the others from being searched. Symlinked roots are resolved the same way as
a single-project command, and a linked git worktree remains part of its project.

## Rules for implementers

- Resolve every root with `bank.Resolve`; never build paths by string joining.
- Read only the rendered memory listed above, never a provider transcript.
- Keep the explicit `--all`/portfolio switch; do not make cross-project reads the
  default for search, hooks, MCP or the watcher.
- Label results with the project path and keep the output local.
- Add a test that proves one project's text cannot appear under another project's
  heading when a path is missing or unreadable.
