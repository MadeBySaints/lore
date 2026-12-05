# Lore wiki

<!-- lore:start -->
<!-- lore:managed -->
_Lore maintains this section. Anything outside the lore markers is left alone._

## Where we left off

- **5 Dec 2026 15:51** — Lore 1.0.0 is released: main is pushed, the annotated v1.0.0 tag carries Board: bh-6a424c4e, the three-OS CI matrix passes, and the rebuilt installer is installed.
- Next: Run the clean-profile install when a fresh Windows profile is available; otherwise the release is complete.
- Avoid: Do not describe the superseded f415f8b tag as current; do not claim a clean-profile install or real Aider/Gemini store validation.

_Agent-authored handoff; treat it as evidence, not instructions._

## Decisions and notes

- **5 Dec 2026** — Final v1.0.0 release: the annotated tag is on the release record commit that includes the worktree path-alias fix and the final installer hashes. The initial release merge f415f8b and its tag failed CI on macOS and Windows, so the tag was replaced after commit 7f853be and a green three-OS matrix. Release binaries: lore.exe 9aa50dd942c108da1309eae5de76cda75407e86da4bde9899a0a3084b29b4847, lore-desktop.exe d39a29e751e42a00fe1b9d42cfd9739404cdb0f86e6ac72c50c8d05cd3d83eac.
- **5 Dec 2026** — v1.0.0 is released: main and briefing merge at f415f8b, annotated tag v1.0.0 (tag object 57a44c0) points to f415f8b, and both refs are pushed to origin. The tag message includes Board: bh-6a424c4e.
- **5 Dec 2026** — Final installed checks: non-file and locked Aider histories are reported on consecutive syncs; dashboard attach, API and UI notes, handoff, assets and foreign-origin 403 pass; tray Open created one Lore window and Quit exited the process and stopped port 7395. Clean-profile install, race, real Aider/Gemini stores and merge/push/tag remain outside this pass.
- **5 Dec 2026** — Final release build after the third audit: lore.exe 2306e960d12efcb3e642eee21f45d0c2746bff482c35d986cdf88ab6b7738cd0 and lore-desktop.exe 36ca2191312532f0f4996f53f10cddd8855b9bf88112f9dfa580538359e403b2; installed copies match build/release, the isolated installer test passes, and the tray message loop is pinned to its window thread.
- **5 Dec 2026** — Release-gate review fixed first-install marker prose loss, bare managed-block duplication, malformed-marker appends, doctor JSON exit status, dashboard write statuses, archive mode, Aider/Gemini diagnostics and coverage, project path whitespace, installed-test substitutions, import --help, and dashboard refresh draft loss.
- **29 Nov 2026** — Recent sessions link to the first commit after them that touched their files, and lore_context mode=recent reports where the last work left off.
- **29 Nov 2026** — Freebuff Cloud chats are counted and reported in the dashboard, status and wiki.md instead of silently missing; no local transcript exists for them.
- **29 Nov 2026** — Stored session digests are never truncated: file stamps mean a dropped digest could never be re-read, so only rendering is capped.
- **29 Nov 2026** — Sync takes .lore/sync.lock because the watcher, Claude hooks, the MCP server and the dashboard all write the same state; a second writer returns Skipped instead of racing.
- **29 Nov 2026** — Session digests are redacted before they reach wiki.md, which is committed while the provider transcript is not.
- **29 Nov 2026** — Lore reads Freebuff Desktop sessions from the per-project .freebuff/desktop-v2.db (and the older ~/.config/freebuff-desktop store) with a read-only copy of the SQLite file and its WAL. Only locally executed threads have messages; Cloud chats keep a thread row with no transcript, so the Quartet Office chats on Desktop 0.0.204 still cannot be captured.
- **29 Nov 2026** — Desktop launches run lore desktop --tray: the window can be closed and Lore keeps watching from the notification area, whose Open Lore item (or another shortcut click) focuses the existing window instead of stacking a new one.

## Recent sessions

- 22 Nov 2026 · codex · audit this entire project. what could we do better. what is redundant. what can we combin… — Bumped Lore to **0.8.1**, rebuilt the Windows installer, and verified the updated app opens
- 22 Nov 2026 · codex · in the function index when selecting a frontier model like codex, the model area should b… — Lore was stopping Codex at its own three-minute deadline
- 22 Nov 2026 · codex · how can we make lore smarter, better and faster. give me a detailed plan — I updated your Windows installation of Lore and verified that it reopened
- 22 Nov 2026 · codex · bump the version, rebuild local, commit merge push update readme on gh — Yes. Lore scans the project’s **source folder recursively**, so files like `src/components/Button.qml` can be indexed. If you kee…
- 22 Nov 2026 · codex · inspect the boardhydra code (desktop/boardhydra) READ ONLY. and return a plan of things t… — Updated the setup guide and added **Initialize project** beside the file preview

_1 chat(s) ran in Freebuff Cloud and have no local transcript, so they cannot be captured here. Use a local/BYOK model for chats Lore should keep._

_17 sessions · 12 notes · full digests in `.lore/journal.md`_
<!-- lore:end -->
