# Evaluate local semantic search

**Decision: keep keyword search for 1.0.x.** Local embeddings are feasible on
this machine, but they did not beat BM25 on the real memory bank (they were
worse on the current snapshot), and they add a 621 MB model plus a running
Ollama service to a tool that currently searches in under 30 ms with no daemon.

## What was measured

The corpus was this project's real `.lore/state.json`: 11 notes and 18 session
digests (title, asks, outcome and touched files), 29 documents in total. Queries
were paraphrases with a known target document, so exact keywords were not always
present:

| Query | Target | BM25 rank | Embedding rank |
| --- | --- | --- | --- |
| keep memory safe when several tools write at once | note 3 (sync lock) | 3 | **1** |
| chats that ran in the cloud have no local record | note 5 (Cloud chats) | 2 | **1** |
| does closing the window stop the background process | note 0 (tray) | **1** | **1** |
| tool to connect notes into a knowledge graph | session 16 (Obsidian) | 2 | 22 |
| build target for non-Windows machines | session 9 (Linux) | 7 | **1** |
| why is the model picker cut off | session 1 (model area) | 3 | 7 |
| what did the release review change | note 7 (release gate) | **1** | **1** |

Top-3 accuracy was **6/7 for BM25 and 5/7 for embeddings**. The method is
reproducible with `python bin/eval-semantic.py`; it requires a local Ollama with
`embeddinggemma`. The embedding model found one paraphrase that BM25 missed (the
non-Windows build) and missed two that BM25 found (Obsidian and the model picker).
There is no net quality win to justify the cost.

## Cost on the same machine

| | Keyword search (shipped) | Local embeddings (evaluated) |
| --- | --- | --- |
| End-to-end command | 17–29 ms median 18 ms | not wired into Lore |
| Query after warm-up | — | 29–48 ms; 0.9–1.2 s when Ollama unloads |
| Build the corpus | none | 0.7–1.6 s for 29 documents |
| Index size | none (scans state) | 89 KB for 29 docs at 768 dimensions; roughly 30 MB for 10,000 docs |
| Runtime dependency | none | Ollama plus `embeddinggemma` (621 MB) |

Embedding the corpus is fast enough, and a 30 MB index for a decade of sessions
is acceptable. The problem is the daemon and model download, not the vectors.

## Why not hybrid

A hybrid could combine both rankings and might beat either alone, but the
evaluation gives no evidence about the fusion weight, and it doubles the moving
parts. The current search already returns notes, sessions, handoffs and files in
one pass, and the misses above are all paraphrase cases that a user can fix by
adding one keyword. That is a better trade for a local-first tool than requiring
a second service.

## When to revisit

- The memory bank grows past roughly 200 sessions, where scanning state or
  keyword recall starts to hurt.
- User reports show repeated "I know it is in there" misses that a keyword
  cannot fix.
- A small embedding model can be bundled under roughly 100 MB and run in-process
  (`modernc.org/sqlite` already keeps Lore dependency-light), removing the
  Ollama requirement.
- A larger evaluation with real user queries, not constructed targets, shows a
  meaningful top-3 gain.

Re-run the method above before adopting anything. Do not add an embedding
dependency or a network call on the strength of this small sample.

## Card resolution

Closed 6 December 2026 without adding embeddings. The quality study this card
asked for is complete and does not support the cost: no better top-3 accuracy,
a 621 MB model and a daemon on a tool that is deliberately dependency-free. The
revisit triggers above are the only reason to reopen it. Lexical search remains
the shipped path, and no embedding dependency, index or network call was added.

## Limits

This is 29 documents from one project, one embedding model, and seven
constructed queries. Ranks are top-3 only; there was no judgement of answer
quality or of how a model uses the retrieved text. The timings are one Windows
machine and include process startup for the shipped command.
