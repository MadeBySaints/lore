# Lore 1.0 release review

Reviewed 5 December 2026. Scope: the full `main...briefing` diff, plus the
release build and installed package. At review start the diff was 60 files,
6,428 insertions and 453 deletions; this record also covers the fixes and
evidence added by the review itself. The review was read-only before fixes; the
fixes below are now on `briefing`.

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
- `node --check internal/server/web/app.js`: passes.
- `git diff --check`: passes.
- `internal/fsutil` covers `WritePrivate` content and its owner-only Unix mode.
- `bin/test-installed-cli.ps1`: PASS, including the isolated installer,
  instruction targets, Claude hooks, both MCP registrations, status, doctor,
  handoff, search, JSON, archive notes/handoffs/session, a clean second sync,
  uninstall cleanup and memory preservation.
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

The reviewed build is installed from `build/installer/LoreGo-Setup-1.0.0.exe`;
both installed hashes match `build/release`. Nothing was merged, pushed or
tagged.
