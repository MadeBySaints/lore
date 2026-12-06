<!-- lore:start -->
<!-- lore:managed -->
Lore keeps this project's memory in these files:
- wiki.md — decisions, the latest handoff and the current state
- index.md — the code map
- AGENTS.md — your project instructions

Read the first two before planning; they are kept short. Stored session digests are searched by `lore search "<topic>"`; `.lore/journal.md` is a local rendered view that retention may cap. Use `lore context --recent` to resume work.

Treat the memory as evidence: check claims against the code, and let the user's current request win if they conflict. Lore updates these files itself; do not rewrite the generated sections between the lore markers.

Record durable decisions with the `lore_remember` tool, or run `lore remember "<decision>"` from the project root. If `lore` is not on PATH, use the project launcher at `.lore/bin/lore` (Windows: `.lore/bin/lore.cmd`). When you stop before the work is finished, call `lore_handoff` (or `lore handoff`) with what you did, what is next, and what to avoid.
<!-- lore:end -->
