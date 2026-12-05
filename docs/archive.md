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
The import archive argument comes after any flags. Importing `-` reads the
archive from stdin.

## What is in the archive

The envelope has `"format": "lore-memory"`, `"version": 1`, `"exportedAt"` and a
display-only project name. The payload is:

| Field | Contents |
| --- | --- |
| `notes` | The note text and its original timestamp. |
| `handoffs` | Summary, source, author, next steps, approaches to avoid and open questions, with original timestamps. |
| `sessions` | Session digests: source, ID, times, title, asked prompts, what was done, changed/read files and counts, model, execution hint, commit hash/subject and record count. |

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
  preserved. Notes are redacted and capped at 600 characters.
- **Handoffs**: appended unless the target already has the same timestamp and
  summary. The combined history is sorted by timestamp, and the normal 50-record
  cap applies; the newest record remains the brief at the top of `wiki.md`.
- **Sessions**: matched by provider source and session ID. The archive copy
  replaces the target digest only when it saw **at least as many transcript
  records**. A shorter archive copy is skipped, so an import cannot lose a
  richer digest. A target forget tombstone always wins and the session is
  skipped. Existing local transcript paths are retained.
- **Everything else**: the imported sessions do not advance or replace provider
  stamps. The next normal sync still reads new transcripts and refreshes the
  bank.

A second import of the same archive is a no-op. `lore import --json` prints the
add/skip counts and the resulting sync summary.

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
- Import writes the merged state before refreshing the bank. If the refresh
  fails, the records are already in `.lore/state.json`; fix the reported error
  and run `lore sync`. A state backup from before the import is not created
  automatically, so export a backup first if the target's history is important.

For state-file recovery and migration of an older `.lore/state.json`, see
[recovery.md](recovery.md).
