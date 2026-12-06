# Portable memory archives

`lore export` writes a project's notes, handoffs and session digests to one
versioned JSON file. `lore import` merges that file into another project without
deleting anything. Use it to back up the local memory, move it to a new machine,
or seed a new project without copying `.lore/state.json` and its machine-specific
transcript stamps.

```sh
# Write an archive; use --output - to write JSON to stdout.
lore export --project /path/to/source --output ./lore-memory.json
lore import --project /path/to/target ./lore-memory.json

# The project defaults to the current directory.
lore export --output ./lore-memory.json
lore import ./lore-memory.json
```

On PowerShell, use the same arguments; a path containing spaces must be quoted.
The import archive argument may come before or after any flags. Importing `-`
reads the archive from stdin.

## What is in the archive

The envelope has `"format": "lore-memory"`, `"version": 1`, `"exportedAt"` and a
display-only project name. The payload is:

| Field | Contents |
| --- | --- |
| `notes` | The note text and its original timestamp. |
| `handoffs` | Summary, source, author, next steps, approaches to avoid, open questions and an optional board card URL, with original timestamps. |
| `sessions` | Session digests: source, ID, times, title, asked prompts, what was done, changed/read files and counts, model, execution hint, commit hash/subject and record count. |

A digest with no prompt, result or file is treated as empty by Lore and omitted;
a title alone is not enough to call it memory.

An archive deliberately does **not** contain:

- provider transcript paths or size/modification stamps;
- `.lore/state.json` schema internals, managed-block hashes or diagnostics;
- forget tombstones (forgotten sessions are omitted from the export);
- the committed `AGENTS.md`, `wiki.md` or `index.md` files.

Those values describe one machine. A target project collects its own transcript
stamps and renders its own bank after the merge.

## Merge policy

Import is additive. It never removes a target note, handoff or digest.

- **Notes**: appended when their text is not already present, compared
  case-insensitively after whitespace normalization. Original timestamps are
  preserved, and the combined note list is ordered by time so an old imported
  note cannot look newer than existing memory. Notes are redacted and capped at
  600 characters.
- **Handoffs**: appended unless the target already has the same timestamp and
  summary. Target handoffs are never evicted: imported records fill only free
  capacity in the normal 50-record history, newest imported first, and excess
  imports are reported as skipped. The combined history is sorted by timestamp,
  so the newest record remains the brief at the top of `wiki.md`.
- **Sessions**: matched by provider source and session ID. A matching target
  digest is **augmented**, not replaced: every non-empty target field is kept,
  the archive fills empty fields, file lists are unioned and the record count can
  rise. A shorter archive copy (fewer transcript records) is skipped when the
  target digest has displayable content; an empty target digest can still be
  filled. A target forget tombstone always wins and the session is skipped.
  Existing local transcript paths are retained.
- **Everything else**: the imported sessions do not advance or replace provider
  stamps. The next normal sync still reads new transcripts and refreshes the
  bank.

A second import of the same archive is a no-op. `lore import --json` prints the
add/skip counts and the resulting sync summary. If both sides have full handoff
history, import adds no handoffs rather than deleting a target one.

## Redaction and trust

Every note, handoff and digest field is passed through Lore's credential scrub
on export **and again on import**: API keys, tokens, private keys and
`password=`/`token=`-style assignments become `[redacted]`. Local transcript paths
are removed. A hand-written archive is still untrusted input: inspect it before
importing, and treat the archive as sensitive even after scrubbing because it can
contain project names, file paths and conversation summaries. The archive is not
encrypted.

## Compatibility and failures

- A file with another `format` is rejected before any project file is touched.
- A newer archive schema is refused with an upgrade message. This build reads
  schema 1 only.
- A malformed archive is rejected; the target state is left untouched.
- Import waits briefly for Lore's project lock. If another process holds it, the
  import fails rather than interleaving; retry after the sync finishes.
- Import writes a pre-import copy to `.lore/state.json.pre-import` before it
  changes state, then writes the merged state and refreshes the bank. If the
  refresh fails, restore that copy or fix the reported error and run `lore sync`.
  Each import that changes state replaces the pre-import copy.

For state-file recovery and migration of an older `.lore/state.json`, see
[recovery.md](recovery.md).
