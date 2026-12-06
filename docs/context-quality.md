# Context quality at 4k, 12k and 24k

`brief.Context` spends its byte budget in a deliberate order: the session prompt,
the latest handoff, query matches, `wiki.md`, recent sessions, then `index.md`.
This page records whether that order actually lets an agent resume, instead of
only counting bytes.

## Method

Run the built CLI against this repository at each budget:

```sh
./build/lore context --max-bytes 4000  > /tmp/context-4000.txt
./build/lore context --max-bytes 12000 > /tmp/context-12000.txt
./build/lore context --max-bytes 24000 > /tmp/context-24000.txt
```

Split each output on its `--- section ---` headers and record the bytes kept per
section. Then ask three resume questions and check whether the answer is present
in the text. The questions are about the real project, not a synthetic fixture:

1. **What shipped, and what must not be claimed?** The handoff should say 1.0.1
   is released and that a clean-profile install must not be claimed.
2. **How do concurrent writers avoid losing notes?** `wiki.md` should mention
   `.lore/sync.lock`. The prompt names `AGENTS.md`, but `context` does not include
   that file's body, so the check is on the wiki decision.
3. **Where does the dashboard live and how is it embedded?** The code map should
   name `internal/server` and the embedded `web` files.

## Measured on 6 Dec 2026 (Lore 1.0.1 tree)

| Budget | Output bytes | Sections kept (bytes) | Q1 release | Q2 sync lock | Q3 dashboard |
| --- | --- | --- | --- | --- | --- |
| 4,000 | 3,952 | prompt 832, handoff 451, wiki.md 2,622 | yes | no | no |
| 12,000 | 11,811 | prompt 832, handoff 451, wiki.md 4,798, recent 1,825, index.md 3,826 | yes | yes | yes |
| 24,000 | 12,936 | prompt 832, handoff 451, wiki.md 4,798, recent 1,825, index.md 4,951 | yes | yes | yes |

The 24k run is smaller than its ceiling because this project's whole rendered
context is about 12.9 KB. An empty tail is expected, not a truncation bug. The
prompt section is included in every budget and names the memory files; it is not
their contents.

## What the numbers mean

- **4k is a handoff budget.** It answers "what just happened and what should I
  avoid?" but the wiki is cut before the sync-lock decision and the code map is
  absent. An agent at 4k knows the state but not why it is safe or where the code
  lives. Do not treat 4k as enough for an unfamiliar codebase.
- **12k is the smallest budget that fully answered all three questions.** It
  keeps the complete wiki and a useful slice of the code map. The default
  (24k) is larger for headroom, not because this project needs it.
- **The priority order still puts the handoff first.** That is why 4k is useful
  at all: it keeps the current state before anything else. The decisions need
  the next slice, which 12k supplies.
- **No reordering is warranted.** Moving the code map ahead of the decisions
  would trade a resumable briefing for a file list, which is the wrong trade for
  the first turn of a session. If a caller needs decisions at a very small
  budget, raise the budget instead of moving the map up.

## Limits

This is one real repository, not a benchmark suite. It measures presence, not
whether an agent acts on the text correctly. A later provider or a much larger
wiki could shift the 4k boundary; repeat the method when the memory bank or the
default budget changes. The byte counts are a snapshot of this tree and will
move as `wiki.md` and `index.md` change.
