# Lore wiki

<!-- lore:start -->
_Lore maintains this section. Anything outside the lore markers is left alone._

## Decisions and notes

- **29 Nov 2026** — Recent sessions link to the first commit after them that touched their files, and lore_context mode=recent reports where the last work left off.
- **29 Nov 2026** — Freebuff Cloud chats are counted and reported in the dashboard, status and wiki.md instead of silently missing; no local transcript exists for them.
- **29 Nov 2026** — Stored session digests are never truncated: file stamps mean a dropped digest could never be re-read, so only rendering is capped.
- **29 Nov 2026** — Sync takes .lore/sync.lock because the watcher, Claude hooks, the MCP server and the dashboard all write the same state; a second writer returns Skipped instead of racing.
- **29 Nov 2026** — Session digests are redacted before they reach wiki.md, which is committed while the provider transcript is not.
- **29 Nov 2026** — Lore reads Freebuff Desktop sessions from the per-project .freebuff/desktop-v2.db (and the older ~/.config/freebuff-desktop store) with a read-only copy of the SQLite file and its WAL. Only locally executed threads have messages; Cloud chats keep a thread row with no transcript, so the Quartet Office chats on Desktop 0.0.204 still cannot be captured.
- **29 Nov 2026** — Desktop launches run lore desktop --tray: the window can be closed and Lore keeps watching from the notification area, whose Open Lore item (or another shortcut click) focuses the existing window instead of stacking a new one.

## Recent sessions

- 22 Nov 2026 19:01 · codex · audit this entire project. what could we do better. what is redundant. what can we combin…
- 22 Nov 2026 15:39 · codex · in the function index when selecting a frontier model like codex, the model area should b…
- 22 Nov 2026 11:38 · codex · how can we make lore smarter, better and faster. give me a detailed plan
- 22 Nov 2026 06:21 · codex · bump the version, rebuild local, commit merge push update readme on gh
- 22 Nov 2026 05:26 · codex · inspect the boardhydra code (desktop/boardhydra) READ ONLY. and return a plan of things t…

_1 chat(s) ran in Freebuff Cloud and have no local transcript, so they cannot be captured here. Use a local/BYOK model for chats Lore should keep._

_17 sessions · 7 notes · full digests in `.lore/journal.md`_
<!-- lore:end -->
