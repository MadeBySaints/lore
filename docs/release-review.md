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

- A clean Windows profile is not required. The 1.0.1 installer upgrades the
  current per-user install in place, and the user confirmed the non-clean
  profile installs successfully. The isolated installer test still installs into
  a temporary folder for repeatable coverage.
- `go test -race` is unavailable because this host has no C compiler and CGO is
  disabled.
- Aider and Gemini are covered by temporary fixtures, not every real store
  variant. Gemini slash-command and subagent records remain a real-store check.
- Freebuff Cloud has no local export path and Freebuff CLI keys its store by
  folder name. These are documented limits, not silent empty stores. Cursor was
  never a source because its store records no working directory; support and its
  rule target were removed in December 2026.
- A shortcut that requests the tray cannot add an icon to a dashboard already
  running without `--tray`; README now says to close it and reopen from the
  shortcut.
- The tray smoke test posts `WM_COMMAND` directly. It verifies the Open and Quit
  handlers and the resulting process state, not the rendered pop-up menu or a
  pointer click.

## Verification

- `gofmt`: clean on the committed LF Go blobs; the Windows checkout uses CRLF,
  so a worktree `gofmt -l` is not meaningful.
- `go vet ./...`: passes.
- `go test -count=1 ./...`: passes.
- GitHub Actions CI on Ubuntu, macOS and Windows: passed for the 1.0.0
  release-record commit (`acf9d6e`; source `d98e00b`) and for the pushed 1.0.1
  commit (`a674981`, run
  [47573679741](https://github.com/MadeBySaints/lore/actions/runs/47573679741)).
- `node --check internal/server/web/app.js`: passes.
- `git diff --check`: passes.
- `internal/fsutil` covers `WritePrivate` content and its owner-only Unix mode.
- `bin/test-installed-cli.ps1`: PASS on the current post-Cursor-cleanup source
  (re-run 6 December 2026), including the isolated installer, three instruction
  targets, a hand-edited legacy Cursor block preserved and removed, Claude
  hooks, both MCP registrations, status, doctor, handoff, search, JSON, archive
  notes/handoffs/session, a clean second sync, uninstall cleanup and memory
  preservation.
- Installed clean temporary project: `lore init`, `lore sync`, `lore doctor` all
  reports OK.
- Installed dashboard and tray checks were run against the previous 1.0.0
  build: attach, watcher, note, handoff, assets, foreign origin 403, UI note
  save, tray Open command focusing the single Lore window, and tray Quit command
  stopping the loopback server. The version-only 1.0.1 patch did not rerun them.
- Installed failure paths: `lore doctor --json` exits 1 on a failing project;
  `lore import --help` exits 0; `lore export` writes the archive; an Aider
  history path that is a directory is reported, not silently skipped, and two
  consecutive installed syncs while that file was exclusively locked both
  reported the read failure. A partly valid Gemini transcript and a malformed
  Freebuff chat are reported and do not add matched coverage.

The 1.0.1 installer is `build/installer/LoreGo-Setup-1.0.1.exe`
(hash `6121c2f357e97795c6e7ccdeba23933fa13ed877bdbe20e9499f0e87e798046c`).
`build/release` has `lore.exe`
`7800f176c656e71db78a746bce6e37f632bfbca7a25d6ad0a56433082e8d69fb` and
`lore-desktop.exe`
`840dd39409b52e91c128287137c92ab87d726ef6cc096740ec93a6fefeca0863`. The
installed copy matches both hashes and reports `Lore 1.0.1`; `lore doctor`
exits 0 with preserved-block warnings only, and the isolated installed-package
test passes on the final source. The in-place upgrade completed without a clean
Windows profile. The 1.0.1 patch is released as tag `v1.0.1`; Lore 1.0.0 remains
merged into `main` and tagged with annotated tag `v1.0.0`; the tag message
includes `Board: bh-6a424c4e`. The release source is `d98e00b`. The initial tag
`57a44c0` on `f415f8b` failed the new macOS/Windows CI matrix; after the path
fixes in `7f853be`, `ae62904`, `c2723e1`, `916fbff` and `d98e00b`, the tag was
replaced through `dcda500` on `75e71d2` and `d8c94aa` on `c2723e1` to the final
record.
