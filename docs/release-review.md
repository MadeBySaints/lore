# Lore 1.0 release review

Reviewed 5 December 2026. Scope: the full `main...briefing` diff, plus the
release build and installed package. The release diff was 273 files, 14,991
insertions and 19,451 deletions; this record also covers the fixes and evidence
added by the review itself. The review was read-only before fixes; the fixes
below are now on `main`.

## Fixed in this pass

| Finding | Fix and regression |
| --- | --- |
| `lore init` replaced marker-looking prose in `CLAUDE.md`, `GEMINI.md` and the other instruction targets when the target had no stored hash. | `internal/harness` now preserves the old block as a conflict whenever it differs, including a first install with no hash. `TestInstructionTargetMarkerProseIsPreservedOnFirstInstall`. |
| A bare managed marker pair in `AGENTS.md` was appended to instead of recovered, producing two blocks. | `internal/engine` detects one bare pair for a known target, preserves it as a conflict, and replaces it. `TestSyncRecoversABareManagedBlockWithoutDuplicatingMarkers`. |
| An unmatched start marker in a managed file was appended to, worsening the corruption. | `bank.setBlock` now refuses an unmatched managed marker and leaves the file untouched. `TestSetBlockRefusesAnUnmatchedManagedMarker`. |
| `lore doctor --json` printed a failing report but exited 0. | JSON mode now exits 1 when the report is not OK. Verified against the installed binary on a bare project. |
| Failed dashboard attach, note and sync writes returned HTTP 200 with an `error` body. | They now return a real 500. `TestHandoffAPIReportsInvalidAndFailedWrites` covers a failed note and sync. |
| `lore export` wrote a sensitive archive world-readable on Unix. | Added `fsutil.WritePrivate` and used it for archive output. Windows has no Unix mode bits, so this is a best-effort guard there. |
| An existing but unreadable Aider or Gemini store looked like an absent optional store. | Aider's history path is now visited like every other transcript: a stat failure is reported, a non-file path is reported, and only a missing history stays silent. Gemini reports open and decode errors as a diagnostic without counting matched coverage. `TestAiderReportsANonFileHistory` and `TestGeminiReportsMalformedTranscriptAndDoesNotCountItAsMatched`. |
| A transcript whose read failed was still stamped, so the next sync skipped it and the diagnostic vanished. | Failed transcript reads are not cached. Aider, Gemini and Freebuff retry on every sync until readable, and matched coverage is recorded only after a parse succeeds. `TestAiderLockedHistoryIsRetried`, the two-sync malformed Gemini test and the Freebuff invalid-JSON test cover it. |
| Gemini recorded `matched` coverage before parsing, so an empty or malformed file looked read. | `coverMatched` runs only after a session produces records. Existing Gemini and Aider ownership tests still pass. |
| Project discovery stripped leading and trailing whitespace from git paths. | Exact `git ls-files -z` paths are no longer trimmed in `internal/project/gitmap.go` and `scan.go`. |
| A worktree session was dropped on macOS and Windows CI because git reported the worktree's real path while the transcript recorded a symlinked or short temp path. | `canonicalPath` resolves both sides before matching, and the worktree test prints the root, worktree and git list when it fails. The new GitHub Actions matrix passes on Ubuntu, macOS and Windows. |
| A symlinked project root could own a session but drop its changed/read files because `relPath` used the unresolved root, and a new file that did not exist yet could not be resolved through its parent. | `owns` uses the resolved root for matching, `relPath` resolves the nearest existing ancestor and keeps the missing tail, and `TestSymlinkedProjectRootMatchesAndRelativizesFiles` covers an existing and a new file. |
| A symlinked folder inside the project that pointed outside was accepted as owned while `relPath` rejected its files, so a session could be captured with an empty file list. | `owns` canonicalizes before containment, and the symlink-root test also checks that an escaping folder is rejected. |
| A relative tool path could traverse a symlink inside the project and be recorded as a project file even though its target was outside. | `relPath` resolves every target against the canonical root and rejects anything outside; the symlink test covers `escape/secret.go`. |
| The worktree test turned any git setup error into a skip, silently removing its coverage. | Only a missing git executable skips; git command failures now fail the test. |
| The installed-package test did not assert that its AppId, source and section substitutions succeeded. | `bin/test-installed-cli.ps1` now fails if the production AppId or release paths survive, or if the generated test paths, `[Icons]` removal or `[Run]` removal did not apply. The isolated test passes. |
| `lore import --help` treated `--help` as an archive path. | The manual parser prints usage and exits 0. Verified against the installed binary. |
| The dashboard's Handoff save had no network-error feedback, the dialog had no dialog semantics or Escape close, and the 15-second status refresh rebuilt the composer and dropped a note being typed. | Added error feedback, dialog semantics, Escape/focus return, and draft/focus preservation across refresh. Checked in the installed dashboard: a note saved through the UI. |
| The tray's Win32 message loop was not pinned to its window-owning thread, so Open and Quit could silently not be delivered. | `tray.Run` now calls `runtime.LockOSThread`, keeping the hidden tray window and its `GetMessage` queue on one thread. |
| The 1.0 release notes were absent. | Added `RELEASE_NOTES.md` and linked it from the README. |

## Recorded, not fixed

- A clean Windows-profile install cannot be created on this host. The isolated
  installer test installs into a temporary folder, but it is not a new Windows
  user profile.
- `go test -race` is unavailable because this host has no C compiler and CGO is
  disabled.
- Aider and Gemini are covered by temporary fixtures, not every real store
  variant. Gemini slash-command and subagent records remain a real-store check.
- Freebuff Cloud has no local export path, Freebuff CLI keys its store by folder
  name, and Cursor records no working directory. These are documented limits,
  not silent empty stores.
- A shortcut that requests the tray cannot add an icon to a dashboard already
  running without `--tray`; README now says to close it and reopen from the
  shortcut.
- The tray smoke test posts `WM_COMMAND` directly. It verifies the Open and Quit
  handlers and the resulting process state, not the rendered pop-up menu or a
  pointer click.

## Verification

- `gofmt -l cmd internal`: clean.
- `go vet ./...`: passes.
- `go test -count=1 ./...`: passes.
- GitHub Actions CI on Ubuntu, macOS and Windows: passes for the release commit.
- `node --check internal/server/web/app.js`: passes.
- `git diff --check`: passes.
- `internal/fsutil` covers `WritePrivate` content and its owner-only Unix mode.
- `bin/test-installed-cli.ps1`: PASS on the final source, including the
  isolated installer, instruction targets, Claude hooks, both MCP
  registrations, status, doctor, handoff, search, JSON, archive
  notes/handoffs/session, a clean second sync, uninstall cleanup and memory
  preservation.
- Installed clean temporary project: `lore init`, `lore sync`, `lore doctor` all
  reports OK.
- Installed dashboard and tray: attach, watcher, note, handoff, assets, foreign
  origin 403, UI note save, tray Open command focusing the single Lore window,
  and tray Quit command stopping the loopback server.
- Installed failure paths: `lore doctor --json` exits 1 on a failing project;
  `lore import --help` exits 0; `lore export` writes the archive; an Aider
  history path that is a directory is reported, not silently skipped, and two
  consecutive installed syncs while that file was exclusively locked both
  reported the read failure. A partly valid Gemini transcript and a malformed
  Freebuff chat are reported and do not add matched coverage.

The final installer is `build/installer/LoreGo-Setup-1.0.0.exe`
(hash `73f0b4df4418837705422d415caa3dfed934e3421282ecfc0cad9303e14c7b45`).
`build/release` has `lore.exe`
`3a8a476c856410f3b9a78ae95c7d3c957eaa7b18a01f5fcbf9acfd773ea7ec9b` and
`lore-desktop.exe`
`81258e36c2a066042987b72c904f2da7886421d0217e23d26ec6b16822db463f`. The
local installed copy is the previous build
(`d7dd82e4464df3ec0cef2d0e6658843c8365c5d45363580eaa1ed106956e5058` /
`57f379c5b4717249c852cfdccc853f65c2d6b562bea3597dba1717166c3ad63b`)
because a Lore tray process was running during packaging; the isolated
installed-package test passes on the final source. Lore 1.0.0 is merged into
`main` and tagged with annotated tag `v1.0.0` on the release-record commit;
the tag message includes `Board: bh-6a424c4e`. The release source is `d98e00b`.
The initial tag `57a44c0` on `f415f8b` failed the new macOS/Windows CI matrix;
after the path fixes in `7f853be`, `ae62904`, `c2723e1`, `916fbff` and `d98e00b`,
the tag was replaced through `dcda500` on `75e71d2` and `d8c94aa` on
`c2723e1` to the final record.
