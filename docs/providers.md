# Adding a transcript provider

Lore reads each coding agent through a small Go interface, not a runtime plugin.
A new provider is one file and one registration. This page is the contract a
reviewer checks before a source lands.

## The seam

```go
type source interface {
    Name() string
    Collect(*collector)
}
```

Every implementation lives in `internal/transcripts/<agent>.go` and is listed in
`allSources` in `collect.go`. That list is also the order `lore status` reports
coverage in, so append the new source rather than inserting it arbitrarily.

**There is no dynamic plugin loader.** Go's `plugin` package does not work
reliably across Windows, macOS and Linux, needs exact compiler and dependency
matches, and would let a downloaded binary read every transcript on the machine.
For a local-first tool that keeps credentials out of its memory, a compiled
source reviewed in the repository is safer than a loadable extension. A
third-party provider ships as a pull request or a fork; it does not ship as a
file Lore downloads at runtime.

## Checklist for a new source

1. **Name it once.** `Name()` returns a short lowercase id (`aider`, `gemini`).
   It appears in `status`, coverage and the dashboard, so changing it later
   invalidates the census.
2. **Find the store.** Put the default path in the provider's file and allow an
   environment override for tests, as `LORE_GEMINI_DIR` does. A missing store is
   normal: do not report it as an error.
3. **Check ownership before reading.** A transcript belongs to the project only
   when its recorded working directory (or project root) is the project folder
   or one of its git worktrees. Use `c.owns(path)`. Never guess from a filename,
   a slug or a global recent list, and never read a transcript that belongs to a
   different project.
4. **Count what you skip.** Call `c.coverSeen(source)` for a transcript you read,
   `c.coverMatched(source)` for one that belongs here and `c.coverOther(source)`
   for one that does not. A store that is present but skipped must be visible,
   not silent.
5. **Use the stamp cache.** `c.visit(path, source, parse)` handles size/mod
   stamps and retries. If the digest rules change, bump `StampVersion` so every
   project re-reads once instead of carrying old digests forever.
6. **Treat the store as read-only.** Open SQLite stores through the existing
   read-only copy helper, never write to a provider's directory, and never run a
   network call. Lore must work offline and without an account.
7. **Decode defensively.** A malformed line is skipped, a malformed file is
   reported with `c.issue` and not stamped, and a huge transcript is capped like
   the other sources. One bad record must not fail the whole sync.
8. **Redact before the digest exists.** All text goes through `clean`, which
   strips injected context and calls `redact`. Never write raw transcript text
   into `wiki.md`, `index.md`, a note or a log; those files are committed. The
   provider's transcript stays where it is.
9. **Separate changed from read.** Use the existing decoders so an edit lands in
   `Changed` and an inspection lands in `Read`; `Files` is the union kept for
   search. Do not report a file as changed when the agent only opened it.
10. **Report Cloud-only work honestly.** If the provider stores a thread row but
    no local messages, increment `CloudOnly` and do not invent a digest.
11. **Add tests with inline fixtures.** Existing tests build a store in
    `t.TempDir()` with `writeText`, call `isolateTranscripts(t)` so another
    provider on the machine cannot leak in, and set the provider's env override.
    Cover: a normal session, a transcript from another project, a malformed
    record, a missing store and a secret that must be redacted.
12. **Update the docs.** Add the store path to the README's transcript list and
    the privacy boundary to `docs/privacy.md` if it changes what leaves the
    machine.

## What a review will ask

- Does the source ever read a transcript whose working directory is not this
  project or its worktrees?
- Can a malformed or unreadable store make the sync look empty instead of
  reporting an issue?
- Is any raw text able to reach a committed file without `clean`/`redact`?
- Does a second sync re-read the whole store, and does a changed digest rule
  have a `StampVersion` bump?
- Does the provider work with no network, no account and no new dependency?
- Is the Cloud-only case counted rather than hidden?

## Current sources

| Name | Store | Ownership signal |
| --- | --- | --- |
| `claude-code` | `~/.claude/projects/**/*.jsonl` | each record's `cwd` |
| `codex` | `~/.codex/sessions/**/*.jsonl` | `session_meta.cwd` |
| `freebuff` | Freebuff CLI chat files | recorded project path |
| `freebuff-desktop` | per-project `.freebuff/desktop-v2.db` | the project folder; Cloud threads counted only |
| `aider` | `<project>/.aider.chat.history.md` | the file lives in the project |
| `gemini` | `~/.gemini/tmp/<slug>/chats/*.jsonl` | `.project_root` or `projects.json` |

Cursor is not supported. Its store records no trustworthy working directory, so
it was never a source; support and the old rule target were removed in December
2026, and `lore init` deletes a managed block Lore previously wrote there.
