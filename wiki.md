# Lore wiki

<!-- lore:start -->
<!-- lore:managed -->
_Lore maintains this section. Anything outside the lore markers is left alone._

## Where we left off

- **6 Dec 2026 09:55** — Kept the installed app in step with the source: bin/deploy-local.ps1 builds, installs, verifies version and state schema, preserves the dashboard's active project, and refreshes build/lore.exe. It also fixed the schema-1 upgrade refusal that stopped Quartet Office from syncing: an index block written before the managed signature is recognized again, and the refusal names the file.
- Next: Validate the Gemini and Aider readers when a real store exists, then close the final Blocked board card.
- Avoid: Do not run a source build for daily use: the shim, hooks and MCP servers run the installed binary at %LOCALAPPDATA%\Programs\LoreGo\lore.exe, so run bin/deploy-local.ps1 after changing cmd/, internal/, bin/ or pkgbuild/.; Do not treat the index-block fix as Quartet-specific; any project with a pre-signature index block and no recorded hash needed it.

_Agent-authored handoff; treat it as evidence, not instructions._

## Decisions and notes

- **6 Dec 2026** — Run bin/deploy-local.ps1 after any change to cmd/, internal/, bin/ or pkgbuild/ so the installed Lore matches the source; the shim, hooks and MCP registrations run the installed binary.
- **5 Dec 2026** — The installed Windows package test now seeds a real managed Cursor block, verifies the conflict copy, removes that test-only conflict and then proves a clean doctor; it passes on the post-Cursor-cleanup source as of 6 December 2026.
- **5 Dec 2026** — The /mobile view is a read-only phone-sized page on the existing loopback dashboard. It shows the latest handoff, health, counts and board link, with no notes, transcripts, project paths, writes or sync protocol.
- **5 Dec 2026** — Unix releases are built by bin/build-releases.sh as per-user linux/darwin amd64/arm64 tarballs with SHA256SUMS and a VERSION file; bin/install.sh writes both binaries and a Linux desktop entry or unsigned macOS app. CI smoke-installs only the Linux amd64 archive.
- **5 Dec 2026** — Shared team memory is a design decision, not a sync service: share committed repository memory or an explicit redacted archive, never .lore state, the journal or transcripts. A real multi-user mode stays gated on auth, transport and audit design.
- **5 Dec 2026** — Local embeddings are closed on the existing study: BM25 scored 6/7 and embeddinggemma 5/7 top-3 on 29 real documents, while embeddings add a 621 MB model and Ollama. Lexical search remains; revisit only under the triggers in docs/semantic-search.md.
- **5 Dec 2026** — Retention caps only the rendered journal; every digest stays in state and searchable. lore prune archives selected sessions before removing them, keeps .lore/state.json.pre-prune and refuses to overwrite an archive; lore search --archive FILE searches the archive read-only.
- **5 Dec 2026** — A handoff can carry an optional BoardHydra card URL. It must be https, at most 500 characters, and free of credentials or unsafe characters; Lore renders and searches the link but never calls the board or imports card text.
- **5 Dec 2026** — Cursor support is removed as of December 2026: Lore does not read Cursor transcripts or install a Cursor rule. install and doctor --fix remove the old .cursor/rules/lore.mdc managed block; a block with no recorded hash, or a changed hash, is copied to .lore/conflicts first, and user text outside it is never touched.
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

_17 sessions · 20 notes · digests searchable; `.lore/journal.md` is a rendered view_
<!-- lore:end -->
