# Lore 1.0.0 release notes

Released 5 December 2026. Lore is a local, single-binary project memory for coding
agents: it keeps `AGENTS.md`, `wiki.md` and `index.md` current and gives each new
session the handoff, decisions and code map it needs.

## Highlights

- **A briefing instead of a log.** `wiki.md` starts with the newest handoff, then
  decisions, then the last five outcomes. Full session digests stay searchable in
  `.lore/journal.md`.
- **Every agent starts in the same place.** Claude Code hooks, the Freebuff MCP
  server, and managed instruction blocks for Codex, Gemini CLI, Copilot and
  Cursor all point at the same three files.
- **One reader per provider.** Claude Code, Codex, Freebuff CLI, Freebuff Desktop,
  Aider and Gemini CLI are read with project-ownership checks. Cursor receives
  the instruction block; its desktop store is deliberately not read because it
  records no working directory.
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

Windows: run `build/installer/LoreGo-Setup-1.0.0.exe`. It is a per-user install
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
  so ownership would be a guess. Lore still installs its rule file.
- **Clean-profile install and live menu interaction are human checks.** The
  isolated installed-package test covers the installer, CLI, archive and clean
  sync; the dashboard and tray checks are run against the installed build, but a
  fresh Windows profile could not be created on this host.
- `go test -race` was not run because this Windows host has no C compiler
  (CGO is disabled). The regular test suite, vet, formatting, JavaScript syntax
  check, installed package smoke test and GitHub Actions CI on Ubuntu, macOS and
  Windows pass.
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

- `gofmt -l cmd internal` is clean.
- `go vet ./...` passes.
- `go test -count=1 ./...` passes.
- GitHub Actions CI passes on Ubuntu, macOS and Windows for the release commit.
- `node --check internal/server/web/app.js` passes.
- `go build` produces both release binaries.
- `bin/test-installed-cli.ps1` builds an isolated installer, installs it into a
  temporary folder, exercises init, targets, hooks, status, doctor, handoff,
  search, archive export/import, a clean second sync and uninstall cleanup.
- The rebuilt package is installed under `%LOCALAPPDATA%\Programs\LoreGo`; its
  `lore.exe` hash is `d7dd82e4464df3ec0cef2d0e6658843c8365c5d45363580eaa1ed106956e5058`
  and its `lore-desktop.exe` hash is
  `57f379c5b4717249c852cfdccc853f65c2d6b562bea3597dba1717166c3ad63b`,
  both matching `build/release`. The installer hash is
  `4277276bed240121e645504d6f817ff02479caf8e108b141670bff86b2c46d31`.
- The installed dashboard attached a temporary project, served its assets,
  recorded a note and a handoff, refused a foreign origin with 403, and saved a
  note through the dashboard UI. The installed tray's **Open** command path
  focused the single Lore window and left the watcher running; its **Quit**
  command stopped the tray process and the loopback server. The pop-up menu
  itself was not pointer-clicked in this check.
- The installed CLI passed `lore init`, a clean `lore sync`, and `lore doctor`
  with every check OK in a fresh temporary project. On a deliberately failing
  project, `lore doctor --json` exits 1; `lore import --help` exits 0.
- With `.aider.chat.history.md` present as a directory, installed `lore sync`
  reported `aider transcript ... is not a file` instead of treating Aider as
  unused. With that file exclusively locked, two consecutive installed syncs
  both reported the read failure instead of caching the first into silence.
  A partly valid Gemini transcript and a malformed Freebuff chat are reported,
  and neither adds matched coverage.
- `internal/fsutil` covers `WritePrivate` content and its owner-only Unix mode.

## Release

Lore 1.0.0 is merged into `main` at commit `c2723e1` and tagged with the
annotated tag `v1.0.0` (tag object `d8c94aa`). The tag message includes
`Board: bh-6a424c4e`. The release commit passed CI on Ubuntu, macOS and
Windows, and the rebuilt installer is installed with hashes matching
`build/release`.

### Tag history

The first tag object `57a44c0` was created on release merge `f415f8b`. Its new
CI matrix failed on macOS and Windows, so it was never a valid release. Commit
`7f853be` fixed worktree path aliases, and `ae62904` with `c2723e1` made a
symlinked project root and new files relativize consistently. After a green
three-OS matrix, `v1.0.0` was replaced with tag object `d8c94aa` on `c2723e1`.
`75e71d2` was the intermediate green tag target; `dcda500` was its tag object.
The tag had no release assets, and moving it was preferable to publishing a
known-broken 1.0.0.
