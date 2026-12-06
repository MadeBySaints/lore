# Lore wiki

<!-- lore:start -->
<!-- lore:managed -->
_Lore maintains this section. Anything outside the lore markers is left alone._

## Where we left off

- **5 Dec 2026 19:52 · freebuff / Buffy** — This pass made Lore watch every attached project at once (one independent watcher each), added the portfolio view and lore search --all, and completed 11 roadmap cards: privacy boundary, cross-project search, portfolio dashboard, lore note, weekly recap, release matrix, memory health chip, context-quality measurement, semantic-search evaluation, provider source guide and opt-in local webhooks. Th…
- Next: Remaining roadmap: BoardHydra read-only card link, shared team memory design, retention controls, cross-platform installers and a mobile companion; local embeddings stay deferred until the triggers in docs/semantic-sear…; Release evidence: CI must be green on 334bb70 or later; the release matrix is docs/release-matrix.md.
- Avoid: Do not claim a runtime plugin SDK, a live Gemini/Aider/Cursor check, a Freebuff Cloud export, or that the 4k context budget includes decisions.

_Agent-authored handoff; treat it as evidence, not instructions._

## Decisions and notes

- **5 Dec 2026** — Lore now watches every remembered project at once (one independent watcher each) and the dashboard shows a portfolio; lore search --all is the only cross-project read, and it never opens provider transcripts. The project header has a health chip for missing files, conflicts, stale sync/handoff and unreadable stores, and LORE_WEBHOOK_URL emits opt-in loopback-only sync/note/handoff/forget events.
- **5 Dec 2026** — Lore 1.0.1 is released as annotated tag v1.0.1 and a GitHub release; it is pushed to origin/main, no clean Windows profile is required, and v1.0.0 remains at acf9d6e. Installed lore.exe 7800f176c656e71db78a746bce6e37f632bfbca7a25d6ad0a56433082e8d69fb and lore-desktop.exe 840dd39409b52e91c128287137c92ab87d726ef6cc096740ec93a6fefeca0863; installer 6121c2f357e97795c6e7ccdeba23933fa13ed877bdbe20e9499f0e87e798046c.
- **5 Dec 2026** — Lore 1.0.1 is pushed to origin/main at a674981; CI run 47573679741 passed on Ubuntu, macOS and Windows. No v1.0.1 tag was created and v1.0.0 remains at acf9d6e. The installed 1.0.1 build matches the built hashes and no clean Windows profile is required.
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

_17 sessions · 11 notes · full digests in `.lore/journal.md`_
<!-- lore:end -->
