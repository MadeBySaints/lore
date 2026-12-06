# Memory lifecycle and recovery

Lore keeps the committed memory bank (`AGENTS.md`, `wiki.md`, `index.md`) separate
from its local bookkeeping in `.lore/`. The bank is what teammates and agents
read; `.lore/` is machine state and is normally gitignored. This page describes
what is stored where, what happens when Lore finds an older or unreadable file,
and how to recover without deleting a note or a handoff.

## Where the state lives

| Path | Purpose | Back it up? |
| --- | --- | --- |
| `AGENTS.md`, `wiki.md`, `index.md` | The shared memory bank. Only text between the lore markers is generated. | Yes, with the project. |
| `.lore/state.json` | Versioned state: session digests, notes, handoffs, forget tombstones, transcript stamps, diagnostics and managed-block hashes. | Yes, if you want a complete local restore. |
| `.lore/journal.md` | The rendered digest journal behind `wiki.md` headlines, capped by the retention policy. It is derived from state and rewritten on sync; search reads state, not this view. | Optional; it can be rebuilt from state. |
| `.lore/sync.lock` | The one-writer lock shared by the watcher, hooks, MCP and dashboard. It is transient. | No. |
| `.lore/conflicts/` | Copies of managed blocks that a person edited outside Lore, kept before the next sync replaces them. | Yes; these are user text. |
| `.lore/state.json.bak` | The original file saved once when Lore migrates an older state schema. | Yes, until the migration is accepted. |
| `.lore/state.json.pre-import` | The state from before the most recent import that changed the project. | Optional; useful for rollback. |
| `.lore/state.json.pre-prune` | The state from before the most recent prune, including notes and stamps the archive does not carry. | Optional; useful for rollback. |
| `.lore/instruction-blocks.json` | Hashes of the managed blocks in the other agent instruction files. | Optional; rebuilt by `lore init` or `lore doctor --fix`. |
| `.lore/bin/lore`, `.lore/bin/lore.cmd` | Project-local launcher used by the committed prompt. | It names the current executable; rerun `lore init` after moving a project. |

Never edit `.lore/state.json` or `.lore/journal.md` by hand while Lore is
running. Use `lore remember`, `lore handoff` and `lore forget`; they write through
the same lock and redact credentials before storing text. If you need to inspect
the files, stop the dashboard or close the app first and copy them before
changing anything.

## Schema migration and the backup

`state.json` carries a schema version (currently **3**). Schema 2 added handoffs, forget tombstones and managed-block hashes; schema 3 adds the optional journal retention policy. The lifecycle is:

1. **Missing state** is normal. Lore creates an empty state and the bank on the
   next sync.
2. **An older schema** is migrated in memory. Before the first rewrite, Lore
   writes the original bytes to `.lore/state.json.bak`, then saves the migrated
   state atomically. Keep that backup until you have checked the bank and the
   new state.
3. **A newer schema** is refused. The error says which schema the file uses and
   which schema this build reads. Upgrade Lore, or copy the state aside and start
   a new one; do not downgrade by overwriting it, because it may contain notes
   this build cannot see. The shim, hooks and MCP servers run the installed
   binary, not a source build: on Windows `bin/deploy-local.ps1` rebuilds and
   installs it in place, then checks the version and the schema it can read.
4. **A corrupt state file** is also refused, untouched. A sync will not silently
   replace it with an empty state.

To recover a corrupt or accidentally replaced state:

Stop the dashboard or app first, then preserve the bad file. On macOS/Linux or
Git Bash:

```sh
mv .lore/state.json .lore/state.json.broken
cp .lore/state.json.bak .lore/state.json   # if a backup exists
lore doctor
lore sync
```

On Windows PowerShell:

```powershell
Move-Item .lore/state.json .lore/state.json.broken
Copy-Item .lore/state.json.bak .lore/state.json   # if a backup exists
lore doctor
lore sync
```

If there is no backup, move the corrupt file aside before creating a new state;
`lore sync` (and `lore init`) refuse to overwrite an unreadable state on
purpose:

```sh
mv .lore/state.json .lore/state.json.broken
lore sync
```

PowerShell: `Move-Item .lore/state.json .lore/state.json.broken; lore sync`.

Then re-add the important notes and the latest handoff from the committed
`wiki.md`. Do not copy a `state.json` from another project: its transcript
stamps refer to that project's provider files. The journal alone is not a
substitute for state; it has no notes, handoffs or transcript stamps.

## Conflicts: a hand-edited managed block

Lore only owns text between the lore markers. If someone edits that block
outside Lore, the next sync:

1. copies the old block to `.lore/conflicts/<file>.<timestamp>.md`;
2. records a preserved-block warning in state and shows it in `lore status`,
   `lore_context mode=recent` and the dashboard health chip;
3. replaces the block with the newly rendered one.

Nothing is silently discarded. To resolve a conflict, read the copy and move
anything you want to keep **outside** the markers (or into a note/handoff). The
dashboard's preserved-block banner gives each file a **Resolve…** action, which
builds a prompt naming the copy, the live file and the preserved text; paste it
into the agent working in that project so it can compare the two and keep the
intent outside the markers. The same prompt is available as
`lore conflicts --prompt FILE`.

After the agent has resolved it, retire the copy with **Dismiss** or
`lore conflicts --dismiss FILE` (`--dismiss-all` clears the folder). Deleting the
copy is what retires the warning; `lore sync` never removes `.lore/conflicts` on
its own, and `lore doctor` reports the copies that remain. If the file was edited by a merge
or a different line ending, check the copy before assuming the generated text
was wrong: lore treats CRLF and LF as the same block.

## Forget tombstones

`lore forget --note "text"` removes notes whose text matches exactly, ignoring
case and surrounding whitespace. `lore forget --session ID --source NAME`
removes that session digest and records a tombstone in `state.forgotten`.

The tombstone matters because transcript files have stamps. A provider can
rewrite or append to a transcript after it was forgotten; without the
tombstone, the next sync would parse it again and resurrect the session. The
tombstone prevents that. Do not remove tombstones by editing state unless you
intend to allow the session to be read again. A forgotten session also
disappears from `lore search`, `lore_context` and the rendered recent list.

## Unreadable provider stores

A missing provider root is normal and quiet. A store that exists but cannot be
read is different: Lore reports an issue instead of treating the project as
empty. Look for it in:

```sh
lore status
lore doctor
```

The status lists coverage per source (reads, this project, other folders) and any
issue. A store that could not be read is not stamped, so the next sync retries
it. Common causes are file permissions, a provider app holding an exclusive
lock, a damaged SQLite file, or a path that points outside the current user's
profile.

Recovery steps:

1. Close the provider app that owns the store, or fix the file permissions.
2. Run `lore doctor` and then `lore sync`.
3. Confirm `lore status` no longer lists the issue and the coverage line moves.
4. If the store is permanently damaged, keep the project memory and report the
   source as unavailable; do not delete `state.json` just to clear the warning.

Freebuff Desktop stores are read through a copied, read-only SQLite file so a
running app is not locked. Freebuff Cloud chats have no local transcript; they
are counted in diagnostics rather than reported as missing local work.

## If the bank itself is damaged

The committed bank is the easiest part to recover because it is in git and the
markers are explicit. Restore `AGENTS.md`, `wiki.md` or `index.md` from git,
leaving your own text outside the markers intact. Then run `lore sync` to fill
the managed block again. If the markers themselves were deleted, Lore appends a
new managed block rather than guessing where the old one was; review the file
before committing.

For a complete local restore, put back `.lore/state.json` **and** the committed
bank from the same backup, then run `lore sync`. Do not restore state from a
different project or an older branch and expect its sessions to belong here.

## A short recovery checklist

- Stop the dashboard/app before moving local files.
- Copy the broken file; do not delete the only copy.
- Prefer `state.json.bak` over an empty state.
- Keep user text outside the markers and review `.lore/conflicts/`.
- Re-run `lore doctor` and `lore sync`, then check `lore status`.
- Commit only the bank files; `.lore/` stays local.
