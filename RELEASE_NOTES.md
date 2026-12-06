# Lore 1.0.1 release notes

Released 5 December 2026. Lore 1.0.1 is a patch rebuild of 1.0.0: it carries the
same memory engine and the cross-platform path fixes, with a version bump so an
existing install upgrades in place. Lore is a local, single-binary project memory
for coding agents: it keeps `AGENTS.md`, `wiki.md` and `index.md` current and
gives each new session the handoff, decisions and code map it needs.

> **Later changes.** This page describes 1.0.1. Builds after 5 December 2026
> removed Cursor integration (including the rule file), write state schema 3 with
> journal retention and `lore prune`, render an optional read-only BoardHydra
> card link in handoffs, search pruned archives with
> `lore search --archive FILE`, add the `/mobile` view, and ship macOS/Linux
> archives with `bin/install.sh`. Treat the Cursor and schema lines below as
> 1.0.1 history, not the current behavior.

## Highlights

- **A briefing instead of a log.** `wiki.md` starts with the newest handoff, then
  decisions, then the last five outcomes. In 1.0.1, full session digests were
  rendered into `.lore/journal.md` and stayed searchable there.
- **Every agent starts in the same place.** Claude Code hooks, the Freebuff MCP
  server, and managed instruction blocks for Codex, Gemini CLI and Copilot all
  pointed at the same three files. Cursor support was removed in a later build.
- **One reader per provider.** Claude Code, Codex, Freebuff CLI, Freebuff Desktop,
  Aider and Gemini CLI are read with project-ownership checks. Cursor was not a
  reader; its desktop store records no working directory.
- **A code map that stays useful.** `index.md` records package purposes, entry
  points, commands, tests, git context, layout and recent files. Recent sessions
  link to the commit that landed their files.
- **Recovery built in.** Versioned state refuses a newer schema, keeps a
  migration backup, and preserves a hand-edited managed block in
  `.lore/conflicts/` before replacing it. Forget tombstones stop a changed
  transcript from resurrecting a removed session.
- **Portable memory.** `lore export` and `lore import` move notes, handoffs and
  session digests in a versioned, redacted archive. Import is additive, takes the
  project lock, and keeps `.lore/state.json.pre-import` before changing state.
- **Dashboard and tray.** `lore desktop` serves the embedded dashboard on
  `127.0.0.1`, accepts notes and handoffs, and runs the silent watcher. `--tray`
  keeps it running in the notification area with **Open Lore** and **Quit Lore**.
- **Local by default.** No account and no network calls. Credentials are
  redacted before text reaches a committed file; the dashboard refuses
  cross-origin writes; Freebuff Desktop is read from a copied, read-only SQLite
  file.

## Install

Windows: run `build/installer/LoreGo-Setup-1.0.1.exe`. It is a per-user install
under `%LOCALAPPDATA%\Programs\LoreGo`, adds Start menu and desktop shortcuts and
an Add/Remove Programs entry, and does not touch a 0.8 `Programs\Lore` install.
The installer and binaries in this build are not code-signed.

From source:

```sh
go test ./...
go build -o build/lore ./cmd/lore
```

`bin/package-go-windows.ps1` rebuilds the Windows installer and needs Go 1.23+
and Inno Setup 6.

## Upgrade and compatibility

- Existing projects migrate from state schema 1 to schema 2 on first load. The
  original state is copied to `.lore/state.json.bak` before the first rewrite; a
  state written by a newer Lore is refused rather than overwritten.
- A project with an older memory bank is repaired by `lore init` or
  `lore doctor --fix`. Only text between the lore markers is rewritten.
- Archives from this build use `lore-memory` schema 1. A newer archive schema is
  refused with an upgrade message.
- The Windows build is the packaged target. Other platforms can build from source
  with Go 1.23+.

## Known limitations

- **Freebuff Cloud chats cannot be captured.** Their transcript is server-side
  and there is no export API. Lore counts them and shows that they are missing
  instead of treating the project as empty.
- **Freebuff CLI stores are keyed by folder name.** Two projects with the same
  leaf name can share a store, so Lore cannot distinguish those chats.
- **Aider and Gemini readers are fixture-tested, not yet validated against every
  real store variant.** In particular, Gemini slash-command and subagent records
  should be checked against a real store before changing that reader.
- **Cursor transcripts are not read.** Cursor's store has no working directory,
  so ownership would be a guess. 1.0.1 also installed a Cursor rule file; later
  builds remove that managed block during install and `doctor --fix`.
- **A clean Windows profile is not required.** The installer upgrades the
  current per-user install in place; the clean-profile check was removed from
  the release gate after a successful in-place install. Live menu interaction is
  still a human check; the isolated installed-package test covers the installer,
  CLI, archive and clean sync.
- `go test -race` was not run because this Windows host has no C compiler
  (CGO is disabled). The regular test suite, vet, formatting, JavaScript syntax
  check and installed package smoke test pass on 1.0.1; GitHub Actions CI
  passed on Ubuntu, macOS and Windows for the 1.0.0 release source.
- The package was reviewed before release. The review found and this build fixes
  first-install marker-prose replacement, duplicate blocks after a bare managed
  pair, unmatched-marker appends, `doctor --json` success on a failing report,
  HTTP 200 on failed dashboard writes, world-readable exports on Unix, silent
    unreadable Aider, Gemini and Freebuff stores, inaccurate Gemini matched
  coverage, a tray message loop that could migrate off its window thread,
  leading and trailing whitespace being stripped from git paths, symlinked or
  short worktree paths being missed on macOS and Windows, unchecked
  substitutions in the installed-package test, `lore import --help`, and
  dashboard refresh dropping a note being typed. The review record is in
  [`docs/release-review.md`](docs/release-review.md).

## Verification for this build

- `gofmt` is clean on the committed LF Go blobs. The Windows checkout uses
  CRLF, so a worktree `gofmt -l` is not a meaningful check here.
- `go vet ./...` passes.
- `go test -count=1 ./...` passes.
- GitHub Actions CI passed on Ubuntu, macOS and Windows for the 1.0.0
  release-record commit (`acf9d6e`; source `d98e00b`) and for the 1.0.1 push at
  `a674981` (run [47573679741](https://github.com/MadeBySaints/lore/actions/runs/47573679741)).
- `node --check internal/server/web/app.js` passes.
- `go build` produces both release binaries.
- `bin/test-installed-cli.ps1` builds an isolated installer, installs it into a
  temporary folder, exercises init, targets, hooks, status, doctor, handoff,
  search, archive export/import, a clean second sync and uninstall cleanup.
- The final binaries are in `build/release`: `lore.exe`
  `7800f176c656e71db78a746bce6e37f632bfbca7a25d6ad0a56433082e8d69fb`,
  `lore-desktop.exe`
  `840dd39409b52e91c128287137c92ab87d726ef6cc096740ec93a6fefeca0863`.
  The installer hash is
  `6121c2f357e97795c6e7ccdeba23933fa13ed877bdbe20e9499f0e87e798046c`.
- The installed 1.0.1 copy matches both hashes and reports `Lore 1.0.1`.
  `lore doctor` exits 0 with preserved-block warnings only; the isolated
  installed-package test passes on the final source. A clean Windows profile was
  not needed.
- The previous installed build's dashboard attached a temporary project,
  served its assets, recorded a note and a handoff, refused a foreign origin
  with 403, and saved a note through the dashboard UI. Its tray **Open** command
  path focused the single Lore window and left the watcher running; **Quit**
  stopped the tray process and the loopback server. The pop-up menu itself was
  not pointer-clicked in this check.
- The previous build's full init/targets/hooks/archive flow passed, and the
  isolated installed-package test reran PASS on the final source. On a
  deliberately failing project, `lore doctor --json` exits 1; `lore import
  --help` exits 0.
- With `.aider.chat.history.md` present as a directory, its `lore sync`
  reported `aider transcript ... is not a file` instead of treating Aider as
  unused. With that file exclusively locked, two consecutive installed syncs
  both reported the read failure instead of caching the first into silence.
  A partly valid Gemini transcript and a malformed Freebuff chat are reported,
  and neither adds matched coverage.
- `internal/fsutil` covers `WritePrivate` content and its owner-only Unix mode.

## Release

### 1.0.1 patch build

Version 1.0.1 is built from the final 1.0.0 source and installed over the
existing per-user install. No clean Windows profile is needed. The patch is
pushed to `origin/main` and released as `v1.0.1`; `v1.0.0` remains unchanged.

### 1.0.0 release

Lore 1.0.0 is merged into `main` and tagged with the annotated tag `v1.0.0`
on the commit carrying this release record. The tag message includes
`Board: bh-6a424c4e`. The release source is `d98e00b`; it passed CI on Ubuntu,
macOS and Windows.

### Tag history

The first tag object `57a44c0` was created on release merge `f415f8b`. Its new
CI matrix failed on macOS and Windows, so it was never a valid release. Commit
`7f853be` fixed worktree path aliases; `ae62904` and `c2723e1` made symlinked
roots and new files relativize; `916fbff` rejected symlink escapes and used the
resolved root for Desktop paths; `d98e00b` resolved relative file targets.
After a green three-OS matrix, `v1.0.0` was replaced; `dcda500` on `75e71d2`
and `d8c94aa` on `c2723e1` were intermediate targets. The final tag is on this
release-record commit. The tag had no release assets, and moving it was
preferable to publishing a known-broken 1.0.0.
